package main

import (
	"io"
	"regexp"
	"strings"

	"github.com/JayWu07291/kuramai/cliproto"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

const minSecretLineBeforeCause = 12

var (
	secretPrefix       = regexp.MustCompile(`(?i)` + regexp.QuoteMeta(kuramaisync.PairPrefix) + `|` + regexp.QuoteMeta(kuramaisync.RecoveryKeyPrefix))
	secretFirstLine    = regexp.MustCompile(`^[^\s"、，。；：（）]+`)
	secretContinuation = regexp.MustCompile(`^([\r\n]+)([A-Za-z0-9+/=_-]+)($|[\r\n"'、，。；：（）]|: )`)
)

func redactSecrets(s string) string {
	var out strings.Builder
	for {
		loc := secretPrefix.FindStringIndex(s)
		if loc == nil {
			out.WriteString(s)
			return out.String()
		}
		out.WriteString(s[:loc[1]])
		s = s[loc[1]:]
		if n := secretLength(s); n > 0 {
			out.WriteString("［已隱藏］")
			s = s[n:]
		}
	}
}

func secretLength(s string) int {
	n := len(secretFirstLine.FindString(s))
	for {
		m := secretContinuation.FindStringSubmatch(s[n:])
		if m == nil || (m[3] == ": " && len(m[2]) < minSecretLineBeforeCause) {
			return n
		}
		n += len(m[1]) + len(m[2])
	}
}

func redactError(e *cliproto.Error) *cliproto.Error {
	if e == nil {
		return nil
	}
	e.Message = redactSecrets(e.Message)
	if e.Details != nil && e.Details.Divergence != nil {
		e.Details.Divergence.PreviewError = redactSecrets(e.Details.Divergence.PreviewError)
	}
	return e
}

func redactEnvelope(env cliproto.Envelope) cliproto.Envelope {
	env.Error = redactError(env.Error)
	if env.Sync != nil {
		env.Sync.Error = redactError(env.Sync.Error)
	}
	return env
}

type redactingWriter struct{ w io.Writer }

func (r redactingWriter) Write(p []byte) (int, error) {
	if _, err := io.WriteString(r.w, redactSecrets(string(p))); err != nil {
		return 0, err
	}
	return len(p), nil
}
