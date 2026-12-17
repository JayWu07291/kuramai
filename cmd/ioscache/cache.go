package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

type cacheConfig struct {
	dir      string
	xcodeVer string
	depsHash string
}

type cacheResult struct {
	handled  bool
	cached   bool
	exitCode int
}

func loadCacheConfig() cacheConfig {
	return cacheConfig{
		dir:      os.Getenv("IOSCACHE_DIR"),
		xcodeVer: os.Getenv("IOSCACHE_XCODE_VER"),
		depsHash: os.Getenv("IOSCACHE_DEPS_HASH"),
	}
}

func tryCache(realBin, tool string, args []string, cfg cacheConfig) cacheResult {
	if cfg.dir == "" {
		return cacheResult{}
	}
	if tool == "xcrun" {
		if isCacheableXcrunQuery(args) {
			return tryQueryCache(realBin, tool, args, cfg)
		}
		idx, sub := xcrunSubtoolIndex(args)
		if idx >= 0 {
			switch sub {
			case "swiftc":
				return trySwiftcCache(realBin, args[:idx+1], args[idx+1:], cfg)
			case "actool":
				return tryActoolCache(realBin, args[:idx+1], args[idx+1:], cfg)
			}
		}
		return cacheResult{}
	}
	switch tool {
	case "swiftc":
		return trySwiftcCache(realBin, nil, args, cfg)
	case "actool":
		return tryActoolCache(realBin, nil, args, cfg)
	case "xcodebuild":
		if len(args) == 1 && args[0] == "-version" {
			return tryQueryCache(realBin, tool, args, cfg)
		}
		return tryXcodebuildCache(realBin, args, cfg)
	}
	return cacheResult{}
}

func isCacheableXcrunQuery(args []string) bool {
	if len(args) == 0 {
		return false
	}
	hasQuery := false
	skipNext := false
	for i, a := range args {
		if skipNext {
			skipNext = false
			continue
		}
		switch a {
		case "-sdk", "--sdk", "-toolchain", "--toolchain":
			if i+1 >= len(args) {
				return false
			}
			skipNext = true
		case "--show-sdk-path", "--show-sdk-version", "--show-sdk-build-version", "--show-sdk-platform-path":
			hasQuery = true
		case "-f", "--find":
			if i+1 >= len(args) {
				return false
			}
			skipNext = true
			hasQuery = true
		default:
			return false
		}
	}
	return hasQuery
}

