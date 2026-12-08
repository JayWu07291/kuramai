package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/JayWu07291/kuramai/internal/checkutil"
)

const (
	glossaryPath          = "GLOSSARY.md"
	avoidWordsListPath    = "cmd/check/avoid-words-list.json"
	avoidWordBaselinePath = "cmd/check/avoid-word-baseline.json"
)

var (
	avoidWordExamples = map[string]bool{
		glossaryPath:                    true,
		"cmd/check/avoid_words_test.go": true,
	}
	reParenNote = regexp.MustCompile(`（[^）]*）`)
)

type avoidHit struct {
	Word string
	Line int
	Text string
}

func extractAvoidWords(glossary string) []string {
	lines := strings.Split(strings.ReplaceAll(glossary, "\r\n", "\n"), "\n")
	var other []string
	var avoidLines []string
	for _, line := range lines {
		if strings.HasPrefix(line, "_Avoid_:") {
			avoidLines = append(avoidLines, line)
		} else {
			other = append(other, line)
		}
	}
	usedElsewhere := strings.Join(other, "\n")
	seen := map[string]bool{}
	var words []string
	for _, line := range avoidLines {
		body := strings.TrimPrefix(line, "_Avoid_:")
		body = reParenNote.ReplaceAllString(body, "")
		for part := range strings.SplitSeq(body, "、") {
			w := strings.TrimSpace(part)
			if w == "" || strings.Contains(w, "「") || strings.Contains(usedElsewhere, w) || seen[w] {
				continue
			}
			seen[w] = true
			words = append(words, w)
		}
	}
	return words
}

type textPiece struct {
	start int
	text  string
}

func goStringPieces(source string) []textPiece {
	fset := token.NewFileSet()
	file := fset.AddFile("", fset.Base(), len(source))
	var s scanner.Scanner
	s.Init(file, []byte(source), nil, 0)
	var pieces []textPiece
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok == token.STRING || tok == token.CHAR {
			offset := file.Offset(pos)
			pieces = append(pieces, textPiece{start: offset, text: lit})
		}
	}
	return pieces
}

func isLatinWord(word string) bool {
	for i := 0; i < len(word); i++ {
		if word[i] < 0x20 || word[i] > 0x7e {
			return false
		}
	}
	return true
}

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func isLatinIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '-'
}

func findWordIndices(haystack, word string, latin bool) []int {
	var indices []int
	start := 0
	for start <= len(haystack)-len(word) {
		idx := strings.Index(haystack[start:], word)
		if idx < 0 {
			break
		}
		at := start + idx
		end := at + len(word)
		ok := true
		if latin {
			if at > 0 && isLatinIdentChar(haystack[at-1]) {
				ok = false
			}
			if end < len(haystack) && isLatinIdentChar(haystack[end]) {
				ok = false
			}
		}
		if ok {
			indices = append(indices, at)
		}
		start = at + len(word)
	}
	return indices
}

func avoidWordPieces(path, source string) []textPiece {
	if avoidWordExamples[path] {
		return nil
	}
	switch filepath.Ext(path) {
	case ".go":
		return goStringPieces(source)
	case ".md":
		return []textPiece{{start: 0, text: source}}
	default:
		return nil
	}
}

func avoidHitsIn(path, source string, words []string) []avoidHit {
	pieces := avoidWordPieces(path, source)
	if len(pieces) == 0 {
		return nil
	}
	lines := strings.Split(source, "\n")
	starts := lineStarts(source)
	var hits []avoidHit
	for _, piece := range pieces {
		for _, word := range words {
			latin := isLatinWord(word)
			for _, idx := range findWordIndices(piece.text, word, latin) {
				line := lineOfOffset(starts, piece.start+idx)
				text := strings.TrimSpace(lines[line-1])
				if latin && !hasHan(text) {
					continue
				}
				hits = append(hits, avoidHit{Word: word, Line: line, Text: text})
			}
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Line != hits[j].Line {
			return hits[i].Line < hits[j].Line
		}
		return hits[i].Word < hits[j].Word
	})
	return hits
}

