package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/JayWu07291/kuramai/cliproto"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

type syncFailure struct {
	err        error
	divergence *kuramaisync.DivergenceInfo
}

func (e *syncFailure) Error() string { return e.err.Error() }

func (e *syncFailure) Unwrap() error { return e.err }

func newSyncFailure(ctx context.Context, ec *envContext, err error, info *kuramaisync.DivergenceInfo) error {
	if info == nil && errors.Is(err, kuramaisync.ErrDiverged) {
		if st, serr := ec.coord.State(); serr == nil {
			info = st.Divergence
		}
	}
	if info != nil {
		if count, cerr := ec.store.LiveTxCount(context.WithoutCancel(ctx)); cerr == nil {
			current := *info
			current.LocalTxCount = count
			info = &current
		}
	}
	return &syncFailure{err: err, divergence: info}
}

func (e *envContext) syncState() (kuramaisync.SyncState, error) {
	st, err := e.coord.State()
	if err != nil {
		return st, err
	}
	if st.SyncedLedgerVersion < 0 {
		return st, fmt.Errorf("%w：synced_ledger_version=%d", kuramaisync.ErrStateUnknown, st.SyncedLedgerVersion)
	}
	switch cliproto.SyncStatus(st.Status) {
	case "", cliproto.SyncStatusNone, cliproto.SyncStatusAuthFailed, cliproto.SyncStatusDiverged, cliproto.SyncStatusUnknown:
		return st, nil
	}
	return st, fmt.Errorf("%w：同步狀態檔的 status 不是認得的值", kuramaisync.ErrStateUnknown)
}

func (e *envContext) ensureSyncStateMatchesLedger(ctx context.Context) error {
	st, err := e.syncState()
	if err != nil {
		return newSyncFailure(ctx, e, err, nil)
	}
	version, err := e.store.LedgerVersion(ctx)
	if err != nil || version != 0 || st.SyncedLedgerVersion == 0 {
		return err
	}
	return removeSyncState(e.stateFile)
}

func pull(ctx context.Context, ec *envContext) (kuramaisync.PullResult, error) {
	if err := ec.ensureSyncStateMatchesLedger(ctx); err != nil {
		return kuramaisync.PullResult{}, err
	}
	res, err := ec.coord.Pull(ctx)
	if err != nil {
		return res, newSyncFailure(ctx, ec, err, res.Divergence)
	}
	return res, nil
}

func push(ctx context.Context, ec *envContext, uploaded *bool, seq *uint64) error {
	if err := ec.ensureSyncStateMatchesLedger(ctx); err != nil {
		return err
	}
	pushed, err := ec.coord.Push(ctx)
	*uploaded = pushed.Uploaded
	if pushed.Seq > 0 {
		*seq = pushed.Seq
	}
	if err != nil {
		return newSyncFailure(ctx, ec, err, pushed.Divergence)
	}
	return nil
}

func pullFirst(ctx context.Context, ec *envContext, doSync bool) (*cliproto.SyncResult, error) {
	if !doSync {
		return nil, nil
	}
	pulled, err := pull(ctx, ec)
	sync := &cliproto.SyncResult{PullUpdated: pulled.Updated, Seq: pulled.RemoteSeq}
	if err != nil {
		sync.Error = protoError(err)
	}
	return sync, err
}

func stoppedAfterPull[T any](ctx context.Context, ec *envContext, sync *cliproto.SyncResult, failure error, unchanged func(version int64) T) error {
	if sync == nil || !sync.PullUpdated {
		return failure
	}
	version, err := ec.store.LedgerVersion(context.WithoutCancel(ctx))
	notice := fmt.Sprintf("本機帳本已經拉取更新到 seq=%d，但這個指令沒有完成，也沒有寫入資料。", sync.Seq)
	if sync.Error != nil {
		notice = fmt.Sprintf("本機帳本已經換成雲端快照 seq=%d，但拉取沒有完整結束，這個指令沒有執行。請執行 kuramai status --env %s 檢查同步狀態。", sync.Seq, ec.env)
	}
	return &partialError{result: result{data: unchanged(version), sync: sync}, err: errors.Join(failure, err), notice: notice}
}

