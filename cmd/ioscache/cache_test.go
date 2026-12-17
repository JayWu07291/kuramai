package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestParseXcrunInvocation(t *testing.T) {
	cases := []struct {
		args      []string
		wantQuery xcrunQueryKind
		wantSub   string
	}{
		{[]string{"--sdk", "iphoneos", "--show-sdk-path"}, queryPath, ""},
		{[]string{"--sdk", "iphoneos", "--show-sdk-version"}, queryValue, ""},
		{[]string{"--sdk", "iphoneos", "--show-sdk-build-version"}, queryValue, ""},
		{[]string{"--sdk", "iphoneos", "--find", "clang"}, queryPath, ""},
		{[]string{"--sdk", "iphoneos", "swiftc", "-O", "a.swift"}, queryNone, "swiftc"},
		{[]string{"actool", "--compile", "/tmp/a"}, queryNone, "actool"},
		{[]string{"--toolchain", "default", "/usr/bin/clang", "-v"}, queryNone, "clang"},
		{[]string{"--sdk", "iphoneos"}, queryNone, ""},
	}
	for _, tc := range cases {
		inv := parseXcrunInvocation(tc.args)
		if inv.queryKind != tc.wantQuery || inv.subtool != tc.wantSub {
			t.Errorf("parseXcrunInvocation(%v) = %+v, want query=%v sub=%q", tc.args, inv, tc.wantQuery, tc.wantSub)
		}
	}
}

func TestFileSHA256MatchesStandardDigest(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "sample.bin")
	content := []byte("hello-ioscache")
	if err := os.WriteFile(p, content, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := fileSHA256(p)
	if err != nil {
		t.Fatal(err)
	}
	want := sha256Hex(content)
	if got != want {
		t.Fatalf("fileSHA256 = %s, want %s", got, want)
	}
}

