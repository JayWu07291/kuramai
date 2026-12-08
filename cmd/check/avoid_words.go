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
	current, err := checkutil.ScanFiles(avoidScannedFiles(allFiles), readRepoFile(root), func(file, source string) []avoidHit {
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
	return runRatchet(root, current, ratchetConfig[avoidHit]{
		baselinePath: avoidWordBaselinePath,
		update:       mode == "--update",
		fingerprint:  avoidFingerprint,
		formatItem: func(f string, h avoidHit) string {
			return fmt.Sprintf("%s:%d\t%s\t%s", f, h.Line, h.Word, h.Text)
		},
		unit:         "處",
		updateUnit:   "處",
		addedTitle:   fmt.Sprintf("這些地方用了 %s 的 _Avoid_ 詞，不在 %s 裡。改用 %s 的詞：", glossaryPath, avoidWordBaselinePath, glossaryPath),
		removedTitle: fmt.Sprintf("這些檔案的 _Avoid_ 詞變少了。執行 `go run ./cmd/check avoid-words --update`，從 %s 移除：", avoidWordBaselinePath),
		okLabel:      "_Avoid_ 詞",
	})
}
