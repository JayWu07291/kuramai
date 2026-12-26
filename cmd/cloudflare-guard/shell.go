package main

import (
	"regexp"
	"strings"
)

type word struct {
	text  string
	tilde bool
}

type shellCommand struct {
	words         []word
	substitutions []string
}

type lexer struct {
	text       string
	commands   []shellCommand
	command    shellCommand
	current    strings.Builder
	started    bool
	tilde      bool
	skipTarget bool
}

var reDigits = regexp.MustCompile(`^\d+$`)

func lex(text string) []shellCommand {
	l := &lexer{text: text}
	for i := 0; i < len(text); {
		i = l.next(i)
	}
	l.endCommand()
	return l.commands
}

func (l *lexer) at(i int) byte {
	if i < len(l.text) {
		return l.text[i]
	}
	return 0
}

func (l *lexer) write(s string) {
	l.started = true
	l.current.WriteString(s)
}

func (l *lexer) endWord() {
	if l.started && !l.skipTarget {
		l.command.words = append(l.command.words, word{text: l.current.String(), tilde: l.tilde})
	}
	if l.started {
		l.skipTarget = false
	}
	l.current.Reset()
	l.started, l.tilde = false, false
}

func (l *lexer) endCommand() {
	l.endWord()
	l.skipTarget = false
	if len(l.command.words) > 0 || len(l.command.substitutions) > 0 {
		l.commands = append(l.commands, l.command)
	}
	l.command = shellCommand{}
}

func (l *lexer) next(i int) int {
	c := l.text[i]
	if end := l.substitution(i); end > i {
		return end
	}
	switch {
	case c == '\\':
		return l.escape(i)
	case c == '\'':
		return l.singleQuoted(i)
	case c == '"':
		return l.doubleQuoted(i)
	case c == '<' || c == '>' || (c == '&' && l.at(i+1) == '>'):
		return l.redirection(i)
	case strings.IndexByte(" \t\r", c) >= 0:
		l.endWord()
	case strings.IndexByte(";&|()\n", c) >= 0:
		l.endCommand()
	case c == '#' && !l.started:
		if end := strings.IndexByte(l.text[i:], '\n'); end >= 0 {
			return i + end
		}
		return len(l.text)
	default:
		if c == '~' && !l.started {
			l.tilde = true
		}
		l.write(l.text[i : i+1])
	}
	return i + 1
}

func (l *lexer) substitution(i int) int {
	if l.text[i] == '`' {
		size := strings.IndexByte(l.text[i+1:], '`')
		if size < 0 {
			return i
		}
		return l.nest(i, i+1, i+1+size)
	}
	if strings.IndexByte("$<>", l.text[i]) < 0 || l.at(i+1) != '(' {
		return i
	}
	end := closingParen(l.text, i+2)
	if end < 0 {
		return i
	}
	return l.nest(i, i+2, end)
}

func (l *lexer) nest(start, inner, end int) int {
	l.command.substitutions = append(l.command.substitutions, l.text[inner:end])
	l.write(l.text[start : end+1])
	return end + 1
}

func (l *lexer) escape(i int) int {
	if size := lineContinuation(l.text[i:]); size > 0 {
		return i + size
	}
	if i+1 < len(l.text) && strings.IndexByte(" \t'\"\\$`;&|()<>#!*?{}", l.text[i+1]) >= 0 {
		l.write(l.text[i+1 : i+2])
		return i + 2
	}
	l.write(`\`)
	return i + 1
}

func lineContinuation(s string) int {
	for _, newline := range []string{"\\\n", "\\\r\n"} {
		if strings.HasPrefix(s, newline) {
			return len(newline)
		}
	}
	return 0
}

func (l *lexer) singleQuoted(i int) int {
	size := strings.IndexByte(l.text[i+1:], '\'')
	if size < 0 {
		l.write("'")
		return i + 1
	}
	l.write(l.text[i+1 : i+1+size])
	return i + size + 2
}

func (l *lexer) doubleQuoted(i int) int {
	escapes := true
	end := closingQuote(l.text, i+1, escapes)
	if end < 0 {
		escapes = false
		end = closingQuote(l.text, i+1, escapes)
	}
	if end < 0 {
		l.write(`"`)
		return i + 1
	}
	l.write("")
	for i++; i < end; {
		if next := l.quotedSubstitution(i); next > i {
			i = next
			continue
		}
		if escapes && l.text[i] == '\\' {
			if size := lineContinuation(l.text[i:]); size > 0 {
				i += size
				continue
			}
			if strings.IndexByte("\"\\$`", l.text[i+1]) >= 0 {
				i++
			}
		}
		l.write(l.text[i : i+1])
		i++
	}
	return end + 1
}

func (l *lexer) quotedSubstitution(i int) int {
	if l.text[i] == '<' || l.text[i] == '>' {
		return i
	}
	return l.substitution(i)
}

func (l *lexer) redirection(i int) int {
	if reDigits.MatchString(l.current.String()) {
		l.current.Reset()
		l.started = false
	}
	l.endWord()
	if l.text[i] == '&' {
		i++
	}
	for l.at(i) == '<' || l.at(i) == '>' {
		i++
	}
	if l.at(i) == '&' || l.at(i) == '|' {
		i++
	}
	l.skipTarget = true
	return i
}

func closingQuote(text string, i int, escapes bool) int {
	for ; i < len(text); i++ {
		switch {
		case text[i] == '\\' && escapes:
			i++
		case text[i] == '"':
			return i
		case strings.HasPrefix(text[i:], "$("):
			end := closingParen(text, i+2)
			if end < 0 {
				return -1
			}
			i = end
		}
	}
	return -1
}

func closingParen(text string, i int) int {
	for depth := 1; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '\'':
			if size := strings.IndexByte(text[i+1:], '\''); size >= 0 {
				i += size + 1
			}
		case '"':
			end := closingQuote(text, i+1, true)
			if end < 0 {
				return -1
			}
			i = end
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return -1
}