func TestSwiftcCacheKeyTracksIndirectLocalHeaders(t *testing.T) {
	tmp := t.TempDir()
	dirA := filepath.Join(tmp, "run-1")
	dirB := filepath.Join(tmp, "run-2")
	for _, d := range []string{dirA, dirB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "Inner.h"), []byte("#define MYGO_ABI 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "MyGo.h"), []byte("#include \"Inner.h\"\nvoid mygo_start(void);\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "App.swift"), []byte("struct App {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := cacheConfig{dir: filepath.Join(tmp, "cache"), xcodeVer: "Xcode-26.6", depsHash: "dep1"}
	prefix := []string{"--sdk", "iphoneos", "swiftc"}
	mkArgs := func(d string) []string {
		return []string{
			"-parse-as-library", "-module-name", "MyGoHost",
			"-target", "arm64-apple-ios17.0",
			"-import-objc-header", filepath.Join(d, "MyGo.h"),
			"-wmo", "-c", "-o", filepath.Join(d, "host.o"),
			"-O", filepath.Join(d, "App.swift"),
		}
	}
	keyA, outA, okA := swiftcCacheKey(prefix, mkArgs(dirA), cfg)
	keyB, outB, okB := swiftcCacheKey(prefix, mkArgs(dirB), cfg)
	if !okA || !okB {
		t.Fatal("expected swiftc compile call to be cacheable")
	}
	if keyA != keyB {
		t.Fatalf("keys differ for identical content across temp paths: %s vs %s", keyA, keyB)
	}
	if outA != filepath.Join(dirA, "host.o") || outB != filepath.Join(dirB, "host.o") {
		t.Fatalf("unexpected outputs: %s, %s", outA, outB)
	}

	if err := os.WriteFile(filepath.Join(dirB, "Inner.h"), []byte("#define MYGO_ABI 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	keyB2, _, okB2 := swiftcCacheKey(prefix, mkArgs(dirB), cfg)
	if !okB2 || keyA == keyB2 {
		t.Fatal("expected key change when indirect local header changes")
	}

	simKey, _, _ := swiftcCacheKey([]string{"--sdk", "iphonesimulator", "swiftc"}, mkArgs(dirA), cfg)
	if keyA == simKey {
		t.Fatal("expected key change when xcrun sdk prefix changes")
	}

	linkArgs := []string{"-target", "arm64-apple-ios17.0", filepath.Join(dirA, "host.o"), filepath.Join(dirA, "libapp.a"), "-o", filepath.Join(dirA, "app")}
	if _, _, ok := swiftcCacheKey(prefix, linkArgs, cfg); ok {
		t.Fatal("expected swiftc link call not to be cached")
	}
}

func TestActoolCacheRejectsCorruptAndExtraFiles(t *testing.T) {
	tmp := t.TempDir()
	assetsA := filepath.Join(tmp, "run1", "Assets.xcassets")
	assetsB := filepath.Join(tmp, "run2", "Assets.xcassets")
	for _, a := range []string{assetsA, assetsB} {
		if err := os.MkdirAll(filepath.Join(a, "AppIcon.appiconset"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(a, "AppIcon.appiconset", "icon.png"), []byte("PNGDATA"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := cacheConfig{dir: filepath.Join(tmp, "cache"), xcodeVer: "Xcode-26.6"}
	prefix := []string{"actool-mode"}
	mkArgs := func(outDir, plist, assets string) []string {
		return []string{
			"--compile", outDir,
			"--platform", "iphoneos",
			"--minimum-deployment-target", "17.0",
			"--target-device", "iphone",
			"--output-partial-info-plist", plist,
			"--output-format", "human-readable-text",
			"--app-icon", "AppIcon",
			assets,
		}
	}
	planA, okA := parseActoolPlan(prefix, mkArgs(filepath.Join(tmp, "app1"), filepath.Join(tmp, "p1.plist"), assetsA), cfg)
	planB, okB := parseActoolPlan(prefix, mkArgs(filepath.Join(tmp, "app2"), filepath.Join(tmp, "p2.plist"), assetsB), cfg)
	if !okA || !okB || planA.key != planB.key {
		t.Fatalf("expected matching actool keys: ok=(%v,%v) key=(%s,%s)", okA, okB, planA.key, planB.key)
	}

	fakeTool := buildFakeTool(t, tmp)
	app1 := filepath.Join(tmp, "app1")
	if err := os.MkdirAll(app1, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app1, "existing-binary"), []byte("KEEP"), 0o644); err != nil {
		t.Fatal(err)
	}
	res1 := tryActoolCache(fakeTool, prefix, mkArgs(app1, filepath.Join(tmp, "p1.plist"), assetsA), cfg)
	if !res1.handled || res1.cached || res1.exitCode != 0 {
		t.Fatalf("miss run unexpected result: %+v", res1)
	}

	app2 := filepath.Join(tmp, "app2")
	if err := os.MkdirAll(app2, 0o755); err != nil {
		t.Fatal(err)
	}
	res2 := tryActoolCache(filepath.Join(tmp, "nonexistent-tool"), prefix, mkArgs(app2, filepath.Join(tmp, "p2.plist"), assetsB), cfg)
	if !res2.handled || !res2.cached || res2.exitCode != 0 {
		t.Fatalf("hit run unexpected result: %+v", res2)
	}
	if _, err := os.Stat(filepath.Join(app2, "existing-binary")); err == nil {
		t.Fatal("actool cache leaked unrelated files from app1")
	}

	if err := os.WriteFile(filepath.Join(cfg.dir, "actool", planA.key, "out", "Assets.car"), []byte("CORRUPT"), 0o644); err != nil {
		t.Fatal(err)
	}
	app3 := filepath.Join(tmp, "app3")
	if err := os.MkdirAll(app3, 0o755); err != nil {
		t.Fatal(err)
	}
	res3 := tryActoolCache(fakeTool, prefix, mkArgs(app3, filepath.Join(tmp, "p3.plist"), assetsA), cfg)
	if !res3.handled || res3.cached || res3.exitCode != 0 {
		t.Fatalf("expected corrupted actool cache to rebuild, got %+v", res3)
	}

	if err := os.WriteFile(filepath.Join(cfg.dir, "actool", planA.key, "out", "rogue.txt"), []byte("ROGUE"), 0o644); err != nil {
		t.Fatal(err)
	}
	app4 := filepath.Join(tmp, "app4")
	if err := os.MkdirAll(app4, 0o755); err != nil {
		t.Fatal(err)
	}
	res4 := tryActoolCache(fakeTool, prefix, mkArgs(app4, filepath.Join(tmp, "p4.plist"), assetsA), cfg)
	if !res4.handled || res4.cached || res4.exitCode != 0 {
		t.Fatalf("expected extra untracked file in cache to force rebuild, got %+v", res4)
	}
	if _, err := os.Stat(filepath.Join(app4, "rogue.txt")); err == nil {
		t.Fatal("rogue file leaked into app4")
	}
}

func TestQueryCacheVerifiesDigest(t *testing.T) {
	tmp := t.TempDir()
	cfg := cacheConfig{dir: filepath.Join(tmp, "cache"), xcodeVer: "Xcode-26.6"}
	fakeTool := buildFakeTool(t, tmp)
	args := []string{"query-mode", "--show-sdk-version"}

	res1 := tryQueryCache(fakeTool, "xcrun", args, false, cfg)
	if !res1.handled || res1.cached || res1.exitCode != 0 {
		t.Fatalf("query miss unexpected: %+v", res1)
	}
	res2 := tryQueryCache(filepath.Join(tmp, "nonexistent"), "xcrun", args, false, cfg)
	if !res2.handled || !res2.cached || res2.exitCode != 0 {
		t.Fatalf("query hit unexpected: %+v", res2)
	}

	entries, err := os.ReadDir(filepath.Join(cfg.dir, "query"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 query cache entry, got %d (%v)", len(entries), err)
	}
	p := filepath.Join(cfg.dir, "query", entries[0].Name())
	if err := os.WriteFile(p, []byte(`{"value":"tampered","sha256":"bad"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	res3 := tryQueryCache(fakeTool, "xcrun", args, false, cfg)
	if !res3.handled || res3.cached || res3.exitCode != 0 {
		t.Fatalf("expected tampered query cache to rebuild, got %+v", res3)
	}
}

func TestXcodebuildCacheRoundTripAndIntegrity(t *testing.T) {
	tmp := t.TempDir()
	pkgDir := filepath.Join(tmp, "swiftpkg")
	if err := os.MkdirAll(filepath.Join(pkgDir, "Sources"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "Package.swift"), []byte("let package = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "Sources", "Mod.swift"), []byte("public func hi() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := cacheConfig{dir: filepath.Join(tmp, "cache"), xcodeVer: "Xcode-26.6", depsHash: "abc123"}
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(pkgDir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	mkArgs := func(dd string) []string {
		return []string{"xcodebuild-mode", "-scheme", "Iosnative", "-derivedDataPath", dd, "-configuration", "Release", "build"}
	}

	fakeTool := buildFakeTool(t, tmp)
	res1 := tryXcodebuildCache(fakeTool, mkArgs(filepath.Join(tmp, "dd1")), cfg)
	if !res1.handled || res1.cached || res1.exitCode != 0 {
		t.Fatalf("xcodebuild miss unexpected: %+v", res1)
	}

	dd2 := filepath.Join(tmp, "dd2")
	res2 := tryXcodebuildCache(filepath.Join(tmp, "nonexistent-tool"), mkArgs(dd2), cfg)
	if !res2.handled || !res2.cached || res2.exitCode != 0 {
		t.Fatalf("xcodebuild hit unexpected: %+v", res2)
	}
	fw, err := os.ReadFile(filepath.Join(dd2, "Build", "Products", "Release-iphoneos", "Iosnative.framework", "Iosnative"))
	if err != nil || string(fw) != "MACH-O" {
		t.Fatalf("restored framework binary = %q, err = %v", string(fw), err)
	}

	key, _, _, ok := xcodebuildCacheKey(mkArgs(dd2), pkgDir, cfg)
	if !ok {
		t.Fatal("expected cache key")
	}
	cachedBin := filepath.Join(cfg.dir, "xcodebuild", key, "Build", "Products", "Release-iphoneos", "Iosnative.framework", "Iosnative")
	if err := os.Remove(cachedBin); err != nil {
		t.Fatal(err)
	}
	res3 := tryXcodebuildCache(fakeTool, mkArgs(filepath.Join(tmp, "dd3")), cfg)
	if !res3.handled || res3.cached || res3.exitCode != 0 {
		t.Fatalf("expected missing framework binary in cache to rebuild, got %+v", res3)
	}
}

func TestHashDirWalksSymlinkedDirectory(t *testing.T) {
	tmp := t.TempDir()
	extDir := filepath.Join(tmp, "external")
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatal(err)
	}
	extFile := filepath.Join(extDir, "data.txt")
	if err := os.WriteFile(extFile, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(tmp, "root")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(extDir, filepath.Join(root, "linked")); err != nil {
		t.Skipf("symlink unsupported in test environment: %v", err)
	}

	hashOf := func() string {
		h := sha256.New()
		if err := hashDir(h, root); err != nil {
			t.Fatal(err)
		}
		return hex.EncodeToString(h.Sum(nil))
	}
	h1 := hashOf()
	if err := os.WriteFile(extFile, []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	h2 := hashOf()
	if h1 == h2 {
		t.Fatal("expected hashDir to change when file inside symlinked directory changes")
	}
}

func buildFakeTool(t *testing.T, tmp string) string {
	t.Helper()
	srcDir := filepath.Join(tmp, "faketool")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	code := `package main

import (
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		os.Exit(2)
	}
	switch args[0] {
	case "query-mode":
		fmt.Println("26.5")
	case "actool-mode":
		var outDir, plist string
		for i := 1; i < len(args); i++ {
			if args[i] == "--compile" && i+1 < len(args) {
				outDir = args[i+1]
				i++
			} else if args[i] == "--output-partial-info-plist" && i+1 < len(args) {
				plist = args[i+1]
				i++
			}
		}
		_ = os.MkdirAll(outDir, 0o755)
		_ = os.WriteFile(filepath.Join(outDir, "Assets.car"), []byte("CAR"), 0o644)
		_ = os.WriteFile(plist, []byte("PLIST"), 0o644)
	case "xcodebuild-mode":
		var dd string
		for i := 1; i < len(args); i++ {
			if args[i] == "-derivedDataPath" && i+1 < len(args) {
				dd = args[i+1]
				i++
			}
		}
		fwDir := filepath.Join(dd, "Build", "Products", "Release-iphoneos", "Iosnative.framework")
		_ = os.MkdirAll(fwDir, 0o755)
		_ = os.WriteFile(filepath.Join(fwDir, "Iosnative"), []byte("MACH-O"), 0o755)
	}
}
`
	if err := os.WriteFile(filepath.Join(srcDir, "main.go"), []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	outBin := filepath.Join(tmp, "faketool.exe")
	cmd := exec.Command("go", "build", "-o", outBin, filepath.Join(srcDir, "main.go"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build faketool failed: %v\n%s", err, string(out))
	}
	return outBin
}
