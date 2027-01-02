package guitest

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	defaultLaunchTimeout = 30 * time.Second
	stopTimeout          = 5 * time.Second
	maxSocketPath        = 103
	listenTempName       = ".ma4294967295/s"
)

type LaunchOptions struct {
	Binary     string
	Args       []string
	Env        []string
	DataDir    string
	SocketPath string
	Timeout    time.Duration
}

type App struct {
	*Client
	SocketPath string
	DataDir    string

	cmd     *exec.Cmd
	stderr  lockedBuffer
	exited  chan struct{}
	waitErr error
	dir     string
	stop    sync.Once
	stopErr error
}

type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func fitsSocketPath(path string) bool {
	return len(path) <= maxSocketPath && len(filepath.Join(filepath.Dir(path), listenTempName)) <= maxSocketPath
}

func shortTempParents() []string {
	parents := []string{os.TempDir()}
	if runtime.GOOS != "windows" {
		return append(parents, "/tmp")
	}
	for _, userDir := range []func() (string, error){os.UserCacheDir, os.UserHomeDir} {
		if dir, err := userDir(); err == nil {
			parents = append(parents, dir)
		}
	}
	return parents
}

func shortTempDir() (string, error) {
	var errs []error
	for _, parent := range shortTempParents() {
		dir, err := os.MkdirTemp(parent, "kgt-*")
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if fitsSocketPath(filepath.Join(dir, "a.sock")) {
			return dir, nil
		}
		errs = append(errs, fmt.Errorf("%s 放不下 %d bytes 以內的 socket 路徑", dir, maxSocketPath), os.RemoveAll(dir))
	}
	return "", errors.Join(errs...)
}

func isolatedEnv(dir string) ([]string, error) {
	if runtime.GOOS == "windows" {
		return nil, nil
	}
	var env []string
	for _, name := range []string{"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR"} {
		path := filepath.Join(dir, strings.ToLower(name))
		if err := os.Mkdir(path, 0o700); err != nil {
			return nil, err
		}
		env = append(env, name+"="+path)
	}
	return env, shareNativeLibraries(filepath.Join(dir, "xdg_cache_home"))
}

func shareNativeLibraries(isolatedCache string) error {
	userCache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	shared := filepath.Join(userCache, "mygo", "natives")
	if err := errors.Join(os.MkdirAll(shared, 0o755), os.Mkdir(filepath.Join(isolatedCache, "mygo"), 0o700)); err != nil {
		return err
	}
	return os.Symlink(shared, filepath.Join(isolatedCache, "mygo", "natives"))
}

func checkUnusedSocket(path string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("socket 路徑 %s 要是絕對路徑", path)
	}
	if !fitsSocketPath(path) {
		return fmt.Errorf("socket 路徑 %s 太長，連同暫存檔要在 %d bytes 以內", path, maxSocketPath)
	}
	_, err := os.Lstat(path)
	if err == nil {
		return fmt.Errorf("socket 路徑 %s 已經存在，可能是別的 app 在監聽", path)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func Start(t testing.TB, opts LaunchOptions) *App {
	t.Helper()
	dir, err := shortTempDir()
	if err != nil {
		t.Fatal(err)
	}
	app := &App{SocketPath: opts.SocketPath, DataDir: opts.DataDir, dir: dir, exited: make(chan struct{})}
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(app.diagnostics())
		}
		if err := app.Close(); err != nil {
			t.Error(err)
		}
	})
	if app.SocketPath == "" {
		app.SocketPath = filepath.Join(dir, "a.sock")
	}
	if err := checkUnusedSocket(app.SocketPath); err != nil {
		t.Fatal(err)
	}
	if app.DataDir == "" {
		app.DataDir = filepath.Join(dir, "data")
	}
	env, err := isolatedEnv(dir)
	if err != nil {
		t.Fatal(err)
	}
	app.cmd = exec.Command(opts.Binary, opts.Args...)
	app.cmd.Env = slices.Concat(os.Environ(), env, opts.Env, []string{"MYGO_AUTOMATION=" + app.SocketPath, "KURAMAI_E2E_DATA_DIR=" + app.DataDir})
	app.cmd.Stderr = &app.stderr
	app.cmd.WaitDelay = stopTimeout
	if err := app.cmd.Start(); err != nil {
		app.cmd = nil
		t.Fatal(err)
	}
	go func() {
		app.waitErr = app.cmd.Wait()
		close(app.exited)
	}()
	return app
}

func Launch(t testing.TB, opts LaunchOptions) *App {
	t.Helper()
	app := Start(t, opts)
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultLaunchTimeout
	}
	client, err := dialUntil(app.SocketPath, timeout, app.exited)
	if errors.Is(err, errStopped) {
		t.Fatalf("%v：%v", err, app.waitErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	app.Client = client
	return app
}

func (a *App) Stderr() string { return a.stderr.String() }

func (a *App) Close() error {
	a.stop.Do(func() {
		var errs []error
		if a.Client != nil {
			errs = append(errs, a.Client.Close())
		}
		if a.cmd != nil {
			errs = append(errs, a.terminate())
		}
		a.stopErr = errors.Join(append(errs, os.RemoveAll(a.dir))...)
	})
	return a.stopErr
}

func (a *App) terminate() error {
	select {
	case <-a.exited:
		return a.exitError()
	default:
	}
	if err := a.cmd.Process.Signal(os.Interrupt); err != nil {
		return a.kill()
	}
	select {
	case <-a.exited:
		return a.exitError()
	case <-time.After(stopTimeout):
		return errors.Join(fmt.Errorf("app 收到中斷訊號後 %v 內沒有結束", stopTimeout), a.kill())
	}
}

func (a *App) kill() error {
	if err := a.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	<-a.exited
	return nil
}

func (a *App) exitError() error {
	if a.waitErr != nil {
		return fmt.Errorf("app 異常結束：%w", a.waitErr)
	}
	return nil
}

func (a *App) diagnostics() string {
	tree := "（沒有連線）"
	if a.Client != nil {
		nodes, err := a.Tree()
		if err != nil {
			tree = err.Error()
		} else {
			tree = FormatTree(nodes)
		}
	}
	return fmt.Sprintf("app stderr：\n%s\n畫面：\n%s", a.Stderr(), tree)
}
