package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/JayWu07291/kuramai/internal/checkutil"
)

const commentBaselinePath = "cmd/check/comment-baseline.json"

type commentItem struct {
	Start   int
	End     int
	Line    int
	EndLine int
	Text    string
}

var commentDirectives = []*regexp.Regexp{
	regexp.MustCompile(`^//go:`),
	regexp.MustCompile(`^//nolint\b`),
	regexp.MustCompile(`^// Code generated .* DO NOT EDIT\.$`),
	regexp.MustCompile(`^#!`),
	regexp.MustCompile(`^# shellcheck `),
	regexp.MustCompile(`^# yaml-language-server:`),
}

func isCommentDirective(text string) bool {
	trimmed := strings.TrimSpace(text)
	for _, rx := range commentDirectives {
		if rx.MatchString(trimmed) {
			return true
		}
	}
	return false
}

type commentSyntax struct {
	lineMarker   string
	lineMarkerAt string
	blocks       [][2]string
	quotes       string
	rawQuotes    string
	escapes      bool
}

var (
	cBlock        = [2]string{"/*", "*/"}
	hashSyntax    = commentSyntax{lineMarker: "#", lineMarkerAt: "after-space", quotes: `"'`, escapes: true}
	cLikeSyntax   = commentSyntax{lineMarker: "//", blocks: [][2]string{cBlock}, quotes: `"`, escapes: true}
	goSyntax      = commentSyntax{lineMarker: "//", blocks: [][2]string{cBlock}, quotes: `"'`, rawQuotes: "`", escapes: true}
	sqlSyntax     = commentSyntax{lineMarker: "--", blocks: [][2]string{cBlock}, quotes: `"'`, escapes: false}
	lineStartHash = commentSyntax{lineMarker: "#", lineMarkerAt: "line-start", escapes: true}
)

var commentScanners = map[string]commentSyntax{
	"go":            goSyntax,
	"swift":         cLikeSyntax,
	"json":          cLikeSyntax,
	"strings":       cLikeSyntax,
	"sql":           sqlSyntax,
	"yml":           hashSyntax,
	"yaml":          hashSyntax,
	"sh":            hashSyntax,
	"gitignore":     lineStartHash,
	"gitattributes": lineStartHash,
}

func commentSyntaxFor(path string) (commentSyntax, bool) {
	if strings.HasSuffix(path, ".mygo.swift") {
		return commentSyntax{}, false
	}
	dot := strings.LastIndex(path, ".")
	if dot < 0 {
		return commentSyntax{}, false
	}
	syn, ok := commentScanners[path[dot+1:]]
	return syn, ok
}

func startsLineComment(source string, i int, syn commentSyntax) bool {
	if syn.lineMarker == "" || !strings.HasPrefix(source[i:], syn.lineMarker) {
		return false
	}
	switch syn.lineMarkerAt {
	case "line-start":
		ls := strings.LastIndex(source[:i], "\n") + 1
		return strings.TrimSpace(source[ls:i]) == ""
	case "after-space":
		if i == 0 {
			return true
		}
		prev := source[i-1]
		return prev == ' ' || prev == '\t' || prev == '\n' || prev == '\r'
	default:
		return true
	}
}

func lexCommentRanges(source string, syn commentSyntax) [][2]int {
	var ranges [][2]int
	i := 0
	for i < len(source) {
		if startsLineComment(source, i, syn) {
			end := strings.IndexByte(source[i:], '\n')
			stop := len(source)
			if end >= 0 {
				stop = i + end
			}
			ranges = append(ranges, [2]int{i, stop})
			i = stop
			continue
		}
		matchedBlock := false
		for _, b := range syn.blocks {
			if strings.HasPrefix(source[i:], b[0]) {
				end := strings.Index(source[i+len(b[0]):], b[1])
				stop := len(source)
				if end >= 0 {
					stop = i + len(b[0]) + end + len(b[1])
				}
				ranges = append(ranges, [2]int{i, stop})
				i = stop
				matchedBlock = true
				break
			}
		}
		if matchedBlock {
			continue
		}
		ch := source[i]
		isQuote := strings.IndexByte(syn.quotes, ch) >= 0
		isRaw := strings.IndexByte(syn.rawQuotes, ch) >= 0
		if isQuote || isRaw {
			quote := ch
			i++
			for i < len(source) && source[i] != quote && (isRaw || source[i] != '\n') {
				if !isRaw && syn.escapes && source[i] == '\\' {
					i++
				}
				i++
			}
			if i < len(source) {
				i++
			}
			continue
		}
		i++
	}
	return ranges
}

