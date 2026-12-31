package sync

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	gosync "sync"
	"time"
)

const (
	snapshotPrefix  = "snapshots/"
	keepSnapshots   = 30
	lockGracePeriod = 31 * 24 * time.Hour
	cleanupInterval = 24 * time.Hour
	cleanupTimeout  = 15 * time.Second
	MaxSnapshotSeq  = uint64(9_999_999_999)
)

var reSnapshotKey = regexp.MustCompile(`^snapshots/(\d{10})\.enc$`)

func ParseSnapshotSeq(key string) (uint64, bool) {
	m := reSnapshotKey.FindStringSubmatch(key)
	if m == nil {
		return 0, false
	}
	seq, err := strconv.ParseUint(m[1], 10, 64)
	return seq, err == nil && seq > 0
}

func snapshotKey(seq uint64) string { return fmt.Sprintf("%s%010d.enc", snapshotPrefix, seq) }

type SnapshotStore interface {
	LedgerVersion(ctx context.Context) (int64, error)
	LiveTxCount(ctx context.Context) (int, error)
	SnapshotBytes(ctx context.Context) ([]byte, int64, error)
	InspectBytes(ctx context.Context, rawDB []byte, maxUserVersion int) (userVersion int, txCount int, err error)
	VerifyAndSwap(ctx context.Context, rawDB []byte, maxUserVersion int, expectedVersion *int64) (backupPath string, newVersion int64, err error)
}

type SnapshotSummary struct {
	Seq          uint64    `json:"seq"`
	ObjectKey    string    `json:"object_key"`
	LastModified time.Time `json:"last_modified"`
	Size         int64     `json:"size"`
}

type SnapshotPreview struct {
	SnapshotSummary
	KeyID       string `json:"key_id"`
	UserVersion int    `json:"user_version"`
	TxCount     int    `json:"tx_count"`
}

type PullResult struct {
	Updated    bool
	RemoteSeq  uint64
	Divergence *DivergenceInfo
}

type PushResult struct {
	Uploaded   bool
	Seq        uint64
	Divergence *DivergenceInfo
}

type ReplaceResult struct {
	Swapped    bool
	Uploaded   bool
	Seq        uint64
	Divergence *DivergenceInfo
}

type PushOptions struct {
	SkipCleanup     bool
	SkipCleanupFunc func() bool
}

func (o PushOptions) skipCleanup() bool {
	return o.SkipCleanup || (o.SkipCleanupFunc != nil && o.SkipCleanupFunc())
}

type DivergenceInfo struct {
	LocalSeq      uint64          `json:"local_seq"`
	RemoteSeq     uint64          `json:"remote_seq"`
	LocalTxCount  int             `json:"local_tx_count"`
	RemotePreview SnapshotPreview `json:"remote_preview"`
	PreviewError  string          `json:"preview_error,omitempty"`
}

type Resolution int

const (
	ResolveUseRemote Resolution = iota
	ResolveForcePushLocal
)

type SyncStatus string

const (
	StatusNone          SyncStatus = "none"
	StatusAuthFailed403 SyncStatus = "auth_failed_403"
	StatusDiverged      SyncStatus = "diverged"
)

type SyncState struct {
	SyncedSeq           uint64          `json:"synced_seq"`
	SyncedLedgerVersion int64           `json:"synced_ledger_version"`
	LastSyncAt          string          `json:"last_sync_at"`
	LastCleanupAt       string          `json:"last_cleanup_at,omitempty"`
	CleanupPending      bool            `json:"cleanup_pending,omitempty"`
	Status              SyncStatus      `json:"status"`
	Divergence          *DivergenceInfo `json:"divergence"`
}

type CoordinatorConfig struct {
	Env            string
	Store          SnapshotStore
	Creds          CredStore
	S3Factory      func(S3Config) S3Client
	StateFile      string
	MaxUserVersion int
	Now            func() time.Time
	Rand           io.Reader
}

type cursor struct {
	seq     uint64
	version int64
}

func (st SyncState) cursor() cursor {
	return cursor{seq: st.SyncedSeq, version: st.SyncedLedgerVersion}
}

func (c cursor) olderThan(next cursor) bool { return c.seq < next.seq && c.version <= next.version }

