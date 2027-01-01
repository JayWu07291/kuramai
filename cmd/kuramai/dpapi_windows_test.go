//go:build windows

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

func TestInitAndPairCommandsUseRealWindowsDPAPIAndNeverFallbackToPlaintext(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		d := deps{
			stdout:    &stdout,
			stderr:    &stderr,
			dataDir:   func() (string, error) { return dir, nil },
			credStore: kuramaisync.NewDPAPICredStore,
			s3Factory: func(kuramaisync.S3Config) kuramaisync.S3Client {
				return hookedS3{listErr: errors.New("dial tcp: no route")}
			},
			rateFetcher: func() ledger.RateFetcher { return noopRates{} },
			now:         time.Now,
			rand:        rand.Reader,
		}
		return execute(context.Background(), args, d), stdout.String(), stderr.String()
	}

	code, initOut, errOut := run("init", "--env", "test",
		"--endpoint", "https://example.invalid", "--bucket", "kuramai-test",
		"--access-key", "win-access", "--secret-key", "win-secret")
	if code != exitOK {
		t.Fatalf("init(DPAPI) = %d, stderr=%s", code, errOut)
	}
	credsPath := filepath.Join(dir, "test.creds")
	sealed, err := os.ReadFile(credsPath)
	if err != nil {
		t.Fatalf("找不到 DPAPI 憑證檔：%v", err)
	}
	if bytes.Contains(sealed, []byte("win-secret")) {
		t.Error("DPAPI 憑證檔不得含明文 secret")
	}

	code, pairOut, errOut := run("pair", "show", "--env", "test")
	if code != exitOK {
		t.Fatalf("pair show(DPAPI) = %d, stderr=%s", code, errOut)
	}
	pairStr := lineWithPrefix(pairOut, "kuramai-pair:v1:")
	recStr := lineWithPrefix(initOut, "kuramai-key:v1:")
	keyID, key, err := kuramaisync.DecodeRecoveryKey(recStr)
	if err != nil {
		t.Fatal(err)
	}
	creds, err := kuramaisync.DecodePair(pairStr, "test")
	if err != nil {
		t.Fatal(err)
	}
	if creds.KeyID != keyID || !bytes.Equal(creds.Key, key) {
		t.Error("DPAPI 往返後金鑰不符")
	}

	if code, _, errOut := run("pair", "remove", "--env", "test"); code != exitOK {
		t.Fatalf("pair remove(DPAPI) = %d, stderr=%s", code, errOut)
	}
	if _, err := os.Stat(credsPath); !os.IsNotExist(err) {
		t.Errorf("解除配對後仍有 DPAPI 憑證檔：%v", err)
	}
	if code, _, errOut := run("pair", "join", "--env", "test", "--pair-string", pairStr); code != exitPartial {
		t.Fatalf("連不上端點的 pair join(DPAPI) = %d，要 %d（stderr=%s）", code, exitPartial, errOut)
	}
	if code, again, errOut := run("pair", "show", "--env", "test"); code != exitOK || lineWithPrefix(again, "kuramai-pair:v1:") != pairStr {
		t.Errorf("匯入後的配對字串不符：%d %s", code, errOut)
	}

	if err := os.WriteFile(credsPath, []byte(`{"env":"test","secret_access_key":"plain"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, errOut = run("pair", "show", "--env", "test")
	if code != exitErr {
		t.Errorf("損毀 DPAPI 檔應回 %d，收到 %d (stderr=%s)", exitErr, code, errOut)
	}
	if !strings.Contains(errOut, "解開憑證檔") {
		t.Errorf("損毀 DPAPI 檔錯誤訊息不明確：%s", errOut)
	}
}
