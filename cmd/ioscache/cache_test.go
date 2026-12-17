package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestIsCacheableXcrunQuery(t *testing.T) {
	yes := [][]string{
		{"--sdk", "iphoneos", "--show-sdk-path"},
		{"--sdk", "iphoneos", "--show-sdk-version"},
		{"--sdk", "iphoneos", "--show-sdk-build-version"},
		{"--sdk", "iphoneos", "--find", "clang"},
	}
	for _, args := range yes {
		if !isCacheableXcrunQuery(args) {
			t.Errorf("expected cacheable query for %v", args)
		}
	}
	no := [][]string{
		{"--sdk", "iphoneos", "swiftc", "-O", "a.swift"},
		{"actool", "--compile", "/tmp/a"},
		{"nm", "-u", "/tmp/bin"},
		{"--sdk", "iphoneos"},
	}
	for _, args := range no {
		if isCacheableXcrunQuery(args) {
			t.Errorf("expected non-cacheable query for %v", args)
		}
	}
}

func TestSwiftcCacheKeyIgnoresTempPathsAndDetectsChanges(t *testing.T) {
	tmp := t.TempDir()
	dirA := filepath.Join(tmp, "run-1")
	dirB := filepath.Join(tmp, "run-2")
	for _, d := range []string{dirA, dirB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "MyGo.h"), []byte("void mygo_start(void);\n"), 0o644); err != nil {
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

	simKey, _, _ := swiftcCacheKey([]string{"--sdk", "iphonesimulator", "swiftc"}, mkArgs(dirA), cfg)
	if keyA == simKey {
		t.Fatal("expected key change when xcrun sdk prefix changes")
	}

	cfg2 := cacheConfig{dir: cfg.dir, xcodeVer: cfg.xcodeVer, depsHash: "dep2"}
	depKey, _, _ := swiftcCacheKey(prefix, mkArgs(dirA), cfg2)
	if keyA == depKey {
		t.Fatal("expected key change when depsHash changes")
	}

	if err := os.WriteFile(filepath.Join(dirB, "App.swift"), []byte("struct App { let x = 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	keyB2, _, _ := swiftcCacheKey(prefix, mkArgs(dirB), cfg)
	if keyA == keyB2 {
		t.Fatal("expected key change when swift source changes")
	}

	linkArgs := []string{"-target", "arm64-apple-ios17.0", filepath.Join(dirA, "host.o"), filepath.Join(dirA, "libapp.a"), "-o", filepath.Join(dirA, "app")}
	if _, _, ok := swiftcCacheKey(prefix, linkArgs, cfg); ok {
		t.Fatal("expected swiftc link call not to be cached")
	}
}

func TestActoolCacheKeyAndRoundTrip(t *testing.T) {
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
	planDiffPrefix, okDiff := parseActoolPlan([]string{"--sdk", "iphonesimulator", "actool"}, mkArgs(filepath.Join(tmp, "app1"), filepath.Join(tmp, "p1.plist"), assetsA), cfg)
	if !okDiff || planDiffPrefix.key == planA.key {
		t.Fatal("expected actool key change when xcrun prefix changes")
	}

	fakeTool := buildFakeTool(t, tmp)
	app1 := filepath.Join(tmp, "app1")
	if err := os.MkdirAll(app1, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app1, "existing-binary"), []byte("KEEP"), 0o644); err != nil {
		t.Fatal(err)
	}
	plist1 := filepath.Join(tmp, "p1.plist")
	res1 := tryActoolCache(fakeTool, prefix, mkArgs(app1, plist1, assetsA), cfg)
	if !res1.handled || res1.cached || res1.exitCode != 0 {
		t.Fatalf("miss run unexpected result: %+v", res1)
	}

	app2 := filepath.Join(tmp, "app2")
	if err := os.MkdirAll(app2, 0o755); err != nil {
		t.Fatal(err)
	}
	plist2 := filepath.Join(tmp, "p2.plist")
	res2 := tryActoolCache(filepath.Join(tmp, "nonexistent-tool"), prefix, mkArgs(app2, plist2, assetsB), cfg)
	if !res2.handled || !res2.cached || res2.exitCode != 0 {
		t.Fatalf("hit run unexpected result: %+v", res2)
	}
	if _, err := os.Stat(filepath.Join(app2, "existing-binary")); err == nil {
		t.Fatal("actool cache leaked unrelated files from app1")
	}
	car, err := os.ReadFile(filepath.Join(app2, "Assets.car"))
	if err != nil || string(car) != "CAR" {
		t.Fatalf("restored Assets.car = %q, err = %v", string(car), err)
	}
	pl, err := os.ReadFile(plist2)
	if err != nil || string(pl) != "PLIST" {
		t.Fatalf("restored plist = %q, err = %v", string(pl), err)
	}
}

func TestXcodebuildCacheRoundTripAndRejectsEmptyCache(t *testing.T) {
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

	fakeTool := buildFakeTool(t, tmp)
	dd1 := filepath.Join(tmp, "dd1")
	args1 := []string{"xcodebuild-mode", "-scheme", "Iosnative", "-derivedDataPath", dd1, "-configuration", "Release", "build"}
	res1 := tryXcodebuildCache(fakeTool, args1, cfg)
	if !res1.handled || res1.cached || res1.exitCode != 0 {
		t.Fatalf("xcodebuild miss unexpected: %+v", res1)
	}

	dd2 := filepath.Join(tmp, "dd2")
	args2 := []string{"xcodebuild-mode", "-scheme", "Iosnative", "-derivedDataPath", dd2, "-configuration", "Release", "build"}
	res2 := tryXcodebuildCache(filepath.Join(tmp, "nonexistent-tool"), args2, cfg)
	if !res2.handled || !res2.cached || res2.exitCode != 0 {
		t.Fatalf("xcodebuild hit unexpected: %+v", res2)
	}
	fw, err := os.ReadFile(filepath.Join(dd2, "Build", "Products", "Release-iphoneos", "Iosnative.framework", "Iosnative"))
	if err != nil || string(fw) != "MACH-O" {
		t.Fatalf("restored framework binary = %q, err = %v", string(fw), err)
	}

	key, _, ok := xcodebuildCacheKey(args2, pkgDir, cfg)
	if !ok {
		t.Fatal("expected cache key")
	}
	productsDir := filepath.Join(cfg.dir, "xcodebuild", key, "Build", "Products")
	if err := os.RemoveAll(productsDir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(productsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dd3 := filepath.Join(tmp, "dd3")
	args3 := []string{"xcodebuild-mode", "-scheme", "Iosnative", "-derivedDataPath", dd3, "-configuration", "Release", "build"}
	res3 := tryXcodebuildCache(fakeTool, args3, cfg)
	if !res3.handled || res3.cached || res3.exitCode != 0 {
		t.Fatalf("expected empty cache to rebuild, got %+v", res3)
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
	"os"
	"path/filepath"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		os.Exit(2)
	}
	switch args[0] {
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