type unsavedState struct {
	state SyncState
	base  SyncState
}

func (u unsavedState) follows(disk SyncState) bool {
	at := disk.cursor()
	return disk.Status == u.base.Status && (at == u.base.cursor() || at.olderThan(u.state.cursor()))
}

type Coordinator struct {
	mu      gosync.Mutex
	stateMu gosync.Mutex
	base    SyncState
	unsaved *unsavedState
	cfg     CoordinatorConfig
}

type session struct {
	creds  Credentials
	client S3Client
}

func NewCoordinator(cfg CoordinatorConfig) *Coordinator {
	if cfg.S3Factory == nil {
		cfg.S3Factory = NewS3Client
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Rand == nil {
		cfg.Rand = rand.Reader
	}
	return &Coordinator{cfg: cfg}
}

func (c *Coordinator) State() (SyncState, error) { return c.loadState() }

var errStateMoved = errors.New("同步狀態檔已經換成較新的游標")

func stateUnknown(err error) error { return fmt.Errorf("%w：%w", ErrStateUnknown, err) }

func (c *Coordinator) loadState() (SyncState, error) {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	st, err := c.readState()
	if err != nil {
		return SyncState{}, stateUnknown(err)
	}
	if c.unsaved == nil {
		return st, nil
	}
	if !c.unsaved.follows(st) {
		c.unsaved = nil
		return st, nil
	}
	st = c.unsaved.state
	if err := c.writeState(st); err != nil {
		return SyncState{}, stateUnknown(err)
	}
	c.unsaved = nil
	return st, nil
}

func (c *Coordinator) beginState() (SyncState, error) {
	st, err := c.loadState()
	if err == nil {
		c.stateMu.Lock()
		c.base = st
		c.stateMu.Unlock()
	}
	return st, err
}

func (c *Coordinator) readState() (SyncState, error) {
	raw, err := os.ReadFile(c.cfg.StateFile)
	if errors.Is(err, os.ErrNotExist) {
		return SyncState{Status: StatusNone}, nil
	}
	if err != nil {
		return SyncState{}, err
	}
	var st SyncState
	if err := json.Unmarshal(raw, &st); err != nil {
		return SyncState{}, fmt.Errorf("同步狀態檔 %s 內容無效：%w", c.cfg.StateFile, err)
	}
	if st.Status == "" {
		st.Status = StatusNone
	}
	return st, nil
}

func (c *Coordinator) writeState(st SyncState) error {
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := writePrivateFile(c.cfg.StateFile, raw); err != nil {
		return err
	}
	c.base = st
	return nil
}

func (c *Coordinator) saveState(st SyncState) error {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	next := unsavedState{state: st, base: c.base}
	disk, err := c.readState()
	if err == nil && !next.follows(disk) {
		c.unsaved = nil
		return stateUnknown(errStateMoved)
	}
	if err == nil {
		err = c.writeState(st)
	}
	if err != nil {
		c.unsaved = &next
		return stateUnknown(err)
	}
	c.unsaved = nil
	return nil
}

func (c *Coordinator) client(creds Credentials) S3Client {
	return c.cfg.S3Factory(S3Config{
		Endpoint: creds.Endpoint, Bucket: creds.Bucket,
		AccessKeyID: creds.AccessKeyID, SecretAccessKey: creds.SecretAccessKey,
		Now: c.cfg.Now,
	})
}

func (c *Coordinator) open() (session, SyncState, error) {
	creds, err := c.cfg.Creds.Load(c.cfg.Env)
	if errors.Is(err, ErrNotPaired) {
		return session{}, SyncState{}, err
	}
	if err != nil {
		return session{}, SyncState{}, stateUnknown(err)
	}
	st, err := c.beginState()
	if err != nil {
		return session{}, SyncState{}, err
	}
	return session{creds: creds, client: c.client(creds)}, st, nil
}

func (c *Coordinator) recordAuthFailure(st SyncState, err error) error {
	if errors.Is(err, ErrAuthFailed) && st.Status != StatusAuthFailed403 {
		st.Status = StatusAuthFailed403
		return errors.Join(err, c.saveState(st))
	}
	return err
}

func blocked(st SyncState) error {
	switch st.Status {
	case StatusDiverged:
		return ErrDiverged
	case StatusAuthFailed403:
		return ErrAuthFailed
	}
	return nil
}

func (c *Coordinator) markSynced(st SyncState, seq uint64, version int64) (SyncState, error) {
	st.SyncedSeq = seq
	st.SyncedLedgerVersion = version
	st.LastSyncAt = c.cfg.Now().UTC().Format(time.RFC3339)
	st.Status = StatusNone
	st.Divergence = nil
	return st, c.saveState(st)
}

func listSnapshots(ctx context.Context, client S3Client, prefix, startAfter string) ([]SnapshotSummary, error) {
	objs, err := client.ListObjectsV2(ctx, prefix, startAfter)
	if err != nil {
		return nil, err
	}
	var out []SnapshotSummary
	for _, o := range objs {
		seq, ok := ParseSnapshotSeq(o.Key)
		if !ok {
			continue
		}
		out = append(out, SnapshotSummary{Seq: seq, ObjectKey: o.Key, LastModified: o.LastModified, Size: o.Size})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq > out[j].Seq })
	return out, nil
}

