package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
	dir          string
	xcodeVer     string
	depsHash     string
	developerDir string
	sdkRoot      string
	toolchains   string
}

type cacheResult struct {
	handled  bool
	cached   bool
	exitCode int
}

type actoolPlan struct {
	key       string
	outDir    string
	plistPath string
	outDirIdx int
	plistIdx  int
}

type manifestEntry struct {
	Path    string `json:"path"`
	SHA256  string `json:"sha256,omitempty"`
	Size    int64  `json:"size,omitempty"`
	Symlink string `json:"symlink,omitempty"`
}

type cacheManifest struct {
	Files []manifestEntry `json:"files"`
}

func loadCacheConfig() cacheConfig {
	return cacheConfig{
		dir:          os.Getenv("IOSCACHE_DIR"),
		xcodeVer:     os.Getenv("IOSCACHE_XCODE_VER"),
		depsHash:     os.Getenv("IOSCACHE_DEPS_HASH"),
		developerDir: os.Getenv("DEVELOPER_DIR"),
		sdkRoot:      os.Getenv("SDKROOT"),
		toolchains:   os.Getenv("TOOLCHAINS"),
	}
}

func tryCache(realBin, tool string, args []string, cfg cacheConfig) cacheResult {
	if cfg.dir == "" {
		return cacheResult{}
	}
	target := tool
	var prefix []string
	toolArgs := args

	if tool == "xcrun" {
		if queryType := classifyXcrunQuery(args); queryType != "" {
			return tryQueryCache(realBin, tool, args, queryType == "path", cfg)
		}
		idx, sub := xcrunSubtoolIndex(args)
		if idx < 0 {
			return cacheResult{}
		}
		target = sub
		prefix = args[:idx+1]
		toolArgs = args[idx+1:]
	}

	switch target {
	case "swiftc":
		return trySwiftcCache(realBin, prefix, toolArgs, cfg)
	case "actool":
		return tryActoolCache(realBin, prefix, toolArgs, cfg)
	case "xcodebuild":
		if len(prefix) == 0 && len(toolArgs) == 1 && toolArgs[0] == "-version" {
			return tryQueryCache(realBin, tool, args, false, cfg)
		}
		if len(prefix) == 0 {
			return tryXcodebuildCache(realBin, toolArgs, cfg)
		}
	}
	return cacheResult{}
}

func xcrunFlagTakesValue(flag string) bool {
	switch flag {
	case "-sdk", "--sdk", "-toolchain", "--toolchain":
		return true
	default:
		return false
	}
}

func classifyXcrunQuery(args []string) string {
	if len(args) == 0 {
		return ""
	}
	kind := ""
	skipNext := false
	for i, a := range args {
		if skipNext {
			skipNext = false
			continue
		}
		if xcrunFlagTakesValue(a) {
			if i+1 >= len(args) {
				return ""
			}
			skipNext = true
			continue
		}
		switch a {
		case "--show-sdk-path", "--show-sdk-platform-path":
			kind = "path"
		case "--show-sdk-version", "--show-sdk-build-version":
			if kind == "" {
				kind = "value"
			}
		case "-f", "--find":
			if i+1 >= len(args) {
				return ""
			}
			skipNext = true
			kind = "path"
		default:
			return ""
		}
	}
	return kind
}

