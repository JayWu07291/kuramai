package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/JayWu07291/kuramai/cliproto"
)

type cli struct {
	env      envFlag
	d        deps
	stdout   io.Writer
	stderr   io.Writer
	usageOut bytes.Buffer
	usageErr bytes.Buffer
	json     bool
	unparsed unparsedArgs
	result   result
}

type result struct {
	data any
	sync *cliproto.SyncResult
	text func(io.Writer)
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
		return redactError(cliproto.NewError(cliproto.CodeSyncIncomplete, e.notice))
	}
	return protoError(e.err)
}

func newCLI(d deps) *cli {
	c := &cli{d: d, stdout: d.stdout, stderr: d.stderr}
	c.d.stdout, c.d.stderr = &c.usageOut, &c.usageErr
	return c
}

func (c *cli) emit(r result) { c.result = r }

func (c *cli) finish(err error) int {
	if c.unparsed.jsonMode(c.json) {
		env := redactEnvelope(c.envelope(err))
		if werr := env.Write(c.stdout); werr != nil && env.Outcome == cliproto.OutcomeOK {
			return exitErr
		}
		return env.ExitCode()
	}
	c.d.stdout, c.d.stderr = c.stdout, redactingWriter{c.stderr}
	_, _ = c.usageOut.WriteTo(c.d.stdout)
	_, _ = c.usageErr.WriteTo(c.d.stderr)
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
		env, encodeErr = cliproto.OKEnvelope(cliproto.HelpResult{Help: c.usageOut.String() + c.usageErr.String()}, nil)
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