func headSeq(snaps []SnapshotSummary) uint64 {
	if len(snaps) == 0 {
		return 0
	}
	return snaps[0].Seq
}

func (c *Coordinator) fetch(ctx context.Context, client S3Client, key string, keys map[string][]byte) ([]byte, error) {
	blob, err := client.GetObject(ctx, key)
	if err != nil {
		return nil, err
	}
	raw, _, err := OpenSnapshot(blob, keys)
	return raw, err
}

func currentKeys(creds Credentials, extra map[string][]byte) map[string][]byte {
	keys := map[string][]byte{creds.KeyID: creds.Key}
	for id, k := range extra {
		if _, ok := keys[id]; !ok {
			keys[id] = k
		}
	}
	return keys
}

func (c *Coordinator) preview(ctx context.Context, s session, sum SnapshotSummary, extra map[string][]byte) (SnapshotPreview, error) {
	p := SnapshotPreview{SnapshotSummary: sum}
	blob, err := s.client.GetObject(ctx, sum.ObjectKey)
	if err != nil {
		return p, err
	}
	return c.previewFromBlob(ctx, s.creds, sum, blob, extra)
}

func (c *Coordinator) previewFromBlob(ctx context.Context, creds Credentials, sum SnapshotSummary, blob []byte, extra map[string][]byte) (SnapshotPreview, error) {
	p := SnapshotPreview{SnapshotSummary: sum}
	var err error
	if p.KeyID, err = PeekKeyID(blob); err != nil {
		return p, err
	}
	raw, _, err := OpenSnapshot(blob, currentKeys(creds, extra))
	if err != nil {
		return p, err
	}
	p.UserVersion, p.TxCount, err = c.cfg.Store.InspectBytes(ctx, raw, c.cfg.MaxUserVersion)
	return p, err
}

func (c *Coordinator) diverge(ctx context.Context, s session, st SyncState, head SnapshotSummary) (*DivergenceInfo, error) {
	preview, perr := c.preview(ctx, s, head, nil)
	if errors.Is(perr, ErrAuthFailed) {
		return nil, c.recordAuthFailure(st, perr)
	}
	return c.recordDivergence(ctx, st, head, preview, perr)
}

func (c *Coordinator) describeDivergence(ctx context.Context, st SyncState, head SnapshotSummary, preview SnapshotPreview, perr error) (*DivergenceInfo, error) {
	localTx, lerr := c.cfg.Store.LiveTxCount(ctx)
	info := &DivergenceInfo{LocalSeq: st.SyncedSeq, RemoteSeq: head.Seq, LocalTxCount: localTx, RemotePreview: preview}
	if perr != nil {
		info.PreviewError = perr.Error()
	}
	return info, errors.Join(ErrDiverged, perr, lerr)
}

func (c *Coordinator) recordDivergence(ctx context.Context, st SyncState, head SnapshotSummary, preview SnapshotPreview, perr error) (*DivergenceInfo, error) {
	info, cause := c.describeDivergence(ctx, st, head, preview, perr)
	st.Status = StatusDiverged
	st.Divergence = info
	if err := c.saveState(st); err != nil {
		return info, errors.Join(ErrDiverged, err)
	}
	return info, cause
}