func xcrunSubtoolIndex(args []string) (int, string) {
	skipNext := false
	for i, a := range args {
		if skipNext {
			skipNext = false
			continue
		}
		if xcrunFlagTakesValue(a) {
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

func tryQueryCache(realBin, tool string, args []string, expectExistingPath bool, cfg cacheConfig) cacheResult {
	h := sha256.New()
	writeHashFields(h, "query-v2", cfg.xcodeVer, cfg.developerDir, cfg.sdkRoot, cfg.toolchains, tool)
	writeHashFields(h, args...)
	key := hex.EncodeToString(h.Sum(nil))
	entryFile := filepath.Join(cfg.dir, "query", key+".out")

	if data, err := os.ReadFile(entryFile); err == nil && len(bytes.TrimSpace(data)) > 0 {
		valid := true
		if expectExistingPath {
			p := strings.TrimSpace(string(data))
			if _, statErr := os.Stat(p); statErr != nil {
				valid = false
				_ = os.Remove(entryFile)
			}
		}
		if valid {
			_, _ = os.Stdout.Write(data)
			return cacheResult{handled: true, cached: true, exitCode: 0}
		}
	}

	var outBuf bytes.Buffer
	exitCode := runExec(realBin, args, io.MultiWriter(os.Stdout, &outBuf))
	if exitCode == 0 && len(bytes.TrimSpace(outBuf.Bytes())) > 0 {
		_ = writeFileAtomic(entryFile, outBuf.Bytes(), 0o644)
	}
	return cacheResult{handled: true, cached: false, exitCode: exitCode}
}

func swiftcCacheKey(prefix, swiftArgs []string, cfg cacheConfig) (string, string, bool) {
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
	writeHashFields(h, "swiftc-v2", cfg.xcodeVer, cfg.depsHash, cfg.developerDir, cfg.sdkRoot, cfg.toolchains)
	writeHashFields(h, prefix...)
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
	key, outPath, ok := swiftcCacheKey(prefix, swiftArgs, cfg)
	if !ok {
		return cacheResult{}
	}
	entryDir := filepath.Join(cfg.dir, "swiftc", key)
	entryObj := filepath.Join(entryDir, "output.o")
	if verifyDirManifest(entryDir, []string{"output.o"}) {
		if err := copyFile(entryObj, outPath); err == nil {
			return cacheResult{handled: true, cached: true, exitCode: 0}
		}
		_ = os.RemoveAll(entryDir)
	}

	fullArgs := append(append([]string(nil), prefix...), swiftArgs...)
	exitCode := runExec(realBin, fullArgs, os.Stdout)
	if exitCode == 0 {
		if info, err := os.Stat(outPath); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			_ = stageAndSwapDir(entryDir, func(stage string) error {
				if err := copyFile(outPath, filepath.Join(stage, "output.o")); err != nil {
					return err
				}
				return writeDirManifest(stage)
			})
		}
	}
	return cacheResult{handled: true, cached: false, exitCode: exitCode}
}

func parseActoolPlan(prefix, actoolArgs []string, cfg cacheConfig) (actoolPlan, bool) {
	plan := actoolPlan{outDirIdx: -1, plistIdx: -1}
	var flags []string
	var inputs []string

	for i := 0; i < len(actoolArgs); i++ {
		a := actoolArgs[i]
		switch a {
		case "--compile":
			if i+1 >= len(actoolArgs) {
				return actoolPlan{}, false
			}
			plan.outDir = actoolArgs[i+1]
			plan.outDirIdx = i + 1
			i++
		case "--output-partial-info-plist":
			if i+1 >= len(actoolArgs) {
				return actoolPlan{}, false
			}
			plan.plistPath = actoolArgs[i+1]
			plan.plistIdx = i + 1
			i++
		case "--platform", "--minimum-deployment-target", "--target-device", "--output-format", "--app-icon", "--alternate-app-icon", "--accent-color", "--widget-background-color-name", "--product-type", "--development-region":
			if i+1 >= len(actoolArgs) {
				return actoolPlan{}, false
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
	if plan.outDir == "" || plan.plistPath == "" || len(inputs) == 0 {
		return actoolPlan{}, false
	}

	h := sha256.New()
	writeHashFields(h, "actool-v2", cfg.xcodeVer, cfg.developerDir, cfg.sdkRoot, cfg.toolchains)
	writeHashFields(h, prefix...)
	writeHashFields(h, flags...)
	for _, in := range inputs {
		info, err := os.Stat(in)
		if err != nil {
			return actoolPlan{}, false
		}
		writeHashFields(h, "in", filepath.Base(in))
		if info.IsDir() {
			if err := hashDir(h, in); err != nil {
				return actoolPlan{}, false
			}
		} else {
			if err := hashFile(h, in); err != nil {
				return actoolPlan{}, false
			}
		}
	}
	plan.key = hex.EncodeToString(h.Sum(nil))
	return plan, true
}

func tryActoolCache(realBin string, prefix, actoolArgs []string, cfg cacheConfig) cacheResult {
	plan, ok := parseActoolPlan(prefix, actoolArgs, cfg)
	if !ok {
		return cacheResult{}
	}
	entryDir := filepath.Join(cfg.dir, "actool", plan.key)
	cachedOut := filepath.Join(entryDir, "out")
	cachedPlist := filepath.Join(entryDir, "partial.plist")
	cachedStdout := filepath.Join(entryDir, "stdout")

	if verifyDirManifest(entryDir, []string{"partial.plist", "out/Assets.car"}) {
		if err := copyTree(cachedOut, plan.outDir); err == nil {
			if err := copyFile(cachedPlist, plan.plistPath); err == nil {
				if data, readErr := os.ReadFile(cachedStdout); readErr == nil && len(data) > 0 {
					_, _ = os.Stdout.Write(data)
				}
				return cacheResult{handled: true, cached: true, exitCode: 0}
			}
		}
		_ = os.RemoveAll(entryDir)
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
	rewritten[plan.outDirIdx] = tmpOut
	rewritten[plan.plistIdx] = tmpPlist
	fullArgs := append(append([]string(nil), prefix...), rewritten...)

	var outBuf bytes.Buffer
	exitCode := runExec(realBin, fullArgs, io.MultiWriter(os.Stdout, &outBuf))
	if exitCode != 0 {
		return cacheResult{handled: true, cached: false, exitCode: exitCode}
	}

	if err := copyTree(tmpOut, plan.outDir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return cacheResult{handled: true, cached: false, exitCode: 1}
	}
	if err := copyFile(tmpPlist, plan.plistPath); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return cacheResult{handled: true, cached: false, exitCode: 1}
	}

	if _, err := os.Stat(filepath.Join(tmpOut, "Assets.car")); err == nil {
		_ = stageAndSwapDir(entryDir, func(stage string) error {
			if err := copyTree(tmpOut, filepath.Join(stage, "out")); err != nil {
				return err
			}
			if err := copyFile(tmpPlist, filepath.Join(stage, "partial.plist")); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(stage, "stdout"), outBuf.Bytes(), 0o644); err != nil {
				return err
			}
			return writeDirManifest(stage)
		})
	}
	return cacheResult{handled: true, cached: false, exitCode: 0}
}

func xcodebuildCacheKey(args []string, cwd string, cfg cacheConfig) (string, string, string, bool) {
	derivedPath := ""
	scheme := ""
	hasBuild := false
	var flags []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "-derivedDataPath":
			if i+1 >= len(args) {
				return "", "", "", false
			}
			derivedPath = args[i+1]
			i++
		case "-scheme":
			if i+1 >= len(args) {
				return "", "", "", false
			}
			scheme = args[i+1]
			flags = append(flags, a, scheme)
			i++
		case "clean":
			return "", "", "", false
		case "build":
			hasBuild = true
			flags = append(flags, a)
		default:
			flags = append(flags, a)
		}
	}
	if !hasBuild || derivedPath == "" {
		return "", "", "", false
	}
	if _, err := os.Stat(filepath.Join(cwd, "Package.swift")); err != nil {
		return "", "", "", false
	}

	h := sha256.New()
	writeHashFields(h, "xcodebuild-v2", cfg.xcodeVer, cfg.depsHash, cfg.developerDir, cfg.sdkRoot, cfg.toolchains)
	writeHashFields(h, flags...)
	if err := hashDir(h, cwd); err != nil {
		return "", "", "", false
	}
	return hex.EncodeToString(h.Sum(nil)), derivedPath, scheme, true
}

func tryXcodebuildCache(realBin string, args []string, cfg cacheConfig) cacheResult {
	cwd, err := os.Getwd()
	if err != nil {
		return cacheResult{}
	}
	key, derivedPath, scheme, ok := xcodebuildCacheKey(args, cwd, cfg)
	if !ok {
		return cacheResult{}
	}
	entryRoot := filepath.Join(cfg.dir, "xcodebuild", key)
	entryProducts := filepath.Join(entryRoot, "Build", "Products")
	targetProducts := filepath.Join(derivedPath, "Build", "Products")

	if verifyDirManifest(entryRoot, nil) && hasXcodebuildProduct(entryProducts, scheme) {
		if err := copyTree(entryProducts, targetProducts); err == nil {
			return cacheResult{handled: true, cached: true, exitCode: 0}
		}
		_ = os.RemoveAll(entryRoot)
	}

	exitCode := runExec(realBin, args, os.Stdout)
	if exitCode == 0 && hasXcodebuildProduct(targetProducts, scheme) {
		_ = stageAndSwapDir(entryRoot, func(stage string) error {
			if err := copyTree(targetProducts, filepath.Join(stage, "Build", "Products")); err != nil {
				return err
			}
			return writeDirManifest(stage)
		})
	}
	return cacheResult{handled: true, cached: false, exitCode: exitCode}
}

func hasXcodebuildProduct(productsDir, scheme string) bool {
	hasRegular := false
	hasSchemeProduct := scheme == ""
	_ = filepath.WalkDir(productsDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			info, statErr := d.Info()
			if statErr == nil && info.Size() > 0 {
				hasRegular = true
				if !hasSchemeProduct {
					base := d.Name()
					if base == scheme || base == "lib"+scheme+".a" || base == scheme+".o" {
						hasSchemeProduct = true
					}
				}
			}
		}
		return nil
	})
	return hasRegular && hasSchemeProduct
}

