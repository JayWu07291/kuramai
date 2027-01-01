package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/JayWu07291/kuramai/reconcile"
)

type inputFlag struct {
	fs         *flag.FlagSet
	path       string
	stdin      io.Reader
	fieldFlags []string
}

func (c *cli) addInputFlag(fs *flag.FlagSet, fieldFlags ...string) *inputFlag {
	in := &inputFlag{fs: fs, stdin: c.d.stdin, fieldFlags: fieldFlags}
	fs.StringVar(&in.path, "input", "", "從 JSON 檔案讀取請求物件，- 代表標準輸入（與欄位旗標互斥）")
	return in
}

func (in *inputFlag) read(dst any) error {
	given := false
	var conflicts []string
	in.fs.Visit(func(f *flag.Flag) {
		given = given || f.Name == "input"
		if slices.Contains(in.fieldFlags, f.Name) {
			conflicts = append(conflicts, "--"+f.Name)
		}
	})
	if !given {
		return nil
	}
	if len(conflicts) > 0 {
		return usageErrorf("--input 不得與 %s 同時傳入", strings.Join(conflicts, "、"))
	}
	raw, err := in.load()
	if err != nil {
		return err
	}
	raw = bytes.TrimSpace(bytes.TrimPrefix(raw, utf8BOM))
	if !bytes.HasPrefix(raw, []byte("{")) {
		return usageErrorf("--input 的內容必須是單一 JSON 物件")
	}
	if err := decodeStrictJSON(raw, dst); err != nil {
		return usageErrorf("解析 --input：%v", err)
	}
	return nil
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func interruptibleReader(ctx context.Context, r io.Reader) io.Reader {
	start := sync.OnceValue(func() io.Reader {
		out, in := io.Pipe()
		context.AfterFunc(ctx, func() { _ = in.CloseWithError(ctx.Err()) })
		go func() {
			_, err := io.Copy(in, r)
			_ = in.CloseWithError(err)
		}()
		return out
	})
	return readerFunc(func(p []byte) (int, error) { return start().Read(p) })
}

func (c *cli) readStdinText() (string, error) {
	raw, err := io.ReadAll(c.d.stdin)
	if err != nil {
		return "", fmt.Errorf("讀取標準輸入：%w", err)
	}
	return string(bytes.TrimPrefix(raw, utf8BOM)), nil
}

func readBounded(path, label string, limit int64) ([]byte, error) {
	tooLarge := fmt.Errorf("%w：%s最多 %d MiB", reconcile.ErrInputTooLarge, label, limit>>20)
	unreadable := func(err error) error { return usageErrorf("讀取%s：%v", label, err) }
	f, err := os.Open(path)
	if err != nil {
		return nil, unreadable(err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, unreadable(err)
	}
	if info.Size() > limit {
		return nil, tooLarge
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, unreadable(err)
	}
	if int64(len(raw)) > limit {
		return nil, tooLarge
	}
	return raw, nil
}

func (in *inputFlag) load() ([]byte, error) {
	if in.path == "" {
		return nil, usageErrorf("--input 必須是檔案路徑或 -")
	}
	if in.path == "-" {
		raw, err := io.ReadAll(in.stdin)
		if err != nil {
			return nil, fmt.Errorf("讀取標準輸入：%w", err)
		}
		return raw, nil
	}
	raw, err := os.ReadFile(in.path)
	if err != nil {
		return nil, usageErrorf("讀取 --input 檔案：%v", err)
	}
	return raw, nil
}
