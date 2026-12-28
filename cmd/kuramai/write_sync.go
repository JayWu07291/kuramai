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

func isDiverged(err error) bool {
	return errors.Is(err, kuramaisync.ErrDiverged) || errors.Is(err, kuramaisync.ErrPreconditionFailed)
}

func newSyncFailure(ec *envContext, err error, info *kuramaisync.DivergenceInfo) error {
	if info == nil && isDiverged(err) {
		if st, serr := ec.coord.State(); serr == nil {
			info = st.Divergence
		}
	}
	return &syncFailure{err: err, divergence: info}
}

func pull(ctx context.Context, ec *envContext) (kuramaisync.PullResult, error) {
	res, err := ec.coord.Pull(ctx)
	if err != nil {
		return res, newSyncFailure(ec, err, res.Divergence)
	}
	return res, nil
}

func (c *cli) openEnvMaybePull(ctx context.Context, doPull bool) (*envContext, error) {
	ec, err := c.openEnv(ctx)
	if err != nil {
		return nil, err
	}
	if doPull {
		if _, err := pull(ctx, ec); err != nil {
			ec.close()
			return nil, err
		}
	}
	return ec, nil
}

func runWrite[T any](
	ctx context.Context,
	c *cli,
	doSync bool,
	commit func(context.Context, *envContext) (T, error),
	text func(io.Writer, T, *cliproto.SyncResult),
) error {
	ec, err := c.openEnv(ctx)
	if err != nil {
		return err
	}
	defer ec.close()

	var sync *cliproto.SyncResult
	if doSync {
		pulled, err := pull(ctx, ec)
		if err != nil {
			return err
		}
		sync = &cliproto.SyncResult{PullUpdated: pulled.Updated, Seq: pulled.RemoteSeq}
	}
	data, err := commit(ctx, ec)
	if err != nil {
		return err
	}
	res := result{data: data, sync: sync, text: func(w io.Writer) { text(w, data, sync) }}
	if doSync {
		return c.pushAndEmit(ctx, ec, res)
	}
	c.emit(res)
	return nil
}

func (c *cli) pushAndEmit(ctx context.Context, ec *envContext, res result) error {
	pushed, err := ec.coord.Push(ctx)
	if pushed.Seq > 0 {
		res.sync.Seq = pushed.Seq
	}
	res.sync.Uploaded = pushed.Uploaded
	if err != nil {
		return newPushPartial(ec, res, err)
	}
	c.emit(res)
	return nil
}

func newPushPartial(ec *envContext, res result, err error) error {
	failure := newSyncFailure(ec, err, nil)
	res.sync.Error = protoError(failure)
	return &partialError{
		result: res,
		err:    failure,
		notice: fmt.Sprintf("本機已經寫入，但雲端同步沒有完成。不得重複送出同一個指令，請改執行 kuramai sync --env %s。", ec.env),
	}
}

func (c *cli) printDivergenceSummary(err error) {
	var failure *syncFailure
	if !errors.As(err, &failure) || !isDiverged(failure.err) {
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
