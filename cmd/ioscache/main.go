package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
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
	"codesign",
	"swift",
	"go",
}

type traceEntry struct {
	Tool    string   `json:"tool"`
	Subtool string   `json:"subtool,omitempty"`
	MS      int64    `json:"ms"`
	Exit    int      `json:"exit"`
	Cached  bool     `json:"cached,omitempty"`
	Args    []string `json:"args,omitempty"`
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

func findRealTool(tool, pathEnv, shimDir string) (string, error) {
	cleanShim := ""
	if shimDir != "" {
		cleanShim = filepath.Clean(shimDir)
		if resolved, err := filepath.EvalSymlinks(cleanShim); err == nil {
			cleanShim = resolved
		}
	}
	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" {
			continue
		}
		cleanDir := filepath.Clean(dir)
		if resolved, err := filepath.EvalSymlinks(cleanDir); err == nil {
			cleanDir = resolved
		}
		if cleanShim != "" && cleanDir == cleanShim {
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

func xcrunSubtool(args []string) string {
	skipNext := false
	for _, a := range args {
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
		return filepath.Base(a)
	}
	return ""
}

func compactArgs(args []string) []string {
	limit := 30
	if len(args) <= limit {
		return append([]string(nil), args...)
	}
	out := make([]string, 0, limit+1)
	out = append(out, args[:limit]...)
	out = append(out, fmt.Sprintf("...(+%d)", len(args)-limit))
	return out
}

func runShim(tool string, args []string) int {
	shimDir := os.Getenv("IOSCACHE_SHIM_DIR")
	realBin, err := findRealTool(tool, os.Getenv("PATH"), shimDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 127
	}
	start := time.Now()
	cached := false
	exitCode := 0

	if os.Getenv("IOSCACHE_ACTIVE") == "1" {
		res := tryCache(realBin, tool, args, loadCacheConfig())
		if res.handled {
			cached = res.cached
			exitCode = res.exitCode
		} else {
			cmd := exec.Command(realBin, args...)
			cmd.Stdin = os.Stdin
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			exitCode = runCommandExitCode(cmd)
		}
	} else {
		cmd := exec.Command(realBin, args...)
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		exitCode = runCommandExitCode(cmd)
	}
	elapsed := time.Since(start).Milliseconds()

	if tracePath := os.Getenv("IOSCACHE_TRACE_FILE"); tracePath != "" && os.Getenv("IOSCACHE_ACTIVE") == "1" {
		subtool := ""
		if tool == "xcrun" {
			subtool = xcrunSubtool(args)
		}
		appendTrace(tracePath, traceEntry{
			Tool:    tool,
			Subtool: subtool,
			MS:      elapsed,
			Exit:    exitCode,
			Cached:  cached,
			Args:    compactArgs(args),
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

	var entries []traceEntry
	totals := map[string]int64{}
	counts := map[string]int{}
	cachedCounts := map[string]int{}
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
		entries = append(entries, e)
		label := e.Tool
		if e.Subtool != "" {
			label = e.Tool + ":" + e.Subtool
		}
		totals[label] += e.MS
		counts[label]++
		if e.Cached {
			cachedCounts[label]++
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}

	keys := make([]string, 0, len(totals))
	for k := range totals {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return totals[keys[i]] > totals[keys[j]] })

	_, _ = fmt.Fprintln(out, "=== ioscache summary ===")
	for _, k := range keys {
		_, _ = fmt.Fprintf(out, "  %-22s %6d ms (%d calls, %d cached)\n", k, totals[k], counts[k], cachedCounts[k])
	}
	_, _ = fmt.Fprintln(out, "=== ioscache calls (>=100ms or cached) ===")
	for _, e := range entries {
		if e.MS < 100 && !e.Cached {
			continue
		}
		label := e.Tool
		if e.Subtool != "" {
			label = e.Tool + ":" + e.Subtool
		}
		tag := ""
		if e.Cached {
			tag = " [CACHED]"
		}
		_, _ = fmt.Fprintf(out, "  %6d ms  %-18s%s  %s\n", e.MS, label, tag, strings.Join(e.Args, " "))
	}
	return nil
}