func xcrunSubtoolIndex(args []string) (int, string) {
	skipNext := false
	for i, a := range args {
		if skipNext {
			skipNext = false
			continue
		}
		switch a {
		case "-sdk", "--sdk", "-toolchain", "--toolchain":
			skipNext = true
			continue
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		return i, filepath.Base(a)
	}
	return -1, ""
}

func tryQueryCache(realBin, tool string, args []string, cfg cacheConfig) cacheResult {
	h := sha256.New()
	writeHashFields(h, "query-v1", cfg.xcodeVer, tool)
	writeHashFields(h, args...)
	key := hex.EncodeToString(h.Sum(nil))
	entryFile := filepath.Join(cfg.dir, "query", key+".out")

	if data, err := os.ReadFile(entryFile); err == nil {
		_, _ = os.Stdout.Write(data)
		return cacheResult{handled: true, cached: true, exitCode: 0}
	}

	var outBuf bytes.Buffer
	cmd := exec.Command(realBin, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = io.MultiWriter(os.Stdout, &outBuf)
	cmd.Stderr = os.Stderr
	exitCode := runCommandExitCode(cmd)
	if exitCode == 0 {
		_ = writeFileAtomic(entryFile, outBuf.Bytes(), 0o644)
	}
	return cacheResult{handled: true, cached: false, exitCode: exitCode}
}

func swiftcCacheKey(swiftArgs []string, cfg cacheConfig) (string, string, bool) {
	hasCompileOnly := false
	outPath := ""
	var swiftFiles []string
	var objcHeaders []string
	var flags []string

	for i := 0; i < len(swiftArgs); i++ {
		a := swiftArgs[i]
		switch a {
		case "-c", "-emit-object":
			hasCompileOnly = true
			flags = append(flags, a)
		case "-o":
			if i+1 >= len(swiftArgs) {
				return "", "", false
			}
			outPath = swiftArgs[i+1]
			i++
		case "-import-objc-header":
			if i+1 >= len(swiftArgs) {
				return "", "", false
			}
			objcHeaders = append(objcHeaders, swiftArgs[i+1])
			i++
		case "-emit-dependencies", "-emit-module", "-emit-module-path", "-emit-objc-header-path", "-output-file-map":
			return "", "", false
		default:
			if strings.HasSuffix(a, ".swift") && !strings.HasPrefix(a, "-") {
				swiftFiles = append(swiftFiles, a)
			} else {
				flags = append(flags, a)
			}
		}
	}
	if !hasCompileOnly || outPath == "" || len(swiftFiles) == 0 {
		return "", "", false
	}

	h := sha256.New()
	writeHashFields(h, "swiftc-v1", cfg.xcodeVer)
	writeHashFields(h, flags...)

	for _, hdr := range objcHeaders {
		writeHashFields(h, "hdr", filepath.Base(hdr))
		if err := hashFile(h, hdr); err != nil {
			return "", "", false
		}
	}

	type namedFile struct {
		base string
		path string
	}
	named := make([]namedFile, 0, len(swiftFiles))
	for _, f := range swiftFiles {
		named = append(named, namedFile{base: filepath.Base(f), path: f})
	}
	sort.Slice(named, func(i, j int) bool {
		if named[i].base != named[j].base {
			return named[i].base < named[j].base
		}
		return named[i].path < named[j].path
	})
	for _, nf := range named {
		writeHashFields(h, "swift", nf.base)
		if err := hashFile(h, nf.path); err != nil {
			return "", "", false
		}
	}
	return hex.EncodeToString(h.Sum(nil)), outPath, true
}

func trySwiftcCache(realBin string, prefix, swiftArgs []string, cfg cacheConfig) cacheResult {
	key, outPath, ok := swiftcCacheKey(swiftArgs, cfg)
	if !ok {
		return cacheResult{}
	}
	entryFile := filepath.Join(cfg.dir, "swiftc", key+".o")
	if _, err := os.Stat(entryFile); err == nil {
		if err := copyFile(entryFile, outPath); err == nil {
			return cacheResult{handled: true, cached: true, exitCode: 0}
		}
	}

	fullArgs := append(append([]string(nil), prefix...), swiftArgs...)
	cmd := exec.Command(realBin, fullArgs...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	exitCode := runCommandExitCode(cmd)
	if exitCode == 0 {
		_ = copyFileAtomic(outPath, entryFile)
	}
	return cacheResult{handled: true, cached: false, exitCode: exitCode}
}

func actoolCacheKey(actoolArgs []string, cfg cacheConfig) (string, string, string, int, int, bool) {
	outDir := ""
	plistPath := ""
	outDirIdx := -1
	plistIdx := -1
	var flags []string
	var inputs []string

	for i := 0; i < len(actoolArgs); i++ {
		a := actoolArgs[i]
		switch a {
		case "--compile":
			if i+1 >= len(actoolArgs) {
				return "", "", "", -1, -1, false
			}
			outDir = actoolArgs[i+1]
			outDirIdx = i + 1
			i++
		case "--output-partial-info-plist":
			if i+1 >= len(actoolArgs) {
				return "", "", "", -1, -1, false
			}
			plistPath = actoolArgs[i+1]
			plistIdx = i + 1
			i++
		case "--platform", "--minimum-deployment-target", "--target-device", "--output-format", "--app-icon", "--alternate-app-icon", "--accent-color", "--widget-background-color-name", "--product-type", "--development-region":
			if i+1 >= len(actoolArgs) {
				return "", "", "", -1, -1, false
			}
			flags = append(flags, a, actoolArgs[i+1])
			i++
		default:
			if strings.HasPrefix(a, "-") {
				flags = append(flags, a)
			} else {
				inputs = append(inputs, a)
			}
		}
	}
	if outDir == "" || plistPath == "" || len(inputs) == 0 {
		return "", "", "", -1, -1, false
	}

	h := sha256.New()
	writeHashFields(h, "actool-v1", cfg.xcodeVer)
	writeHashFields(h, flags...)
	for _, in := range inputs {
		info, err := os.Stat(in)
		if err != nil {
			return "", "", "", -1, -1, false
		}
		writeHashFields(h, "in", filepath.Base(in))
		if info.IsDir() {
			if err := hashDir(h, in); err != nil {
				return "", "", "", -1, -1, false
			}
		} else {
			if err := hashFile(h, in); err != nil {
				return "", "", "", -1, -1, false
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)), outDir, plistPath, outDirIdx, plistIdx, true
}

func tryActoolCache(realBin string, prefix, actoolArgs []string, cfg cacheConfig) cacheResult {
	key, outDir, plistPath, outDirIdx, plistIdx, ok := actoolCacheKey(actoolArgs, cfg)
	if !ok {
		return cacheResult{}
	}
	entryDir := filepath.Join(cfg.dir, "actool", key)
	cachedOut := filepath.Join(entryDir, "out")
	cachedPlist := filepath.Join(entryDir, "partial.plist")
	cachedStdout := filepath.Join(entryDir, "stdout")

	if _, err := os.Stat(cachedPlist); err == nil {
		if err := copyTree(cachedOut, outDir); err == nil {
			if err := copyFile(cachedPlist, plistPath); err == nil {
				if data, readErr := os.ReadFile(cachedStdout); readErr == nil && len(data) > 0 {
					_, _ = os.Stdout.Write(data)
				}
				return cacheResult{handled: true, cached: true, exitCode: 0}
			}
		}
	}

	tmpBase, err := os.MkdirTemp("", "ioscache-actool-*")
	if err != nil {
		return cacheResult{}
	}
	defer func() { _ = os.RemoveAll(tmpBase) }()

	tmpOut := filepath.Join(tmpBase, "out")
	if err := os.MkdirAll(tmpOut, 0o755); err != nil {
		return cacheResult{}
	}
	tmpPlist := filepath.Join(tmpBase, "partial.plist")

	rewritten := append([]string(nil), actoolArgs...)
	rewritten[outDirIdx] = tmpOut
	rewritten[plistIdx] = tmpPlist
	fullArgs := append(append([]string(nil), prefix...), rewritten...)

	var outBuf bytes.Buffer
	cmd := exec.Command(realBin, fullArgs...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = io.MultiWriter(os.Stdout, &outBuf)
	cmd.Stderr = os.Stderr
	exitCode := runCommandExitCode(cmd)
	if exitCode != 0 {
		return cacheResult{handled: true, cached: false, exitCode: exitCode}
	}

	if err := copyTree(tmpOut, outDir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return cacheResult{handled: true, cached: false, exitCode: 1}
	}
	if err := copyFile(tmpPlist, plistPath); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return cacheResult{handled: true, cached: false, exitCode: 1}
	}

	_ = commitActoolCache(entryDir, tmpOut, tmpPlist, outBuf.Bytes())
	return cacheResult{handled: true, cached: false, exitCode: 0}
}

func commitActoolCache(entryDir, tmpOut, tmpPlist string, stdout []byte) error {
	if err := os.MkdirAll(filepath.Dir(entryDir), 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(entryDir), ".stage-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stage) }()

	if err := copyTree(tmpOut, filepath.Join(stage, "out")); err != nil {
		return err
	}
	if err := copyFile(tmpPlist, filepath.Join(stage, "partial.plist")); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stage, "stdout"), stdout, 0o644); err != nil {
		return err
	}
	_ = os.RemoveAll(entryDir)
	return os.Rename(stage, entryDir)
}

func xcodebuildCacheKey(args []string, cwd string, cfg cacheConfig) (string, string, bool) {
	derivedPath := ""
	hasBuild := false
	var flags []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "-derivedDataPath":
			if i+1 >= len(args) {
				return "", "", false
			}
			derivedPath = args[i+1]
			i++
		case "clean":
			return "", "", false
		case "build":
			hasBuild = true
			flags = append(flags, a)
		default:
			flags = append(flags, a)
		}
	}
	if !hasBuild || derivedPath == "" {
		return "", "", false
	}
	if _, err := os.Stat(filepath.Join(cwd, "Package.swift")); err != nil {
		return "", "", false
	}

	h := sha256.New()
	writeHashFields(h, "xcodebuild-v1", cfg.xcodeVer, cfg.depsHash)
	writeHashFields(h, flags...)
	if err := hashDir(h, cwd); err != nil {
		return "", "", false
	}
	return hex.EncodeToString(h.Sum(nil)), derivedPath, true
}

func tryXcodebuildCache(realBin string, args []string, cfg cacheConfig) cacheResult {
	cwd, err := os.Getwd()
	if err != nil {
		return cacheResult{}
	}
	key, derivedPath, ok := xcodebuildCacheKey(args, cwd, cfg)
	if !ok {
		return cacheResult{}
	}
	entryProducts := filepath.Join(cfg.dir, "xcodebuild", key, "Build", "Products")
	targetProducts := filepath.Join(derivedPath, "Build", "Products")

	if info, err := os.Stat(entryProducts); err == nil && info.IsDir() {
		if err := copyTree(entryProducts, targetProducts); err == nil {
			return cacheResult{handled: true, cached: true, exitCode: 0}
		}
	}

	cmd := exec.Command(realBin, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	exitCode := runCommandExitCode(cmd)
	if exitCode == 0 {
		if info, err := os.Stat(targetProducts); err == nil && info.IsDir() {
			_ = commitDirAtomic(targetProducts, entryProducts)
		}
	}
	return cacheResult{handled: true, cached: false, exitCode: exitCode}
}

func runCommandExitCode(cmd *exec.Cmd) int {
	err := cmd.Run()
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	fmt.Fprintln(os.Stderr, err)
	return 1
}

func writeHashFields(h io.Writer, fields ...string) {
	for _, f := range fields {
		_, _ = io.WriteString(h, f)
		_, _ = h.Write([]byte{0})
	}
	_, _ = h.Write([]byte{'\n'})
}

func hashFile(h io.Writer, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = io.Copy(h, f)
	if err != nil {
		return err
	}
	_, _ = h.Write([]byte{0})
	return nil
}

func hashDir(h io.Writer, root string) error {
	var rels []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() && (name == ".build" || name == ".git" || name == ".swiftpm") {
			return filepath.SkipDir
		}
		if name == ".DS_Store" || d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rels = append(rels, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(rels)
	for _, rel := range rels {
		full := filepath.Join(root, filepath.FromSlash(rel))
		info, err := os.Lstat(full)
		if err != nil {
			return err
		}
		writeHashFields(h, "file", rel)
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(full)
			if err != nil {
				return err
			}
			writeHashFields(h, "symlink", target)
			continue
		}
		if err := hashFile(h, full); err != nil {
			return err
		}
	}
	return nil
}

func writeFileAtomic(dst string, data []byte, perm fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, dst)
}

func copyFile(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		_ = os.Remove(dst)
		return os.Symlink(target, dst)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func copyFileAtomic(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	return writeFileAtomic(dst, data, info.Mode().Perm())
}

func copyTree(srcDir, dstDir string) error {
	return filepath.WalkDir(srcDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dstDir, rel)
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			linkTarget, err := os.Readlink(p)
			if err != nil {
				return err
			}
			_ = os.Remove(target)
			return os.Symlink(linkTarget, target)
		}
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		return copyFile(p, target)
	})
}

func commitDirAtomic(srcDir, dstDir string) error {
	if err := os.MkdirAll(filepath.Dir(dstDir), 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dstDir), ".stage-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stage) }()

	if err := copyTree(srcDir, stage); err != nil {
		return err
	}
	_ = os.RemoveAll(dstDir)
	return os.Rename(stage, dstDir)
}
