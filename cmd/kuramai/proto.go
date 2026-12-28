package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/JayWu07291/kuramai/cliproto"
)

type cli struct {
	env       envFlag
	d         deps
	json      bool
	jsonReady bool
	jsonOut   io.Writer
	captured  bytes.Buffer
	result    result
}

type result struct {
	data any
	sync *cliproto.SyncResult
	text func(io.Writer)
}

type helpResult struct {
	Help string `json:"help"`
}

type partialError struct {
	result result
	err    error
	notice string
}

func (e *partialError) Error() string { return e.err.Error() }

func (e *partialError) Unwrap() error { return e.err }

func (e *partialError) protoError() *cliproto.Error {
	if e.result.sync != nil && e.result.sync.Error != nil {
		return cliproto.NewError(cliproto.CodeSyncIncomplete, e.notice)
	}
	return protoError(e.err)
}

func newCLI(args []string, d deps) *cli {
	c := &cli{d: d, json: jsonRequested(args)}
	if c.json {
		c.jsonOut = d.stdout
		c.d.stdout, c.d.stderr = &c.captured, &c.captured
	}
	return c
}

func isJSONFlag(arg string) bool {
	name, _, _ := strings.Cut(arg, "=")
	return name == "--json" || name == "-json"
}

func jsonFlagValue(arg string) (bool, error) {
	_, raw, hasValue := strings.Cut(arg, "=")
	if !hasValue {
		return true, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return true, fmt.Errorf("--json 必須是布林值，收到 %q", raw)
	}
	return v, nil
}

func jsonRequested(args []string) bool {
	requested := false
	for _, a := range args {
		if a == "--" {
			break
		}
		if isJSONFlag(a) {
			requested, _ = jsonFlagValue(a)
		}
	}
	return requested
}

func (c *cli) enableJSON() { c.jsonReady = true }

func (c *cli) emit(r result) { c.result = r }

func (c *cli) finish(err error) int {
	if c.json {
		env := c.envelope(err)
		if werr := env.Write(c.jsonOut); werr != nil && env.Outcome == cliproto.OutcomeOK {
			return exitErr
		}
		return env.ExitCode()
	}
	return c.finishText(err)
}

func (c *cli) envelope(err error) cliproto.Envelope {
	var env cliproto.Envelope
	var encodeErr error
	var partial *partialError
	switch {
	case err == nil:
		env, encodeErr = cliproto.OKEnvelope(c.result.data, c.result.sync)
	case errors.Is(err, flag.ErrHelp):
		env, encodeErr = cliproto.OKEnvelope(helpResult{Help: c.captured.String()}, nil)
	case errors.As(err, &partial):
		env, encodeErr = cliproto.PartialEnvelope(partial.result.data, partial.result.sync, partial.protoError())
	default:
		return cliproto.ErrorEnvelope(protoError(err))
	}
	if encodeErr != nil {
		return cliproto.ErrorEnvelope(protoError(encodeErr))
	}
	return env
}

func (c *cli) finishText(err error) int {
	if err == nil {
		c.result.print(c.d.stdout)
		return exitOK
	}
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	var usage usageError
	if errors.As(err, &usage) && usage.rootHelp {
		printRootHelp(c.d.stderr)
		return exitUsage
	}
	var partial *partialError
	isPartial := errors.As(err, &partial)
	if isPartial {
		partial.result.print(c.d.stdout)
	}
	c.printDivergenceSummary(err)
	_, _ = fmt.Fprintln(c.d.stderr, "✗", err)
	c.printErrorHint(err)
	if isPartial && partial.notice != "" {
		_, _ = fmt.Fprintln(c.d.stderr, partial.notice)
	}
	return classifyExit(err)
}

func (r result) print(w io.Writer) {
	if r.text != nil {
		r.text(w)
	}
}
