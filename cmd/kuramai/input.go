package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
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

func (in *inputFlag) read(dst any) (bool, error) {
	given := false
	var conflicts []string
	in.fs.Visit(func(f *flag.Flag) {
		given = given || f.Name == "input"
		if slices.Contains(in.fieldFlags, f.Name) {
			conflicts = append(conflicts, "--"+f.Name)
		}
	})
	if !given {
		return false, nil
	}
	if len(conflicts) > 0 {
		return false, usageErrorf("--input 不得與 %s 同時傳入", strings.Join(conflicts, "、"))
	}
	raw, err := in.load()
	if err != nil {
		return false, err
	}
	raw = bytes.TrimSpace(bytes.TrimPrefix(raw, utf8BOM))
	if !bytes.HasPrefix(raw, []byte("{")) {
		return false, usageErrorf("--input 的內容必須是單一 JSON 物件")
	}
	if err := decodeStrictJSON(raw, dst); err != nil {
		return false, usageErrorf("解析 --input：%v", err)
	}
	return true, nil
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
