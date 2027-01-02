package guitest

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const helperEnv = "GUITEST_HELPER_MARKER"

func TestMain(m *testing.M) {
	if marker := os.Getenv(helperEnv); marker != "" {
		fmt.Fprintf(os.Stderr, "%s\n%s\n", os.Getenv("MYGO_AUTOMATION"), os.Getenv("KURAMAI_E2E_DATA_DIR"))
		if err := os.WriteFile(marker, nil, 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type fatalRecorder struct {
	testing.TB
	fatal string
}

func (r *fatalRecorder) Helper() {}

func (r *fatalRecorder) Fatal(args ...any) {
	r.fatal = fmt.Sprint(args...)
	runtime.Goexit()
}

func (r *fatalRecorder) Fatalf(format string, args ...any) { r.Fatal(fmt.Sprintf(format, args...)) }

func TestLaunchRefusesASocketThatAlreadyExists(t *testing.T) {
	dir, err := shortTempDir()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "a.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	var connected atomic.Bool
	go func() {
		if conn, err := l.Accept(); err == nil {
			connected.Store(true)
			_ = conn.Close()
		}
	}()

	marker := filepath.Join(dir, "started")
	recorder := &fatalRecorder{TB: t}
	finished := make(chan struct{})
	var app *App
	go func() {
		defer close(finished)
		app = Launch(recorder, LaunchOptions{Binary: os.Args[0], SocketPath: sock, Env: []string{helperEnv + "=" + marker}, Timeout: 5 * time.Second})
	}()
	<-finished
	if app != nil || !strings.Contains(recorder.fatal, sock) {
		t.Errorf("Launch 得到 %v，錯誤 %q，要指出 %s", app, recorder.fatal, sock)
	}
	if connected.Load() {
		t.Error("連上了別人的 socket")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("socket 已經存在，還是啟動了 app")
	}
}

func TestCallerEnvCannotOverrideTheSocketOrDataDir(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "started")
	app := Start(t, LaunchOptions{Binary: os.Args[0], Env: []string{
		helperEnv + "=" + marker, "MYGO_AUTOMATION=/elsewhere.sock", "KURAMAI_E2E_DATA_DIR=/elsewhere",
	}})
	<-app.exited
	if got, want := app.Stderr(), app.SocketPath+"\n"+app.DataDir+"\n"; got != want {
		t.Errorf("app 收到 %q，要 %q", got, want)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Error(err)
	}
}
