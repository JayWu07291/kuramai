package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

var shimmedTools = []string{
	"xcrun",
	"swiftc",
	"actool",
	"xcodebuild",
}

type traceEntry struct {
	Tool    string `json:"tool"`
	Subtool string `json:"subtool,omitempty"`
	MS      int64  `json:"ms"`
	Exit    int    `json:"exit"`
	Cached  bool   `json:"cached,omitempty"`
}

func (e traceEntry) label() string {
	if e.Subtool != "" {
		return e.Tool + ":" + e.Subtool
	}
	return e.Tool
}

type toolStats struct {
	ms     int64
	calls  int
	cached int
}

func main() {
	base := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if base == "ioscache" {
		os.Exit(runCLI(os.Args[1:]))
	}
	os.Exit(runShim(base, os.Args[1:]))
}

func runCLI(args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: ioscache <install|report> <path>")
		return 2
	}
	switch args[0] {
	case "install":
		if err := installShims(args[1]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	case "report":
		if err := printReport(args[1], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand: %s\n", args[0])
		return 2
	}
}

func installShims(shimDir string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(shimDir, 0o755); err != nil {
		return err
	}
	for _, tool := range shimmedTools {
		dst := filepath.Join(shimDir, tool)
		_ = os.Remove(dst)
		if err := os.Symlink(exe, dst); err != nil {
			return err
		}
	}
	return nil
}

func normalizePath(p string) string {
	if p == "" {
		return ""
	}
	clean := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return resolved
	}
	return clean
}

func findRealTool(tool, pathEnv, shimDir string) (string, error) {
	cleanShim := normalizePath(shimDir)
	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" {
			continue
		}
		if cleanShim != "" && normalizePath(dir) == cleanShim {
			continue
		}
		candidate := filepath.Join(dir, tool)
		info, err := os.Stat(candidate)
		if err != nil || info.IsDir() {
			continue
		}
		if info.Mode()&0o111 != 0 || strings.HasSuffix(strings.ToLower(candidate), ".exe") {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("tool %q not found outside shim dir %q", tool, shimDir)
}

func runShim(tool string, args []string) int {
	shimDir := os.Getenv("IOSCACHE_SHIM_DIR")
	realBin, err := findRealTool(tool, os.Getenv("PATH"), shimDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 127
	}
	start := time.Now()
	active := os.Getenv("IOSCACHE_ACTIVE") == "1"
	var res cacheResult
	if active {
		res = tryCache(realBin, tool, args, loadCacheConfig())
	}
	exitCode := res.exitCode
	if !res.handled {
		exitCode = runExec(realBin, args, os.Stdout)
	}
	elapsed := time.Since(start).Milliseconds()

	if tracePath := os.Getenv("IOSCACHE_TRACE_FILE"); tracePath != "" && active {
		subtool := ""
		if tool == "xcrun" {
			subtool = parseXcrunInvocation(args).subtool
		}
		appendTrace(tracePath, traceEntry{
			Tool:    tool,
			Subtool: subtool,
			MS:      elapsed,
			Exit:    exitCode,
			Cached:  res.cached,
		})
	}
	return exitCode
}

func appendTrace(path string, entry traceEntry) {
	b, err := json.Marshal(entry)
	if err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	_, _ = f.Write(append(b, '\n'))
}

func printReport(path string, out *os.File) error {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			_, _ = fmt.Fprintln(out, "ioscache: no trace entries")
			return nil
		}
		return err
	}
	defer func() { _ = f.Close() }()

	stats := map[string]*toolStats{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var e traceEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			continue
		}
		label := e.label()
		st, ok := stats[label]
		if !ok {
			st = &toolStats{}
			stats[label] = st
		}
		st.ms += e.MS
		st.calls++
		if e.Cached {
			st.cached++
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}

	keys := make([]string, 0, len(stats))
	for k := range stats {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return stats[keys[i]].ms > stats[keys[j]].ms })

	_, _ = fmt.Fprintln(out, "=== ioscache summary ===")
	for _, k := range keys {
		st := stats[k]
		_, _ = fmt.Fprintf(out, "  %-22s %6d ms (%d calls, %d cached)\n", k, st.ms, st.calls, st.cached)
	}
	return nil
}
