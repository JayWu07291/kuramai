package main

import (
	"bufio"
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
	"regexp"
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

func (c cacheConfig) writeEnvHash(h io.Writer, tag string, extra ...string) {
	fields := []string{tag, c.xcodeVer, c.developerDir, c.sdkRoot, c.toolchains}
	fields = append(fields, extra...)
	writeHashFields(h, fields...)
}

type cacheResult struct {
	handled  bool
	cached   bool
	exitCode int
}

type xcrunQueryKind uint8

const (
	queryNone xcrunQueryKind = iota
	queryValue
	queryPath
)

type xcrunInvocation struct {
	queryKind  xcrunQueryKind
	subtoolIdx int
	subtool    string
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

type queryCacheEntry struct {
	Value  string `json:"value"`
	SHA256 string `json:"sha256"`
}

var reHeaderInclude = regexp.MustCompile(`^\s*#\s*(?:include|import)\s*([<"])([^>"]+)[>"]`)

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
		inv := parseXcrunInvocation(args)
		if inv.queryKind != queryNone {
			return tryQueryCache(realBin, tool, args, inv.queryKind == queryPath, cfg)
		}
		if inv.subtoolIdx < 0 {
			return cacheResult{}
		}
		target = inv.subtool
		prefix = args[:inv.subtoolIdx+1]
		toolArgs = args[inv.subtoolIdx+1:]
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

func parseXcrunInvocation(args []string) xcrunInvocation {
	inv := xcrunInvocation{subtoolIdx: -1}
	if len(args) == 0 {
		return inv
	}
	allQueryFlags := true
	queryKind := queryNone
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "-sdk", "--sdk", "-toolchain", "--toolchain":
			if i+1 >= len(args) {
				return xcrunInvocation{subtoolIdx: -1}
			}
			i++
		case "--show-sdk-path", "--show-sdk-platform-path":
			queryKind = queryPath
		case "--show-sdk-version", "--show-sdk-build-version":
			if queryKind == queryNone {
				queryKind = queryValue
			}
		case "-f", "--find":
			if i+1 >= len(args) {
				return xcrunInvocation{subtoolIdx: -1}
			}
			i++
			queryKind = queryPath
		default:
			allQueryFlags = false
			if !strings.HasPrefix(a, "-") && inv.subtoolIdx < 0 {
				inv.subtoolIdx = i
				inv.subtool = filepath.Base(a)
			}
		}
	}
	if allQueryFlags && queryKind != queryNone {
		inv.queryKind = queryKind
		inv.subtoolIdx = -1
		inv.subtool = ""
	}
	return inv
}

func tryQueryCache(realBin, tool string, args []string, expectExistingPath bool, cfg cacheConfig) cacheResult {
	h := sha256.New()
	cfg.writeEnvHash(h, "query-v3", tool)
	writeHashFields(h, args...)
	key := hex.EncodeToString(h.Sum(nil))
	entryFile := filepath.Join(cfg.dir, "query", key+".json")

	if raw, err := os.ReadFile(entryFile); err == nil {
		var entry queryCacheEntry
		if json.Unmarshal(raw, &entry) == nil && len(strings.TrimSpace(entry.Value)) > 0 && sha256Hex([]byte(entry.Value)) == entry.SHA256 {
			valid := true
			if expectExistingPath {
				p := strings.TrimSpace(entry.Value)
				if _, statErr := os.Stat(p); statErr != nil {
					valid = false
				}
			}
			if valid {
				_, _ = io.WriteString(os.Stdout, entry.Value)
				return cacheResult{handled: true, cached: true, exitCode: 0}
			}
		}
		_ = os.Remove(entryFile)
	}

	var outBuf bytes.Buffer
	exitCode := runExec(realBin, args, io.MultiWriter(os.Stdout, &outBuf))
	if exitCode == 0 && len(bytes.TrimSpace(outBuf.Bytes())) > 0 {
		val := outBuf.String()
		if payload, err := json.Marshal(queryCacheEntry{Value: val, SHA256: sha256Hex([]byte(val))}); err == nil {
			_ = writeFileAtomic(entryFile, payload, 0o644)
		}
	}
	return cacheResult{handled: true, cached: false, exitCode: exitCode}
}

