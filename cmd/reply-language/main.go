package main

import (
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	minLength     = 80
	lettersPerHan = 3
	blockReason   = "上一則回覆主要是英文。請用繁體中文重寫上一則回覆，程式碼、指令和技術名詞保留英文。"
)

var (
	reURL = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://\S+`)
)

func stripFencedCode(s string) string {
	lines := strings.Split(s, "\n")
	var kept []string
	var fenceChar byte
	fenceLen := 0
	for _, line := range lines {
		trimmed := strings.TrimLeft(line, " ")
		indent := len(line) - len(trimmed)
		if fenceLen == 0 {
			if indent <= 3 && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")) {
				ch := trimmed[0]
				n := 0
				for n < len(trimmed) && trimmed[n] == ch {
					n++
				}
				fenceChar, fenceLen = ch, n
				kept = append(kept, " ")
				continue
			}
			kept = append(kept, line)
		} else {
			if indent <= 3 && len(trimmed) >= fenceLen && trimmed[0] == fenceChar {
				n := 0
				for n < len(trimmed) && trimmed[n] == fenceChar {
					n++
				}
				if n >= fenceLen && strings.Trim(trimmed[n:], " \t\r") == "" {
					fenceLen = 0
				}
			}
		}
	}
	return strings.Join(kept, "\n")
}

func stripInlineCode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '`' {
			b.WriteByte(s[i])
			i++
			continue
		}
		n := 0
		for i+n < len(s) && s[i+n] == '`' {
			n++
		}
		delim := s[i : i+n]
		if end := strings.Index(s[i+n:], delim); end >= 0 {
			b.WriteByte(' ')
			i = i + n + end + n
			continue
		}
		b.WriteString(delim)
		i += n
	}
	return b.String()
}

func withoutCodeAndURLs(reply string) string {
	s := stripFencedCode(reply)
	s = stripInlineCode(s)
	return reURL.ReplaceAllString(s, " ")
}

func isMostlyEnglish(reply string) bool {
	text := strings.TrimSpace(withoutCodeAndURLs(reply))
	if utf8.RuneCountInString(text) < minLength {
		return false
	}
	var letters, han int
	for _, r := range text {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
			letters++
		} else if unicode.Is(unicode.Han, r) {
			han++
		}
	}
	return letters > lettersPerHan*han
}

type verdict struct {
	Block  bool
	Reason string
}

func judge(reply string, stopHookActive bool) verdict {
	if stopHookActive || !isMostlyEnglish(reply) {
		return verdict{}
	}
	return verdict{Block: true, Reason: blockReason}
}

type stopInput struct {
	StopHookActive       bool `json:"stop_hook_active"`
	LastAssistantMessage any  `json:"last_assistant_message"`
}

type claudeOutput struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

func claudeHook(stdin string) *claudeOutput {
	var in stopInput
	if err := json.Unmarshal([]byte(stdin), &in); err != nil {
		return nil
	}
	msg, ok := in.LastAssistantMessage.(string)
	if !ok {
		return nil
	}
	v := judge(msg, in.StopHookActive)
	if !v.Block {
		return nil
	}
	return &claudeOutput{Decision: "block", Reason: v.Reason}
}

func main() {
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		return
	}
	if out := claudeHook(string(raw)); out != nil {
		b, _ := json.Marshal(out)
		_, _ = os.Stdout.Write(b)
	}
}