func writeDirManifest(dir string) error {
	var files []manifestEntry
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "." || rel == "manifest.json" || d.IsDir() {
			return nil
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			files = append(files, manifestEntry{Path: rel, Symlink: target})
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		sum, err := fileSHA256(p)
		if err != nil {
			return err
		}
		files = append(files, manifestEntry{Path: rel, SHA256: sum, Size: info.Size()})
		return nil
	})
	if err != nil {
		return err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	data, err := json.Marshal(cacheManifest{Files: files})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0o644)
}

func verifyDirManifest(dir string, required []string) bool {
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return false
	}
	var m cacheManifest
	if err := json.Unmarshal(raw, &m); err != nil || len(m.Files) == 0 {
		return false
	}
	seen := make(map[string]bool, len(m.Files))
	regularCount := 0
	for _, entry := range m.Files {
		full := filepath.Join(dir, filepath.FromSlash(entry.Path))
		info, err := os.Lstat(full)
		if err != nil {
			return false
		}
		if entry.Symlink != "" {
			if info.Mode()&os.ModeSymlink == 0 {
				return false
			}
			target, err := os.Readlink(full)
			if err != nil || target != entry.Symlink {
				return false
			}
			seen[entry.Path] = true
			continue
		}
		if !info.Mode().IsRegular() || info.Size() != entry.Size {
			return false
		}
		sum, err := fileSHA256(full)
		if err != nil || sum != entry.SHA256 {
			return false
		}
		regularCount++
		seen[entry.Path] = true
	}
	if regularCount == 0 {
		return false
	}
	for _, req := range required {
		if !seen[req] {
			return false
		}
	}
	return true
}