func swiftcCacheKey(prefix, swiftArgs []string, cfg cacheConfig) (string, string, bool) {
	hasCompileOnly := false
	outPath := ""
	var swiftFiles []string
	var objcHeaders []string
	var includeDirs []string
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
		case "-I":
			if i+1 >= len(swiftArgs) {
				return "", "", false
			}
			includeDirs = append(includeDirs, swiftArgs[i+1])
			flags = append(flags, a, swiftArgs[i+1])
			i++
		case "-emit-dependencies", "-emit-module", "-emit-module-path", "-emit-objc-header-path", "-output-file-map":
			return "", "", false
		default:
			if strings.HasPrefix(a, "-I") && len(a) > 2 {
				includeDirs = append(includeDirs, a[2:])
				flags = append(flags, a)
			} else if strings.HasSuffix(a, ".swift") && !strings.HasPrefix(a, "-") {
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
	cfg.writeEnvHash(h, "swiftc-v3", cfg.depsHash)
	writeHashFields(h, prefix...)
	writeHashFields(h, flags...)

	visitedHeaders := map[string]bool{}
	for _, hdr := range objcHeaders {
		if err := hashHeaderTree(h, hdr, includeDirs, visitedHeaders); err != nil {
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

func hashHeaderTree(h io.Writer, hdrPath string, includeDirs []string, visited map[string]bool) error {
	norm := normalizePath(hdrPath)
	if visited[norm] {
		return nil
	}
	visited[norm] = true

	writeHashFields(h, "hdr", filepath.Base(hdrPath))
	if err := hashFile(h, hdrPath); err != nil {
		return err
	}

	f, err := os.Open(hdrPath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	hdrDir := filepath.Dir(hdrPath)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 16*1024), 512*1024)
	for scanner.Scan() {
		m := reHeaderInclude.FindStringSubmatch(scanner.Text())
		if m == nil {
			continue
		}
		delim, inc := m[1], m[2]
		if delim == `"` {
			resolved, ok := resolveHeader(inc, append([]string{hdrDir}, includeDirs...))
			if !ok {
				return fmt.Errorf("unresolved local header %q from %q", inc, hdrPath)
			}
			if err := hashHeaderTree(h, resolved, includeDirs, visited); err != nil {
				return err
			}
			continue
		}
		if resolved, ok := resolveHeader(inc, includeDirs); ok {
			if err := hashHeaderTree(h, resolved, includeDirs, visited); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}

func resolveHeader(inc string, dirs []string) (string, bool) {
	for _, d := range dirs {
		c := filepath.Join(d, filepath.FromSlash(inc))
		if info, err := os.Stat(c); err == nil && info.Mode().IsRegular() {
			return c, true
		}
	}
	return "", false
}

func trySwiftcCache(realBin string, prefix, swiftArgs []string, cfg cacheConfig) cacheResult {
	key, outPath, ok := swiftcCacheKey(prefix, swiftArgs, cfg)
	if !ok {
		return cacheResult{}
	}
	entryDir := filepath.Join(cfg.dir, "swiftc", key)
	if restoreVerifiedCache(entryDir, []string{"output.o"}, func() error {
		return copyFile(filepath.Join(entryDir, "output.o"), outPath)
	}) {
		return cacheResult{handled: true, cached: true, exitCode: 0}
	}

	fullArgs := append(append([]string(nil), prefix...), swiftArgs...)
	exitCode := runExec(realBin, fullArgs, os.Stdout)
	if exitCode == 0 {
		if info, err := os.Stat(outPath); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			_ = saveVerifiedCache(entryDir, func(stage string) error {
				return copyFile(outPath, filepath.Join(stage, "output.o"))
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
	cfg.writeEnvHash(h, "actool-v3")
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

	if restoreVerifiedCache(entryDir, []string{"partial.plist", "out/Assets.car"}, func() error {
		if err := copyTree(cachedOut, plan.outDir); err != nil {
			return err
		}
		if err := copyFile(cachedPlist, plan.plistPath); err != nil {
			return err
		}
		if data, readErr := os.ReadFile(cachedStdout); readErr == nil && len(data) > 0 {
			_, _ = os.Stdout.Write(data)
		}
		return nil
	}) {
		return cacheResult{handled: true, cached: true, exitCode: 0}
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
		_ = saveVerifiedCache(entryDir, func(stage string) error {
			if err := copyTree(tmpOut, filepath.Join(stage, "out")); err != nil {
				return err
			}
			if err := copyFile(tmpPlist, filepath.Join(stage, "partial.plist")); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(stage, "stdout"), outBuf.Bytes(), 0o644)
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
	cfg.writeEnvHash(h, "xcodebuild-v3", cfg.depsHash)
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

	if hasXcodebuildProduct(entryProducts, scheme) && restoreVerifiedCache(entryRoot, nil, func() error {
		if err := copyTree(entryProducts, targetProducts); err != nil {
			_ = os.RemoveAll(targetProducts)
			return err
		}
		return nil
	}) {
		return cacheResult{handled: true, cached: true, exitCode: 0}
	}

	exitCode := runExec(realBin, args, os.Stdout)
	if exitCode == 0 && hasXcodebuildProduct(targetProducts, scheme) {
		_ = saveVerifiedCache(entryRoot, func(stage string) error {
			return copyTree(targetProducts, filepath.Join(stage, "Build", "Products"))
		})
	}
	return cacheResult{handled: true, cached: false, exitCode: exitCode}
}

func restoreVerifiedCache(entryDir string, required []string, restore func() error) bool {
	if !verifyDirManifest(entryDir, required) {
		_ = os.RemoveAll(entryDir)
		return false
	}
	if err := restore(); err != nil {
		_ = os.RemoveAll(entryDir)
		return false
	}
	return true
}

func saveVerifiedCache(entryDir string, populate func(stage string) error) error {
	return stageAndSwapDir(entryDir, func(stage string) error {
		if err := populate(stage); err != nil {
			return err
		}
		return writeDirManifest(stage)
	})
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

func collectDirEntries(dir string) ([]string, error) {
	var rels []string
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
		rels = append(rels, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(rels)
	return rels, nil
}

func isSafeRelativeSymlink(root, linkPath, target string) bool {
	if target == "" || filepath.IsAbs(target) {
		return false
	}
	cleanRoot := normalizePath(root)
	resolved := filepath.Clean(filepath.Join(filepath.Dir(linkPath), filepath.FromSlash(target)))
	if final, err := filepath.EvalSymlinks(linkPath); err == nil {
		resolved = final
	}
	rel, err := filepath.Rel(cleanRoot, resolved)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func inspectManifestEntry(dir, rel string) (manifestEntry, error) {
	full := filepath.Join(dir, filepath.FromSlash(rel))
	info, err := os.Lstat(full)
	if err != nil {
		return manifestEntry{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(full)
		if err != nil {
			return manifestEntry{}, err
		}
		if !isSafeRelativeSymlink(dir, full, target) {
			return manifestEntry{}, fmt.Errorf("unsafe symlink %q -> %q", rel, target)
		}
		return manifestEntry{Path: rel, Symlink: target}, nil
	}
	if !info.Mode().IsRegular() {
		return manifestEntry{}, fmt.Errorf("unsupported file type %q", rel)
	}
	sum, err := fileSHA256(full)
	if err != nil {
		return manifestEntry{}, err
	}
	return manifestEntry{Path: rel, SHA256: sum, Size: info.Size()}, nil
}

func writeDirManifest(dir string) error {
	rels, err := collectDirEntries(dir)
	if err != nil {
		return err
	}
	files := make([]manifestEntry, 0, len(rels))
	for _, rel := range rels {
		entry, err := inspectManifestEntry(dir, rel)
		if err != nil {
			return err
		}
		files = append(files, entry)
	}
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
	actualRels, err := collectDirEntries(dir)
	if err != nil || len(actualRels) != len(m.Files) {
		return false
	}
	actualSet := make(map[string]bool, len(actualRels))
	for _, r := range actualRels {
		actualSet[r] = true
	}

	seen := make(map[string]bool, len(m.Files))
	regularSizes := make(map[string]int64, len(m.Files))
	for _, entry := range m.Files {
		cleanRel := filepath.ToSlash(filepath.Clean(filepath.FromSlash(entry.Path)))
		if cleanRel != entry.Path || strings.HasPrefix(cleanRel, "/") || cleanRel == ".." || strings.HasPrefix(cleanRel, "../") {
			return false
		}
		if !actualSet[entry.Path] || seen[entry.Path] {
			return false
		}
		got, err := inspectManifestEntry(dir, entry.Path)
		if err != nil || got != entry {
			return false
		}
		if got.Symlink == "" {
			regularSizes[got.Path] = got.Size
		}
		seen[entry.Path] = true
	}
	if len(regularSizes) == 0 || len(seen) != len(actualRels) {
		return false
	}
	for _, req := range required {
		if regularSizes[req] <= 0 {
			return false
		}
	}
	return true
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func copyFileContent(dst io.Writer, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = io.Copy(dst, f)
	return err
}

func fileSHA256(path string) (string, error) {
	h := sha256.New()
	if err := copyFileContent(h, path); err != nil {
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
	if err := copyFileContent(h, path); err != nil {
		return err
	}
	_, _ = h.Write([]byte{0})
	return nil
}

func hashDir(h io.Writer, root string) error {
	return hashDirVisited(h, root, map[string]bool{})
}

func hashDirVisited(h io.Writer, root string, visited map[string]bool) error {
	walkRoot := normalizePath(root)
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

	tmp, err := os.CreateTemp(filepath.Dir(dst), ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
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
