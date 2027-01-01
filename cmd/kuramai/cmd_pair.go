package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/JayWu07291/kuramai/cliproto"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

func (c *cli) openCredStore() (string, kuramaisync.CredStore, error) {
	dir, err := c.d.dataDir()
	if err != nil {
		return "", nil, err
	}
	store, err := c.d.credStore(dir)
	return dir, store, err
}

func (c *cli) runPairShow(_ context.Context, args []string) error {
	fs := c.newFlagSet("kuramai pair show")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	_, credStore, err := c.openCredStore()
	if err != nil {
		return err
	}
	creds, err := credStore.Load(c.env.val)
	if err != nil {
		return err
	}
	pairStr, err := kuramaisync.EncodePair(creds)
	if err != nil {
		return err
	}
	res := result{data: cliproto.PairShowResult{Env: cliproto.Env(c.env.val), PairString: pairStr}}
	if !c.json {
		qrText, err := renderTerminalQR(pairStr)
		if err != nil {
			return err
		}
		res.text = func(w io.Writer) {
			_, _ = fmt.Fprintf(w, "%s\n配對字串（請掃描上方 QR code 或複製貼至 iPhone App）：\n%s\n", qrText, pairStr)
		}
	}
	c.emit(res)
	return nil
}

type trackedCredStore struct {
	kuramaisync.CredStore
	saved bool
}

func (s *trackedCredStore) Save(creds kuramaisync.Credentials) error {
	err := s.CredStore.Save(creds)
	s.saved = err == nil
	return err
}

type trackedDeleteCredStore struct {
	kuramaisync.CredStore
	deleted bool
}

func (s *trackedDeleteCredStore) Delete(env string) error {
	err := s.CredStore.Delete(env)
	s.deleted = err == nil
	return err
}

func (c *cli) runPairJoin(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai pair join")
	pairString := fs.String("pair-string", "", "配對字串；建議用 - 從標準輸入讀取，直接寫在指令裡會留在 shell 歷史")
	in := c.addInputFlag(fs, "pair-string")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	raw, err := c.readPairString(in, *pairString)
	if err != nil {
		return err
	}
	creds, err := kuramaisync.DecodePair(raw, c.env.val)
	if err != nil {
		return err
	}
	if err := c.rejectOtherBucket(creds); err != nil {
		return err
	}
	ec, err := c.openEnv(ctx)
	if err != nil {
		return err
	}
	defer ec.close()

	tracked := &trackedCredStore{CredStore: ec.creds}
	ec.coord = c.newCoordinator(filepath.Dir(ec.dbPath), tracked, ec.store)
	pulled, err := ec.coord.Pair(ctx, creds)
	if !tracked.saved {
		return err
	}
	if err != nil {
		err = newSyncFailure(ctx, ec, err, pulled.Divergence)
	}
	version, verr := ec.store.LedgerVersion(context.WithoutCancel(ctx))
	err = errors.Join(err, verr)
	data := cliproto.PairJoinResult{Env: cliproto.Env(ec.env), KeyID: creds.KeyID, LedgerVersion: version}
	res := result{
		data: data,
		sync: &cliproto.SyncResult{PullUpdated: pulled.Updated, Seq: pulled.RemoteSeq},
		text: func(w io.Writer) {
			_, _ = fmt.Fprintf(w, "已完成 %s 環境配對（key_id=%s）：拉取更新=%t（seq=%d）\n", data.Env, data.KeyID, pulled.Updated, pulled.RemoteSeq)
		},
	}
	if err != nil {
		res.sync.Error = protoError(err)
		return &partialError{result: res, err: err,
			notice: fmt.Sprintf("憑證已經儲存，但拉取雲端帳本沒有完成。請執行 kuramai sync --env %s 完成同步。", ec.env)}
	}
	c.emit(res)
	return nil
}

func (c *cli) rejectOtherBucket(incoming kuramaisync.Credentials) error {
	dir, credStore, err := c.openCredStore()
	if err != nil {
		return err
	}
	existing, err := credStore.Load(c.env.val)
	if errors.Is(err, kuramaisync.ErrNotPaired) {
		return c.rejectLeftoverSyncState(dir)
	}
	if err != nil {
		return fmt.Errorf("讀不到現有憑證，沒有匯入配對字串（憑證檔損毀時請先執行 kuramai pair remove --env %s）：%w", c.env.val, err)
	}
	if existing.Endpoint != incoming.Endpoint || existing.Bucket != incoming.Bucket {
		return usageErrorf("%s 環境已經配對到另一個 R2 bucket，請先執行 kuramai pair remove --env %s 再重新配對", c.env.val, c.env.val)
	}
	return nil
}

func (c *cli) rejectLeftoverSyncState(dir string) error {
	for _, path := range []string{c.ledgerFile(dir), c.syncStateFile(dir)} {
		_, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	return usageErrorf("%s 環境還留著上一次配對的同步狀態，請先執行 kuramai pair remove --env %s 清除，再重新配對", c.env.val, c.env.val)
}

func (c *cli) readPairString(in *inputFlag, fromFlag string) (string, error) {
	var req cliproto.PairJoinRequest
	if err := in.read(&req); err != nil {
		return "", err
	}
	raw := req.PairString
	if fromFlag != "" {
		raw = fromFlag
	}
	if fromFlag == "-" {
		piped, err := io.ReadAll(c.d.stdin)
		if err != nil {
			return "", fmt.Errorf("讀取標準輸入：%w", err)
		}
		raw = string(bytes.TrimPrefix(piped, utf8BOM))
	}
	if strings.TrimSpace(raw) == "" {
		return "", usageErrorf("pair join 必須用 --pair-string -（從標準輸入讀取）、--pair-string <字串> 或 --input 的 pair_string 提供配對字串")
	}
	return raw, nil
}

func (c *cli) runPairRemove(_ context.Context, args []string) error {
	fs := c.newFlagSet("kuramai pair remove")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	dir, credStore, err := c.openCredStore()
	if err != nil {
		return err
	}
	data := cliproto.PairRemoveResult{Env: cliproto.Env(c.env.val)}
	tracked := &trackedDeleteCredStore{CredStore: credStore}
	if err := c.newCoordinator(dir, tracked, nil).Unpair(); err != nil {
		if !tracked.deleted {
			return err
		}
		res := result{data: data, text: func(w io.Writer) {
			_, _ = fmt.Fprintf(w, "已移除 %s 環境憑證，但本機同步狀態還沒有清除。\n", data.Env)
		}}
		return &partialError{result: res, err: fmt.Errorf("憑證已經移除，但清除本機同步狀態失敗，可以重新執行 pair remove：%w", err),
			notice: fmt.Sprintf("請執行 kuramai pair remove --env %s 再清除一次本機同步狀態。", data.Env)}
	}
	c.emit(result{data: data, text: func(w io.Writer) {
		_, _ = fmt.Fprintf(w, "已解除 %s 環境配對，本機帳本保留。\n", data.Env)
	}})
	return nil
}
