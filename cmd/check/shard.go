package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
)

func testTempDirEnv() []string {
	if runtime.GOOS != "linux" || os.Getenv("TMPDIR") != "" {
		return nil
	}
	info, err := os.Stat("/dev/shm")
	if err != nil || !info.IsDir() {
		return nil
	}
	dir := filepath.Join("/dev/shm", "kuramai-test-tmp")
	if !isDirWritable(dir) {
		return nil
	}
	env := []string{"TMPDIR=" + dir}
	if os.Getenv("GOTMPDIR") == "" {
		env = append(env, "GOTMPDIR="+os.TempDir())
	}
	return env
}

func shardWorkerEnv(environ, tempDirEnv []string) []string {
	if len(tempDirEnv) == 0 {
		return environ
	}
	return slices.DeleteFunc(slices.Concat(environ, tempDirEnv), func(kv string) bool {
		return strings.HasPrefix(kv, "GOTMPDIR=")
	})
}

func parseShardSpec(spec string) (int, int, error) {
	if spec == "" {
		return 1, 1, nil
	}
	parts := strings.Split(spec, "/")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("shard 格式必須是 i/n，收到 %q", spec)
	}
	idx, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil {
		return 0, 0, fmt.Errorf("shard 編號無效 %q：%w", spec, err)
	}
	total, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil {
		return 0, 0, fmt.Errorf("shard 總數無效 %q：%w", spec, err)
	}
	if total < 1 || idx < 1 || idx > total {
		return 0, 0, fmt.Errorf("shard 範圍必須滿足 1 <= i <= n，收到 %d/%d", idx, total)
	}
	return idx, total, nil
}

func selectShard(names []string, idx, total int) []string {
	sorted := append([]string(nil), names...)
	sort.Strings(sorted)
	if total <= 1 {
		return sorted
	}
	var out []string
	for i, name := range sorted {
		if i%total == idx-1 {
			out = append(out, name)
		}
	}
	return out
}

func partitionWork(names []string, workers int) [][]string {
	if len(names) == 0 {
		return nil
	}
	if workers < 1 {
		workers = 1
	}
	if workers > len(names) {
		workers = len(names)
	}
	buckets := make([][]string, workers)
	for i, name := range names {
		buckets[i%workers] = append(buckets[i%workers], name)
	}
	return buckets
}

func defaultShardWorkers() int {
	n := runtime.NumCPU()
	if n < 1 {
		return 1
	}
	if n > 8 {
		return 8
	}
	return n
}

func runShardedTest(root string, args []string) error {
	out, err := runShardedTestBuffered(root, args)
	if out != "" {
		fmt.Print(out)
	}
	return err
}

func runShardedTestBuffered(root string, args []string) (string, error) {
	fs := flag.NewFlagSet("test-shard", flag.ContinueOnError)
	var flagBuf bytes.Buffer
	fs.SetOutput(&flagBuf)
	race := fs.Bool("race", false, "")
	shardSpec := fs.String("shard", "1/1", "")
	workers := fs.Int("workers", 0, "")
	if err := fs.Parse(args); err != nil {
		return flagBuf.String(), err
	}
	if fs.NArg() != 1 {
		return "", fmt.Errorf("test-shard 需要 1 個套件路徑，例如 ./app/ios")
	}
	pkg := fs.Arg(0)
	shardIdx, shardTotal, err := parseShardSpec(*shardSpec)
	if err != nil {
		return "", err
	}
	workerCount := *workers
	if workerCount <= 0 {
		workerCount = defaultShardWorkers()
	}

	dirCmd := exec.Command("go", "list", "-f", "{{.Dir}}", pkg)
	dirCmd.Dir = root
	var dirErr bytes.Buffer
	dirCmd.Stderr = &dirErr
	dirOut, err := dirCmd.Output()
	if err != nil {
		return dirErr.String() + string(dirOut), fmt.Errorf("go list %s 失敗：%w", pkg, err)
	}
	pkgDir := strings.TrimSpace(string(dirOut))
	if pkgDir == "" {
		return "", fmt.Errorf("找不到套件目錄：%s", pkg)
	}

	tmpDir, err := os.MkdirTemp(os.Getenv("GOTMPDIR"), "kuramai-shard-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	binName := "pkg.test"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(tmpDir, binName)
	buildArgs := []string{"test", "-c", "-o", binPath}
	if *race {
		buildArgs = append(buildArgs, "-race")
	}
	buildArgs = append(buildArgs, pkg)
	buildCmd := exec.Command("go", buildArgs...)
	buildCmd.Dir = root
	if out, err := buildCmd.CombinedOutput(); err != nil {
		return string(out), fmt.Errorf("編譯測試執行檔 %s 失敗：%w", pkg, err)
	}

	listCmd := exec.Command(binPath, "-test.list", "^Test")
	listCmd.Dir = pkgDir
	listOut, err := listCmd.CombinedOutput()
	if err != nil {
		return string(listOut), fmt.Errorf("列出測試 %s 失敗：%w", pkg, err)
	}
	var allTests []string
	for line := range strings.Lines(string(listOut)) {
		name := strings.TrimSpace(line)
		if strings.HasPrefix(name, "Test") {
			allTests = append(allTests, name)
		}
	}
	selected := selectShard(allTests, shardIdx, shardTotal)
	buckets := partitionWork(selected, workerCount)
	if len(buckets) == 0 {
		return fmt.Sprintf("%s shard %d/%d：0 個測試\n", pkg, shardIdx, shardTotal), nil
	}

	workerEnv := shardWorkerEnv(os.Environ(), testTempDirEnv())

	type workerResult struct {
		out string
		err error
	}
	results := make([]workerResult, len(buckets))
	var wg sync.WaitGroup
	for i, bucket := range buckets {
		wg.Add(1)
		go func(slot int, tests []string) {
			defer wg.Done()
			pattern := "^(" + strings.Join(tests, "|") + ")$"
			c := exec.Command(binPath, "-test.run", pattern)
			c.Dir = pkgDir
			c.Env = workerEnv
			out, runErr := c.CombinedOutput()
			results[slot] = workerResult{out: string(out), err: runErr}
		}(i, bucket)
	}
	wg.Wait()

	var logBuf strings.Builder
	var firstErr error
	for i, res := range results {
		if res.err != nil {
			fmt.Fprintf(&logBuf, "worker %d 失敗：%v\n%s\n", i+1, res.err, res.out)
			if firstErr == nil {
				firstErr = fmt.Errorf("%s shard %d/%d worker %d 失敗：%w", pkg, shardIdx, shardTotal, i+1, res.err)
			}
		}
	}
	if firstErr != nil {
		return logBuf.String(), firstErr
	}
	fmt.Fprintf(&logBuf, "ok\t%s\t(%d tests, shard %d/%d, %d workers)\n", pkg, len(selected), shardIdx, shardTotal, len(buckets))
	return logBuf.String(), nil
}