func conflictingHead(ctx context.Context, client S3Client, seq uint64) (SnapshotSummary, error) {
	head := SnapshotSummary{Seq: seq, ObjectKey: snapshotKey(seq)}
	snaps, err := listSnapshots(ctx, client, snapshotPrefix, "")
	if errors.Is(err, ErrAuthFailed) {
		return head, err
	}
	if err == nil && headSeq(snaps) >= seq {
		head = snaps[0]
	}
	return head, nil
}

func (c *Coordinator) describeConflict(ctx context.Context, s session, st SyncState, seq uint64) (*DivergenceInfo, error) {
	head, err := conflictingHead(ctx, s.client, seq)
	if err != nil {
		return nil, err
	}
	preview, perr := c.preview(ctx, s, head, nil)
	if errors.Is(perr, ErrAuthFailed) {
		return nil, perr
	}
	info, _ := c.describeDivergence(ctx, st, head, preview, perr)
	return info, nil
}

func (c *Coordinator) Pair(ctx context.Context, creds Credentials) (PullResult, error) {
	if creds.Env != c.cfg.Env {
		return PullResult{}, fmt.Errorf("憑證是 %s 環境，這裡是 %s：%w", creds.Env, c.cfg.Env, ErrEnvMismatch)
	}
	if err := creds.Validate(); err != nil {
		return PullResult{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	st, err := c.beginState()
	if err != nil {
		return PullResult{}, err
	}
	if err := c.cfg.Creds.Save(creds); err != nil {
		return PullResult{}, err
	}
	if st.Status == StatusAuthFailed403 {
		st.Status = StatusNone
		if err := c.saveState(st); err != nil {
			return PullResult{}, err
		}
	}
	return c.pull(ctx, session{creds: creds, client: c.client(creds)}, st)
}

func (c *Coordinator) Pull(ctx context.Context) (PullResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, st, err := c.open()
	if err != nil {
		return PullResult{}, err
	}
	return c.pull(ctx, s, st)
}

func (c *Coordinator) pull(ctx context.Context, s session, st SyncState) (PullResult, error) {
	if err := blocked(st); err != nil {
		res := PullResult{RemoteSeq: st.SyncedSeq, Divergence: st.Divergence}
		if st.Divergence != nil {
			res.RemoteSeq = st.Divergence.RemoteSeq
		}
		return res, err
	}
	startAfter := ""
	if st.SyncedSeq > 0 {
		startAfter = snapshotKey(st.SyncedSeq)
	}
	snaps, err := listSnapshots(ctx, s.client, snapshotPrefix, startAfter)
	if err != nil {
		return PullResult{}, c.recordAuthFailure(st, err)
	}
	head := headSeq(snaps)
	if head <= st.SyncedSeq {
		return PullResult{RemoteSeq: st.SyncedSeq}, nil
	}
	local, err := c.cfg.Store.LedgerVersion(ctx)
	if err != nil {
		return PullResult{}, err
	}
	if local != st.SyncedLedgerVersion {
		info, err := c.diverge(ctx, s, st, snaps[0])
		return PullResult{RemoteSeq: head, Divergence: info}, err
	}
	blob, err := s.client.GetObject(ctx, snaps[0].ObjectKey)
	if err != nil {
		return PullResult{}, c.recordAuthFailure(st, err)
	}
	raw, _, err := OpenSnapshot(blob, currentKeys(s.creds, nil))
	if err != nil {
		return PullResult{}, err
	}
	expected := st.SyncedLedgerVersion
	swapped, _, err := c.adopt(ctx, st, head, raw, &expected)
	if err != nil {
		if errors.Is(err, ErrVersionConflict) {
			preview, perr := c.previewFromBlob(ctx, s.creds, snaps[0], blob, nil)
			info, derr := c.recordDivergence(ctx, st, snaps[0], preview, perr)
			return PullResult{RemoteSeq: head, Divergence: info}, derr
		}
		return PullResult{Updated: swapped, RemoteSeq: head}, err
	}
	return PullResult{Updated: true, RemoteSeq: head}, nil
}

func (c *Coordinator) adopt(ctx context.Context, st SyncState, seq uint64, raw []byte, expectedVersion *int64) (bool, SyncState, error) {
	backup, version, err := c.cfg.Store.VerifyAndSwap(ctx, raw, c.cfg.MaxUserVersion, expectedVersion)
	if err != nil {
		return backup != "", st, err
	}
	st, err = c.markSynced(st, seq, version)
	return true, st, err
}

func (c *Coordinator) Push(ctx context.Context) (PushResult, error) {
	return c.PushWithOptions(ctx, PushOptions{})
}

func (c *Coordinator) PushWithOptions(ctx context.Context, opts PushOptions) (PushResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, st, err := c.open()
	if err != nil {
		return PushResult{}, err
	}
	if err := blocked(st); err != nil {
		return PushResult{Divergence: st.Divergence}, err
	}
	local, err := c.cfg.Store.LedgerVersion(ctx)
	if err != nil {
		return PushResult{}, err
	}
	if local == st.SyncedLedgerVersion {
		return PushResult{Seq: st.SyncedSeq}, nil
	}
	return c.upload(ctx, s, st, st.SyncedSeq+1, opts, false)
}

func (c *Coordinator) PushFreshAfter(ctx context.Context, prevSeq uint64) (PushResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, _, err := c.open()
	if err != nil {
		return PushResult{}, err
	}
	if prevSeq >= MaxSnapshotSeq {
		return PushResult{}, fmt.Errorf("快照序號 %d 已達 10 位數上限", prevSeq)
	}
	return c.upload(ctx, s, SyncState{Status: StatusNone}, prevSeq+1, PushOptions{SkipCleanup: true}, false)
}

func (c *Coordinator) CleanupIfDue(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, st, err := c.open()
	if err != nil || blocked(st) != nil || !st.CleanupPending || !c.shouldCleanup(st) {
		return
	}
	c.cleanup(ctx, s.client, st)
}

func (c *Coordinator) upload(ctx context.Context, s session, st SyncState, seq uint64, opts PushOptions, forceCleanup bool) (PushResult, error) {
	if seq == 0 || seq > MaxSnapshotSeq {
		return PushResult{}, fmt.Errorf("快照序號 %d 超出 10 位數上限", seq)
	}
	raw, version, err := c.cfg.Store.SnapshotBytes(ctx)
	if err != nil {
		return PushResult{}, err
	}
	blob, err := SealSnapshot(raw, s.creds.KeyID, s.creds.Key, c.cfg.Rand)
	if err != nil {
		return PushResult{}, err
	}
	err = s.client.PutObjectIfNoneMatch(ctx, snapshotKey(seq), blob)
	if errors.Is(err, ErrPreconditionFailed) {
		head, herr := conflictingHead(ctx, s.client, seq)
		if herr != nil {
			return PushResult{}, c.recordAuthFailure(st, herr)
		}
		info, derr := c.diverge(ctx, s, st, head)
		return PushResult{Divergence: info}, derr
	}
	if err != nil {
		return PushResult{}, c.recordAuthFailure(st, err)
	}
	runCleanup := forceCleanup
	if !forceCleanup && c.shouldCleanup(st) {
		if opts.skipCleanup() {
			st.CleanupPending = true
		} else {
			runCleanup = true
		}
	}
	st, err = c.markSynced(st, seq, version)
	if err != nil {
		return PushResult{Uploaded: true, Seq: seq}, err
	}
	if runCleanup {
		c.cleanup(ctx, s.client, st)
	}
	return PushResult{Uploaded: true, Seq: seq}, nil
}

func (c *Coordinator) shouldCleanup(st SyncState) bool {
	if st.LastCleanupAt == "" {
		return true
	}
	last, err := time.Parse(time.RFC3339, st.LastCleanupAt)
	if err != nil {
		return true
	}
	return c.cfg.Now().Sub(last) >= cleanupInterval
}

func (c *Coordinator) cleanup(ctx context.Context, client S3Client, st SyncState) {
	ctx, cancel := context.WithTimeout(ctx, cleanupTimeout)
	defer cancel()
	snaps, err := listSnapshots(ctx, client, snapshotPrefix, "")
	if err != nil {
		return
	}
	cutoff := c.cfg.Now().Add(-lockGracePeriod)
	for i, s := range snaps {
		if i < keepSnapshots || !s.LastModified.Before(cutoff) {
			continue
		}
		_ = client.DeleteObject(ctx, s.ObjectKey)
	}
	st.CleanupPending = false
	st.LastCleanupAt = c.cfg.Now().UTC().Format(time.RFC3339)
	_ = c.saveState(st)
}

func (c *Coordinator) ResolveDivergence(ctx context.Context, choice Resolution) (ReplaceResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, st, err := c.open()
	if err != nil {
		return ReplaceResult{}, err
	}
	if st.Status != StatusDiverged {
		return ReplaceResult{}, fmt.Errorf("目前沒有版本分歧，狀態是 %s", st.Status)
	}
	snaps, err := listSnapshots(ctx, s.client, snapshotPrefix, "")
	if err != nil {
		return ReplaceResult{}, c.recordAuthFailure(st, err)
	}
	switch choice {
	case ResolveForcePushLocal:
		pushed, err := c.upload(ctx, s, st, headSeq(snaps)+1, PushOptions{}, true)
		return ReplaceResult{Uploaded: pushed.Uploaded, Seq: pushed.Seq, Divergence: pushed.Divergence}, err
	case ResolveUseRemote:
		if len(snaps) == 0 {
			return ReplaceResult{}, errors.New("雲端沒有快照可以改用")
		}
		raw, err := c.fetch(ctx, s.client, snaps[0].ObjectKey, currentKeys(s.creds, nil))
		if err != nil {
			return ReplaceResult{}, c.recordAuthFailure(st, err)
		}
		swapped, _, err := c.adopt(ctx, st, snaps[0].Seq, raw, nil)
		return ReplaceResult{Swapped: swapped, Seq: snaps[0].Seq}, err
	}
	return ReplaceResult{}, fmt.Errorf("不認得的分歧解決方式 %d", choice)
}

func (c *Coordinator) ListSnapshots(ctx context.Context) ([]SnapshotSummary, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, st, err := c.open()
	if err != nil {
		return nil, err
	}
	snaps, err := listSnapshots(ctx, s.client, snapshotPrefix, "")
	if err != nil {
		return nil, c.recordAuthFailure(st, err)
	}
	return snaps, nil
}

func extraKeys(recoveryKey string) (map[string][]byte, error) {
	if recoveryKey == "" {
		return nil, nil
	}
	id, key, err := DecodeRecoveryKey(recoveryKey)
	if err != nil {
		return nil, err
	}
	return map[string][]byte{id: key}, nil
}

func (c *Coordinator) find(ctx context.Context, s session, seq uint64) (SnapshotSummary, error) {
	snaps, err := listSnapshots(ctx, s.client, snapshotKey(seq), "")
	if err != nil {
		return SnapshotSummary{}, err
	}
	for _, sum := range snaps {
		if sum.Seq == seq {
			return sum, nil
		}
	}
	return SnapshotSummary{}, fmt.Errorf("快照 %d：%w", seq, ErrObjectNotFound)
}

func (c *Coordinator) InspectSnapshot(ctx context.Context, seq uint64, extraKey string) (SnapshotPreview, error) {
	extra, err := extraKeys(extraKey)
	if err != nil {
		return SnapshotPreview{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	s, st, err := c.open()
	if err != nil {
		return SnapshotPreview{}, err
	}
	sum, err := c.find(ctx, s, seq)
	if err != nil {
		return SnapshotPreview{}, c.recordAuthFailure(st, err)
	}
	p, err := c.preview(ctx, s, sum, extra)
	return p, c.recordAuthFailure(st, err)
}

func (c *Coordinator) RestoreSnapshot(ctx context.Context, seq uint64, extraKey string) (ReplaceResult, error) {
	extra, err := extraKeys(extraKey)
	if err != nil {
		return ReplaceResult{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	s, st, err := c.open()
	if err != nil {
		return ReplaceResult{}, err
	}
	if st.Status == StatusAuthFailed403 {
		return ReplaceResult{}, ErrAuthFailed
	}
	raw, err := c.fetch(ctx, s.client, snapshotKey(seq), currentKeys(s.creds, extra))
	if err != nil {
		return ReplaceResult{}, c.recordAuthFailure(st, err)
	}
	if _, _, err := c.cfg.Store.InspectBytes(ctx, raw, c.cfg.MaxUserVersion); err != nil {
		return ReplaceResult{}, err
	}
	snaps, err := listSnapshots(ctx, s.client, snapshotPrefix, "")
	if err != nil {
		return ReplaceResult{}, c.recordAuthFailure(st, err)
	}
	next := headSeq(snaps) + 1
	blob, err := SealSnapshot(raw, s.creds.KeyID, s.creds.Key, c.cfg.Rand)
	if err != nil {
		return ReplaceResult{}, err
	}
	err = s.client.PutObjectIfNoneMatch(ctx, snapshotKey(next), blob)
	if errors.Is(err, ErrPreconditionFailed) {
		info, cerr := c.describeConflict(ctx, s, st, next)
		if cerr != nil {
			return ReplaceResult{}, c.recordAuthFailure(st, cerr)
		}
		return ReplaceResult{Divergence: info}, err
	}
	if err != nil {
		return ReplaceResult{}, c.recordAuthFailure(st, err)
	}
	res := ReplaceResult{Uploaded: true, Seq: next}
	res.Swapped, st, err = c.adopt(ctx, st, next, raw, nil)
	if err != nil {
		return res, err
	}
	c.cleanup(ctx, s.client, st)
	return res, nil
}

type rotationSource struct {
	head        uint64
	raw         []byte
	version     int64
	userVersion int
	txCount     int
	adopt       bool
	unpushed    bool
}

type Rotation struct {
	KeyID       string
	RecoveryKey string
	Seq         uint64
	Divergence  *DivergenceInfo
}

func (c *Coordinator) RotateKey(ctx context.Context, newTokenAccess, newTokenSecret string) (Rotation, error) {
	if (newTokenAccess == "") != (newTokenSecret == "") {
		return Rotation{}, errors.New("新 token 的 access key ID 與 secret 要同時提供或同時省略")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	s, st, err := c.open()
	if err != nil {
		return Rotation{}, err
	}
	if st.Status == StatusDiverged {
		return Rotation{}, ErrDiverged
	}
	base := s.creds
	newToken := newTokenAccess != ""
	if newToken {
		base.AccessKeyID, base.SecretAccessKey = newTokenAccess, newTokenSecret
	} else if st.Status == StatusAuthFailed403 {
		return Rotation{}, ErrAuthFailed
	}
	client := c.client(base)
	src, err := c.loadRotationSource(ctx, s.creds, st, client)
	rotating := session{creds: base, client: client}
	if errors.Is(err, ErrDiverged) {
		return c.rotationConflict(ctx, rotating, st, newToken, src.head, err)
	}
	if err != nil {
		return Rotation{}, c.rotationFailure(st, newToken, err)
	}
	next, rotation, uploaded, err := c.uploadWithNewKey(ctx, client, base, src)
	if errors.Is(err, ErrPreconditionFailed) {
		if src.unpushed {
			err = fmt.Errorf("%w：%w", errRotationDiverged, err)
		}
		return c.rotationConflict(ctx, rotating, st, newToken, src.head+1, err)
	}
	if err != nil {
		return Rotation{}, c.rotationFailure(st, newToken, err)
	}
	return c.commitRotation(ctx, st, client, next, rotation, uploaded, src)
}

var errRotationDiverged = fmt.Errorf("本機有未上傳的修改且雲端有較新的快照，請先同步並解決分歧：%w", ErrDiverged)

func (c *Coordinator) rotationConflict(ctx context.Context, s session, st SyncState, newToken bool, seq uint64, cause error) (Rotation, error) {
	info, err := c.describeConflict(ctx, s, st, seq)
	if err != nil {
		return Rotation{}, c.rotationFailure(st, newToken, err)
	}
	if errors.Is(cause, ErrDiverged) && !newToken {
		st.Status = StatusDiverged
		st.Divergence = info
		cause = errors.Join(cause, c.saveState(st))
	}
	return Rotation{Divergence: info}, cause
}

func (c *Coordinator) rotationFailure(st SyncState, newToken bool, err error) error {
	if newToken {
		return err
	}
	return c.recordAuthFailure(st, err)
}

func (c *Coordinator) loadRotationSource(ctx context.Context, current Credentials, st SyncState, client S3Client) (rotationSource, error) {
	snaps, err := listSnapshots(ctx, client, snapshotPrefix, "")
	if err != nil {
		return rotationSource{}, err
	}
	src := rotationSource{head: headSeq(snaps)}
	var remote []byte
	if src.head > 0 {
		if remote, err = c.fetch(ctx, client, snaps[0].ObjectKey, currentKeys(current, nil)); err != nil {
			return rotationSource{}, err
		}
	}
	local, err := c.cfg.Store.LedgerVersion(ctx)
	if err != nil {
		return rotationSource{}, err
	}
	if src.head <= st.SyncedSeq {
		src.raw, src.version, err = c.cfg.Store.SnapshotBytes(ctx)
		src.unpushed = src.version != st.SyncedLedgerVersion
		return src, err
	}
	if local != st.SyncedLedgerVersion {
		return src, errRotationDiverged
	}
	uv, txCount, err := c.cfg.Store.InspectBytes(ctx, remote, c.cfg.MaxUserVersion)
	if err != nil {
		return rotationSource{}, err
	}
	src.raw, src.userVersion, src.txCount, src.adopt = remote, uv, txCount, true
	return src, nil
}

func (c *Coordinator) uploadWithNewKey(ctx context.Context, client S3Client, base Credentials, src rotationSource) (Credentials, Rotation, SnapshotSummary, error) {
	next := base
	var err error
	next.KeyID, next.Key, err = NewSnapshotKey(c.cfg.Rand)
	if err != nil {
		return Credentials{}, Rotation{}, SnapshotSummary{}, err
	}
	recovery, err := EncodeRecoveryKey(next.KeyID, next.Key)
	if err != nil {
		return Credentials{}, Rotation{}, SnapshotSummary{}, err
	}
	blob, err := SealSnapshot(src.raw, next.KeyID, next.Key, c.cfg.Rand)
	if err != nil {
		return Credentials{}, Rotation{}, SnapshotSummary{}, err
	}
	seq := src.head + 1
	key := snapshotKey(seq)
	if err := client.PutObjectIfNoneMatch(ctx, key, blob); err != nil {
		return Credentials{}, Rotation{}, SnapshotSummary{}, err
	}
	sum := SnapshotSummary{Seq: seq, ObjectKey: key, LastModified: c.cfg.Now().UTC(), Size: int64(len(blob))}
	return next, Rotation{KeyID: next.KeyID, RecoveryKey: recovery, Seq: seq}, sum, nil
}

func (c *Coordinator) commitRotation(ctx context.Context, st SyncState, client S3Client, next Credentials, rotation Rotation, uploaded SnapshotSummary, src rotationSource) (Rotation, error) {
	if err := c.cfg.Creds.Save(next); err != nil {
		return rotation, fmt.Errorf("新快照已用新金鑰上傳，但寫入憑證失敗；請保存復原金鑰：%w", err)
	}
	if src.adopt {
		expected := st.SyncedLedgerVersion
		_, _, err := c.adopt(ctx, st, uploaded.Seq, src.raw, &expected)
		if errors.Is(err, ErrVersionConflict) {
			preview := SnapshotPreview{
				SnapshotSummary: uploaded,
				KeyID:           next.KeyID,
				UserVersion:     src.userVersion,
				TxCount:         src.txCount,
			}
			info, derr := c.recordDivergence(ctx, st, uploaded, preview, nil)
			rotation.Divergence = info
			return rotation, derr
		}
		return rotation, err
	}
	st, err := c.markSynced(st, uploaded.Seq, src.version)
	if err != nil {
		return rotation, err
	}
	c.cleanup(ctx, client, st)
	return rotation, nil
}

func (c *Coordinator) Unpair() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.cfg.Creds.Delete(c.cfg.Env); err != nil {
		return err
	}
	c.stateMu.Lock()
	c.unsaved = nil
	err := os.Remove(c.cfg.StateFile)
	c.stateMu.Unlock()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
