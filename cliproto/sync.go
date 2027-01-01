package cliproto

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

const (
	scratchRemovalAttempts = 10
	scratchRemovalDelay    = 50 * time.Millisecond
)

type SyncResolution string

const (
	ResolveNone      SyncResolution = ""
	ResolveUseRemote SyncResolution = "use-remote"
	ResolveForcePush SyncResolution = "force-push"
)

type SyncRunResult struct {
	Env                Env    `json:"env"`
	LedgerVersion      int64  `json:"ledger_version"`
	PullUpdated        bool   `json:"pull_updated"`
	GeneratedRecurring int    `json:"generated_recurring"`
	FilledRates        int    `json:"filled_rates"`
	Uploaded           bool   `json:"uploaded"`
	Seq                uint64 `json:"seq"`
}

type Snapshot struct {
	Seq          uint64    `json:"seq"`
	LastModified time.Time `json:"last_modified"`
	SizeBytes    int64     `json:"size_bytes"`
	ObjectKey    string    `json:"object_key"`
}

type SnapshotListResult struct {
	Snapshots []Snapshot `json:"snapshots"`
}

type SnapshotInspectRequest struct {
	Seq         uint64
	RecoveryKey string
}

type SnapshotInspectResult struct {
	Snapshot
	KeyID       string `json:"key_id"`
	UserVersion int    `json:"user_version"`
	TxCount     int    `json:"tx_count"`
}

type SnapshotRestoreRequest struct {
	Seq         uint64
	RecoveryKey string
}

type SnapshotRestoreResult struct {
	RestoredSeq   uint64 `json:"restored_seq"`
	Seq           uint64 `json:"seq"`
	LedgerVersion int64  `json:"ledger_version"`
}

type BackupResult struct {
	Path          string `json:"path"`
	SizeBytes     int64  `json:"size_bytes"`
	LedgerVersion int64  `json:"ledger_version"`
}

type ExportCSVResult struct {
	Path          string `json:"path"`
	Count         int    `json:"count"`
	LedgerVersion int64  `json:"ledger_version"`
}

func (c *Client) Sync(ctx context.Context, resolve SyncResolution) (Result[SyncRunResult], error) {
	args := []string{"sync"}
	if resolve != ResolveNone {
		args = append(args, "--resolve="+string(resolve))
	}
	return call[SyncRunResult](ctx, c, invocation{args: args})
}

func (c *Client) SnapshotList(ctx context.Context) (Result[SnapshotListResult], error) {
	return call[SnapshotListResult](ctx, c, invocation{args: []string{"snapshot", "list"}})
}

func snapshotInvocation(action string, seq uint64, recoveryKey string) invocation {
	inv := invocation{args: []string{"snapshot", action, "--seq=" + strconv.FormatUint(seq, 10)}, secret: recoveryKey}
	if recoveryKey != "" {
		inv.args = append(inv.args, "--recovery-key=-")
	}
	return inv
}

func removeScratchDir(dir string) error {
	for attempt := 1; ; attempt++ {
		err := os.RemoveAll(dir)
		if err == nil || attempt == scratchRemovalAttempts {
			return err
		}
		time.Sleep(scratchRemovalDelay)
	}
}

func (c *Client) SnapshotInspect(ctx context.Context, req SnapshotInspectRequest) (res Result[SnapshotInspectResult], err error) {
	dir, err := os.MkdirTemp("", "kuramai-inspect-*")
	if err != nil {
		return res, fmt.Errorf("建立快照暫存目錄：%w", err)
	}
	defer func() {
		if rerr := removeScratchDir(dir); rerr != nil {
			err = errors.Join(err, fmt.Errorf("清除快照暫存目錄：%w", rerr))
		}
	}()
	inv := snapshotInvocation("inspect", req.Seq, req.RecoveryKey)
	inv.args = append(inv.args, "--temp-dir="+dir)
	return call[SnapshotInspectResult](ctx, c, inv)
}

func (c *Client) SnapshotRestore(ctx context.Context, req SnapshotRestoreRequest) (Result[SnapshotRestoreResult], error) {
	return call[SnapshotRestoreResult](ctx, c, snapshotInvocation("restore", req.Seq, req.RecoveryKey))
}

func (c *Client) Backup(ctx context.Context, out string) (Result[BackupResult], error) {
	return call[BackupResult](ctx, c, invocation{args: []string{"backup", "--out=" + out}})
}

func (c *Client) ExportCSV(ctx context.Context, out string) (Result[ExportCSVResult], error) {
	return call[ExportCSVResult](ctx, c, invocation{args: []string{"export", "csv", "--out=" + out}})
}