func lineStarts(source string) []int {
	starts := []int{0}
	for i := 0; i < len(source); i++ {
		if source[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func lineOfOffset(starts []int, offset int) int {
	lo, hi := 0, len(starts)-1
	for lo < hi {
		mid := (lo + hi + 1) >> 1
		if starts[mid] <= offset {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo + 1
}

func commentsIn(path, source string) []commentItem {
	syn, ok := commentSyntaxFor(path)
	if !ok {
		return nil
	}
	starts := lineStarts(source)
	var out []commentItem
	for _, r := range lexCommentRanges(source, syn) {
		text := source[r[0]:r[1]]
		if isCommentDirective(text) {
			continue
		}
		endIdx := r[1] - 1
		if endIdx < r[0] {
			endIdx = r[0]
		}
		out = append(out, commentItem{
			Start:   r[0],
			End:     r[1],
			Line:    lineOfOffset(starts, r[0]),
			EndLine: lineOfOffset(starts, endIdx),
			Text:    text,
		})
	}
	return out
}

func commentFingerprint(c commentItem) string {
	norm := strings.Join(strings.Fields(c.Text), " ")
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:])[:12]
}

func isWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '$'
}

func deleteComments(source string, comments []commentItem) string {
	cuts := make([][2]int, 0, len(comments))
	for _, c := range comments {
		cut := [2]int{c.Start, c.End}
		if !slices.Contains(cuts, cut) {
			cuts = append(cuts, cut)
		}
	}
	sort.Slice(cuts, func(i, j int) bool { return cuts[i][0] > cuts[j][0] })
	s := source
	for _, cut := range cuts {
		start, end := cut[0], cut[1]
		ls := strings.LastIndex(s[:start], "\n") + 1
		le := len(s)
		if idx := strings.IndexByte(s[end:], '\n'); idx >= 0 {
			le = end + idx
		}
		prefix := s[ls:start]
		suffix := s[end:le]
		switch {
		case strings.TrimSpace(prefix) == "" && strings.TrimSpace(suffix) == "":
			after := le
			if after < len(s) {
				after++
			}
			s = s[:ls] + s[after:]
			nextEnd := -1
			if idx := strings.IndexByte(s[ls:], '\n'); idx >= 0 {
				nextEnd = ls + idx
			}
			nextLine := s[ls:]
			if nextEnd >= 0 {
				nextLine = s[ls:nextEnd]
			}
			prevLine := ""
			if ls >= 2 {
				prevStart := strings.LastIndex(s[:ls-1], "\n") + 1
				prevLine = s[prevStart : ls-1]
			}
			if nextEnd >= 0 && strings.TrimSpace(nextLine) == "" && (ls == 0 || strings.TrimSpace(prevLine) == "") {
				s = s[:ls] + s[nextEnd+1:]
			}
		case strings.TrimSpace(suffix) == "":
			trimmed := strings.TrimRight(prefix, " \t\r")
			s = s[:ls+len(trimmed)] + s[le:]
		default:
			rest := strings.TrimLeft(suffix, " \t")
			gap := ""
			if len(prefix) > 0 && len(rest) > 0 && isWordByte(prefix[len(prefix)-1]) && isWordByte(rest[0]) {
				gap = " "
			}
			s = s[:start] + gap + s[end+(len(suffix)-len(rest)):]
		}
	}
	return s
}

func commentLintedFiles(allFiles, prefixes []string) []string {
	var out []string
	for _, f := range allFiles {
		if strings.HasPrefix(f, ".claude/worktrees/") {
			continue
		}
		if _, ok := commentSyntaxFor(f); !ok {
			continue
		}
		if len(prefixes) > 0 {
			matched := false
			for _, p := range prefixes {
				clean := strings.TrimSuffix(filepath.ToSlash(p), "/")
				if f == clean || strings.HasPrefix(f, clean+"/") {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		out = append(out, f)
	}
	return out
}

func runComments(root string, args []string) error {
	allFiles, err := checkutil.RepoFiles(root)
	if err != nil {
		return err
	}
	read := func(rel string) (string, error) {
		b, err := os.ReadFile(filepath.Join(root, rel))
		return string(b), err
	}
	mode := ""
	var paths []string
	if len(args) > 0 {
		mode = args[0]
		paths = args[1:]
	}
	if mode == "--list" {
		found, err := checkutil.ScanFiles(commentLintedFiles(allFiles, paths), read, commentsIn)
		if err != nil {
			return err
		}
		for _, f := range sortedKeys(found) {
			for _, c := range found[f] {
				text := strings.ReplaceAll(strings.ReplaceAll(c.Text, "\r\n", "\n"), "\n", " ⏎ ")
				fmt.Printf("%s:%d\t%s\n", f, c.Line, text)
			}
		}
		return nil
	}
	if mode == "--delete" {
		if len(paths) == 0 {
			return fmt.Errorf("--delete 要指定路徑")
		}
		found, err := checkutil.ScanFiles(commentLintedFiles(allFiles, paths), read, commentsIn)
		if err != nil {
			return err
		}
		for _, f := range sortedKeys(found) {
			src, err := read(f)
			if err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(root, f), []byte(deleteComments(src, found[f])), 0o644); err != nil {
				return err
			}
		}
		return nil
	}
	current, err := checkutil.ScanFiles(commentLintedFiles(allFiles, nil), read, commentsIn)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(filepath.Join(root, commentBaselinePath))
	if err != nil {
		return err
	}
	var base checkutil.Baseline
	if err := json.Unmarshal(raw, &base); err != nil {
		return err
	}
	if mode == "--update" {
		next := checkutil.Lowered(base, current, commentFingerprint)
		fmt.Printf("baseline：%d → %d 則註解\n", checkutil.Total(base), checkutil.Total(next))
		return os.WriteFile(filepath.Join(root, commentBaselinePath), []byte(checkutil.FormatBaseline(next)), 0o644)
	}
	added, removed := checkutil.Compare(base, current, commentFingerprint)
	if len(added) > 0 {
		var lines []string
		for _, f := range sortedKeys(added) {
			for _, c := range added[f] {
				firstLine, _, _ := strings.Cut(c.Text, "\n")
				lines = append(lines, fmt.Sprintf("%s:%d\t%s", f, c.Line, firstLine))
			}
		}
		return fmt.Errorf("這些註解不在 %s 裡。程式碼不寫註解：改用清楚的識別字、型別或測試名稱表達意圖。\n%s", commentBaselinePath, strings.Join(lines, "\n"))
	}
	if len(removed) > 0 {
		var lines []string
		for _, f := range sortedKeys(removed) {
			lines = append(lines, fmt.Sprintf("%s：少了 %d 則", f, removed[f]))
		}
		return fmt.Errorf("這些檔案的註解變少了。執行 `go run ./cmd/check comments --update`，從 %s 移除：\n%s", commentBaselinePath, strings.Join(lines, "\n"))
	}
	fmt.Printf("註解 %d 則，都在 baseline 裡。\n", checkutil.Total(base))
	return nil
}
