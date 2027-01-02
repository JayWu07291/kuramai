package cliproto

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

const (
	defaultExecutable = "kuramai"
	execWaitDelay     = time.Second
)

type Env string

const (
	EnvProd Env = "prod"
	EnvTest Env = "test"
)

type Request struct {
	Args  []string
	Stdin io.Reader
}

type Response struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

type Runner interface {
	Run(ctx context.Context, req Request) (Response, error)
}

type RunnerFunc func(ctx context.Context, req Request) (Response, error)

func (f RunnerFunc) Run(ctx context.Context, req Request) (Response, error) { return f(ctx, req) }

type ExecRunner struct {
	Path string
	Env  []string
}

func mergeProcessEnv(base, overrides []string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	index := make(map[string]int, len(base)+len(overrides))
	norm := func(k string) string {
		if runtime.GOOS == "windows" {
			return strings.ToUpper(k)
		}
		return k
	}
	put := func(entry string) {
		k, _, ok := strings.Cut(entry, "=")
		if !ok {
			out = append(out, entry)
			return
		}
		nk := norm(k)
		if idx, exists := index[nk]; exists {
			out[idx] = entry
			return
		}
		index[nk] = len(out)
		out = append(out, entry)
	}
	for _, e := range base {
		put(e)
	}
	for _, e := range overrides {
		put(e)
	}
	return out
}

func (r ExecRunner) Run(ctx context.Context, req Request) (Response, error) {
	path := r.Path
	if path == "" {
		path = defaultExecutable
	}
	var stdout, stderr bytes.Buffer
	killed := false
	cmd := exec.CommandContext(ctx, path, req.Args...)
	if len(r.Env) > 0 {
		cmd.Env = mergeProcessEnv(os.Environ(), r.Env)
	}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = execWaitDelay
	cmd.Cancel = func() error {
		err := cmd.Process.Kill()
		killed = err == nil
		return err
	}
	if err := startWithStdin(cmd, req.Stdin); err != nil {
		return Response{}, err
	}
	err := cmd.Wait()
	if killed {
		return Response{}, fmt.Errorf("已中斷 %s，寫入結果不明：%w", path, ctx.Err())
	}
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		return Response{}, err
	}
	return Response{Stdout: stdout.Bytes(), Stderr: stderr.Bytes(), ExitCode: cmd.ProcessState.ExitCode()}, nil
}

func startWithStdin(cmd *exec.Cmd, stdin io.Reader) error {
	if stdin == nil {
		return cmd.Start()
	}
	pipe, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		_, _ = io.Copy(pipe, stdin)
		_ = pipe.Close()
	}()
	return nil
}

type Client struct {
	env    Env
	runner Runner
}

func NewClient(env Env, runner Runner) (*Client, error) {
	if env != EnvProd && env != EnvTest {
		return nil, fmt.Errorf("環境必須是 prod 或 test，收到 %q", env)
	}
	if runner == nil {
		runner = ExecRunner{}
	}
	return &Client{env: env, runner: runner}, nil
}

type Result[T any] struct {
	Outcome Outcome
	Data    T
	Sync    *SyncResult
	Error   *Error
}

type invocation struct {
	args   []string
	input  any
	secret string
}

func call[T any](ctx context.Context, c *Client, inv invocation) (Result[T], error) {
	var req Request
	if c.env != "" {
		req.Args = append(req.Args, "--env", string(c.env))
	}
	req.Args = append(append(req.Args, "--json"), inv.args...)
	if inv.input != nil {
		raw, err := marshal(inv.input)
		if err != nil {
			return Result[T]{}, fmt.Errorf("編碼請求：%w", err)
		}
		req.Args = append(req.Args, "--input", "-")
		req.Stdin = bytes.NewReader(raw)
	}
	if inv.secret != "" {
		req.Stdin = strings.NewReader(inv.secret)
	}
	resp, err := c.runner.Run(ctx, req)
	if err != nil {
		return Result[T]{}, fmt.Errorf("執行 kuramai：%w", err)
	}
	env, err := decodeEnvelope(resp)
	if err != nil {
		return Result[T]{}, malformed(resp, err)
	}
	if env.Outcome == OutcomeError {
		return Result[T]{}, env.Error
	}
	res := Result[T]{Outcome: env.Outcome, Sync: env.Sync, Error: env.Error}
	if err := json.Unmarshal(env.Data, &res.Data); err != nil {
		return Result[T]{}, malformed(resp, fmt.Errorf("%w：%w", ErrInvalidOutput, err))
	}
	if data, ok := any(res.Data).(interface{ validate() error }); ok {
		if err := data.validate(); err != nil {
			return Result[T]{}, malformed(resp, fmt.Errorf("%w：%w", ErrInconsistentEnvelope, err))
		}
	}
	return res, nil
}

func malformed(resp Response, reason error) *ProtocolError {
	return &ProtocolError{Reason: reason, ExitCode: resp.ExitCode, Stderr: string(resp.Stderr)}
}
