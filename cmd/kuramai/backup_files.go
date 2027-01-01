package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/JayWu07291/kuramai/cliproto"
)

type backupFile struct {
	flag   string
	parent string
	dir    string
	root   *os.Root
	info   os.FileInfo
	name   string
	staged string
}

func unsafeTarget(format string, args ...any) error {
	return &codedError{cliproto.CodeUnsafePath, fmt.Errorf(format, args...)}
}

func (f *backupFile) checkTarget() error {
	info, err := f.root.Lstat(f.name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return unsafeTarget("%s 必須是一般檔案的路徑，不接受目錄、符號連結或裝置", f.flag)
	}
	return nil
}

func (f *backupFile) checkParent() error {
	resolved, err := os.Lstat(f.dir)
	if err != nil || !os.SameFile(resolved, f.info) || !isDir(f.parent, f.info) {
		return unsafeTarget("%s 的資料夾在備份途中被換掉，沒有輸出這個檔案", f.flag)
	}
	return nil
}

func checkFileName(flagName, raw string) error {
	path := raw[len(filepath.VolumeName(raw)):]
	switch path[strings.LastIndexAny(path, `/\`)+1:] {
	case "", ".", "..":
		return unsafeTarget("%s 必須是一般檔案的路徑，結尾不得是分隔符號、. 或 ..", flagName)
	}
	return nil
}

func checkDotDot(flagName, path string) error {
	var crossed error
	start := len(filepath.VolumeName(path))
	for end := start; end <= len(path); end++ {
		if end < len(path) && !os.IsPathSeparator(path[end]) {
			continue
		}
		part := path[start:end]
		start = end + 1
		switch {
		case part == "..":
			if crossed != nil {
				return crossed
			}
		case part != "" && part != "." && crossed == nil:
			info, err := os.Lstat(path[:end])
			switch {
			case err != nil:
				crossed = unsafeTarget("%s 的 .. 前面的資料夾無法使用：%w", flagName, err)
			case info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0:
				crossed = unsafeTarget("%s 的 .. 前面有資料夾連結，無法確定要輸出到哪裡，請改用不含 .. 的路徑", flagName)
			case !info.IsDir():
				crossed = unsafeTarget("%s 的 .. 前面不是資料夾", flagName)
			}
		}
	}
	return nil
}

func fromWorkingDir(raw string) (string, error) {
	volume := filepath.VolumeName(raw)
	rest := raw[len(volume):]
	if filepath.IsAbs(raw) || os.IsPathSeparator(rest[0]) {
		return raw, nil
	}
	dir, err := os.Getwd()
	if volume != "" {
		dir, err = filepath.Abs(volume + ".")
	}
	return dir + string(filepath.Separator) + rest, err
}

func openBackupFile(flagName, raw string) (*backupFile, error) {
	if err := checkFileName(flagName, raw); err != nil {
		return nil, err
	}
	path, err := fromWorkingDir(raw)
	if err != nil {
		return nil, err
	}
	if err := checkDotDot(flagName, path); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	f := &backupFile{flag: flagName, parent: filepath.Dir(abs), name: filepath.Base(abs)}
	if f.dir, err = filepath.EvalSymlinks(f.parent); err != nil {
		return nil, fmt.Errorf("%s 的資料夾無法使用：%w", flagName, err)
	}
	info, err := os.Stat(f.dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, unsafeTarget("%s 的上層路徑不是資料夾", flagName)
	}
	if f.root, err = os.OpenRoot(f.dir); err != nil {
		return nil, fmt.Errorf("%s 的資料夾無法使用：%w", flagName, err)
	}
	if f.info, err = f.root.Stat("."); err == nil {
		err = errors.Join(f.checkParent(), f.checkTarget())
	}
	if err != nil {
		_ = f.root.Close()
		return nil, err
	}
	return f, nil
}

func isDir(path string, want os.FileInfo) bool {
	info, err := os.Stat(path)
	return err == nil && os.SameFile(info, want)
}

func (f *backupFile) is(dir os.FileInfo, name string) bool {
	sameName := f.name == name || runtime.GOOS == "windows" && strings.EqualFold(f.name, name)
	return sameName && os.SameFile(f.info, dir)
}

func (f *backupFile) inside(root os.FileInfo) bool {
	for dir := f.dir; ; dir = filepath.Dir(dir) {
		if isDir(dir, root) {
			return true
		}
		if dir == filepath.Dir(dir) {
			return false
		}
	}
}

func deepestExisting(path string) (info os.FileInfo, missing string, err error) {
	for {
		info, err = os.Stat(path)
		if !errors.Is(err, fs.ErrNotExist) || path == filepath.Dir(path) {
			return info, missing, err
		}
		path, missing = filepath.Dir(path), filepath.Base(path)
	}
}

func (c *cli) openBackupTargets(out, local string) (files []*backupFile, err error) {
	dataDir, err := c.d.dataDir()
	if err != nil {
		return nil, err
	}
	existing, missing, err := deepestExisting(dataDir)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			closeBackupFiles(files)
			files = nil
		}
	}()
	targets := [][2]string{{"--out", out}}
	if local != "" {
		targets = append(targets, [2]string{"--include-local", local})
	}
	for _, target := range targets {
		f, err := openBackupFile(target[0], target[1])
		if err != nil {
			return files, err
		}
		files = append(files, f)
		if missing == "" && f.inside(existing) || missing != "" && f.is(existing, missing) {
			return files, unsafeTarget("%s 不得在 kuramai 的資料目錄裡，避免蓋掉帳本、憑證或對帳資料", f.flag)
		}
	}
	if len(files) == 2 && files[0].is(files[1].info, files[1].name) {
		return files, usageErrorf("--include-local 不得和 --out 是同一個檔案")
	}
	return files, nil
}

func (f *backupFile) stage(content []byte) error {
	if err := f.checkParent(); err != nil {
		return err
	}
	name := ".kuramai-backup-" + rand.Text() + ".tmp"
	tmp, err := f.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	f.staged = name
	_, err = tmp.Write(content)
	return errors.Join(err, tmp.Sync(), tmp.Close())
}

func (f *backupFile) publish() error {
	if err := f.checkTarget(); err != nil {
		return err
	}
	if err := f.checkParent(); err != nil {
		return err
	}
	if err := f.root.Rename(f.staged, f.name); err != nil {
		return err
	}
	f.staged = ""
	return nil
}

func closeBackupFiles(files []*backupFile) {
	for _, f := range files {
		if f.staged != "" {
			_ = f.root.Remove(f.staged)
		}
		_ = f.root.Close()
	}
}