func runWrite[T any](
	ctx context.Context,
	c *cli,
	doSync bool,
	unchanged func(version int64) T,
	commit func(context.Context, *envContext) (T, error),
	text func(io.Writer, T, *cliproto.SyncResult),
) error {
	ec, err := c.openEnv(ctx)
	if err != nil {
		return err
	}
	defer ec.close()

	sync, err := pullFirst(ctx, ec, doSync)
	if err != nil {
		return stoppedAfterPull(ctx, ec, sync, err, unchanged)
	}
	data, err := commit(ctx, ec)
	var written postCommitError
	if err != nil && !errors.As(err, &written) {
		return stoppedAfterPull(ctx, ec, sync, err, unchanged)
	}
	if written != nil {
		res := result{data: data, sync: sync, text: func(w io.Writer) { text(w, data, nil) }}
		return &partialError{result: res, err: written, notice: written.notice(ec.env, sync != nil)}
	}
	res := result{data: data, sync: sync, text: func(w io.Writer) { text(w, data, sync) }}
	if doSync {
		if err := push(ctx, ec, &sync.Uploaded, &sync.Seq); err != nil {
			return newPushPartial(ec, res, err)
		}
	}
	c.emit(res)
	return nil
}

type postCommitError interface {
	error
	notice(env string, syncing bool) string
}

type readBackError struct{ err error }

func (e *readBackError) Error() string { return "讀取寫入後的內容：" + e.err.Error() }

func (e *readBackError) Unwrap() error { return e.err }

func (e *readBackError) notice(env string, syncing bool) string {
	if syncing {
		return fmt.Sprintf("本機已經寫入，但寫入後的內容沒有讀到，所以沒有上傳。不得重複送出同一個指令，請重新查詢，確認後執行 kuramai sync --env %s。", env)
	}
	return "本機已經寫入，只有寫入後的內容沒有讀到。不得重複送出同一個指令，請重新查詢。"
}

func newPushPartial(ec *envContext, res result, failure error) error {
	res.sync.Error = protoError(failure)
	advice := fmt.Sprintf("請改執行 kuramai sync --env %s", ec.env)
	if res.sync.Uploaded {
		advice = fmt.Sprintf("請執行 kuramai status --env %s 檢查同步狀態", ec.env)
	}
	return &partialError{
		result: res,
		err:    failure,
		notice: fmt.Sprintf("%s。不得重複送出同一個指令，%s。", uploadStatus(res.sync), advice),
	}
}

func uploadStatus(sync *cliproto.SyncResult) string {
	switch {
	case sync == nil:
		return "已寫入本機，尚未上傳"
	case sync.Error == nil:
		return fmt.Sprintf("已上傳快照 seq=%d", sync.Seq)
	case sync.Uploaded:
		return fmt.Sprintf("本機已經寫入，快照 seq=%d 已經上傳，只有本機同步狀態沒有存好", sync.Seq)
	default:
		return "本機已經寫入，但雲端同步沒有完成"
	}
}

func (c *cli) printDivergenceSummary(err error) {
	var failure *syncFailure
	if !errors.As(err, &failure) || !errors.Is(failure.err, kuramaisync.ErrDiverged) {
		return
	}
	if info := failure.divergence; info != nil {
		_, _ = fmt.Fprintf(c.d.stderr, "版本分歧摘要：本機 seq=%d（%d 筆存活交易），雲端 seq=%d（%d 筆存活交易）\n",
			info.LocalSeq, info.LocalTxCount, info.RemoteSeq, info.RemotePreview.TxCount)
		if info.PreviewError != "" {
			_, _ = fmt.Fprintf(c.d.stderr, "雲端預覽錯誤：%s\n", info.PreviewError)
		}
	}
	env := c.env.val
	_, _ = fmt.Fprintf(c.d.stderr, "請擇一執行：kuramai sync --env %s --resolve use-remote 或 kuramai sync --env %s --resolve force-push\n", env, env)
}