func avoidFingerprint(h avoidHit) string {
	norm := strings.Join(strings.Fields(h.Text), " ")
	sum := sha256.Sum256([]byte(h.Word + "\n" + norm))
	return hex.EncodeToString(sum[:])[:12]
}

func loadAvoidWords(root string) ([]string, error) {
	if raw, err := os.ReadFile(filepath.Join(root, glossaryPath)); err == nil {
		return extractAvoidWords(string(raw)), nil
	}
	raw, err := os.ReadFile(filepath.Join(root, avoidWordsListPath))
	if err != nil {
		return nil, err
	}
	var words []string
	if err := json.Unmarshal(raw, &words); err != nil {
		return nil, err
	}
	return words, nil
}

func avoidScannedFiles(allFiles []string) []string {
	var out []string
	for _, f := range allFiles {
		if strings.HasPrefix(f, ".claude/worktrees/") || avoidWordExamples[f] {
			continue
		}
		ext := filepath.Ext(f)
		if ext == ".go" || ext == ".md" {
			out = append(out, f)
		}
	}
	return out
}

func runAvoidWords(root string, args []string) error {
	allFiles, err := checkutil.RepoFiles(root)
	if err != nil {
		return err
	}
	words, err := loadAvoidWords(root)
	if err != nil {
		return err
	}
	read := func(rel string) (string, error) {
		b, err := os.ReadFile(filepath.Join(root, rel))
		return string(b), err
	}
	current, err := checkutil.ScanFiles(avoidScannedFiles(allFiles), read, func(file, source string) []avoidHit {
		return avoidHitsIn(file, source, words)
	})
	if err != nil {
		return err
	}
	mode := ""
	if len(args) > 0 {
		mode = args[0]
	}
	if mode == "--list" {
		for _, f := range sortedKeys(current) {
			for _, h := range current[f] {
				fmt.Printf("%s:%d\t%s\t%s\n", f, h.Line, h.Word, h.Text)
			}
		}
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(root, avoidWordBaselinePath))
	if err != nil {
		return err
	}
	var base checkutil.Baseline
	if err := json.Unmarshal(raw, &base); err != nil {
		return err
	}
	if mode == "--update" {
		next := checkutil.Lowered(base, current, avoidFingerprint)
		fmt.Printf("baseline：%d → %d 處\n", checkutil.Total(base), checkutil.Total(next))
		return os.WriteFile(filepath.Join(root, avoidWordBaselinePath), []byte(checkutil.FormatBaseline(next)), 0o644)
	}
	added, removed := checkutil.Compare(base, current, avoidFingerprint)
	if len(added) > 0 {
		var lines []string
		for _, f := range sortedKeys(added) {
			for _, h := range added[f] {
				lines = append(lines, fmt.Sprintf("%s:%d\t%s\t%s", f, h.Line, h.Word, h.Text))
			}
		}
		return fmt.Errorf("這些地方用了 %s 的 _Avoid_ 詞，不在 %s 裡。改用 %s 的詞：\n%s", glossaryPath, avoidWordBaselinePath, glossaryPath, strings.Join(lines, "\n"))
	}
	if len(removed) > 0 {
		var lines []string
		for _, f := range sortedKeys(removed) {
			lines = append(lines, fmt.Sprintf("%s：少了 %d 處", f, removed[f]))
		}
		return fmt.Errorf("這些檔案的 _Avoid_ 詞變少了。執行 `go run ./cmd/check avoid-words --update`，從 %s 移除：\n%s", avoidWordBaselinePath, strings.Join(lines, "\n"))
	}
	fmt.Printf("_Avoid_ 詞 %d 處，都在 baseline 裡。\n", checkutil.Total(base))
	return nil
}