func fileSHA256(path string) (string, error) {
	h := sha256.New()
	if err := hashFile(h, path); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func runExec(bin string, args []string, stdout io.Writer) int {
	cmd := exec.Command(bin, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = stdout
	cmd.Stderr = os.Stderr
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
	return hashDirVisited(h, root, map[string]bool{})
}

func hashDirVisited(h io.Writer, root string, visited map[string]bool) error {
	walkRoot := root
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		walkRoot = resolved
	}
	if visited[walkRoot] {
		return nil
	}
	visited[walkRoot] = true

	var rels []string
	err := filepath.WalkDir(walkRoot, func(p string, d fs.DirEntry, err error) error {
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
		rel, err := filepath.Rel(walkRoot, p)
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
		full := filepath.Join(walkRoot, filepath.FromSlash(rel))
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
			resolvedInfo, statErr := os.Stat(full)
			if statErr != nil {
				return statErr
			}
			if resolvedInfo.IsDir() {
				if err := hashDirVisited(h, full, visited); err != nil {
					return err
				}
			} else if err := hashFile(h, full); err != nil {
				return err
			}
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

func copySymlink(src, dst string) error {
	target, err := os.Readlink(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	_ = os.Remove(dst)
	return os.Symlink(target, dst)
}

func copyFile(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return copySymlink(src, dst)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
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
			return copySymlink(p, target)
		}
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		return copyFile(p, target)
	})
}

func stageAndSwapDir(dstDir string, populate func(stage string) error) error {
	if err := os.MkdirAll(filepath.Dir(dstDir), 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dstDir), ".stage-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stage) }()

	if err := populate(stage); err != nil {
		return err
	}
	_ = os.RemoveAll(dstDir)
	return os.Rename(stage, dstDir)
}
