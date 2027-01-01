package cliproto

import (
	"context"
	"strconv"
	"time"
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

func (c *Client) SnapshotRestore(ctx context.Context, req SnapshotRestoreRequest) (Result[SnapshotRestoreResult], error) {
	args := []string{"snapshot", "restore", "--seq=" + strconv.FormatUint(req.Seq, 10)}
	if req.RecoveryKey != "" {
		args = append(args, "--recovery-key="+req.RecoveryKey)
	}
	return call[SnapshotRestoreResult](ctx, c, invocation{args: args})
}

func (c *Client) Backup(ctx context.Context, out string) (Result[BackupResult], error) {
	return call[BackupResult](ctx, c, invocation{args: []string{"backup", "--out=" + out}})
}

func (c *Client) ExportCSV(ctx context.Context, out string) (Result[ExportCSVResult], error) {
	return call[ExportCSVResult](ctx, c, invocation{args: []string{"export", "csv", "--out=" + out}})
}
