//go:build windows

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/internal/dpapi"
	"github.com/JayWu07291/kuramai/ledger"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

func TestInitAndPairCommandsUseRealWindowsDPAPIAndNeverFallbackToPlaintext(t *testing.T) {
	t.Parallel()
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

func TestReconcilePasswordsUseRealWindowsDPAPI(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	run := func(stdin string, args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		d := defaultDeps()
		d.stdin, d.stdout, d.stderr = strings.NewReader(stdin), &stdout, &stderr
		d.dataDir = func() (string, error) { return dir, nil }
		return execute(context.Background(), append([]string{"--env", "test"}, args...), d), stdout.String(), stderr.String()
	}
	must := func(stdin string, args ...string) string {
		t.Helper()
		code, out, errOut := run(stdin, args...)
		if code != exitOK {
			t.Fatalf("run(%v) = %d %s", args, code, errOut)
		}
		return out
	}
	profile, err := json.Marshal(pdfProfile())
	if err != nil {
		t.Fatal(err)
	}
	must(string(profile), "reconcile", "profile", "set", "--input", "-")
	must(`{"nickname":"室友","patterns":["王○明"]}`, "reconcile", "nickname", "set", "--input", "-")
	must(pdfFixturePassword+"\r\n", "reconcile", "password", "set", "--profile", "sample-pdf", "--account", "bank", "--password-stdin")

	sealedPath := filepath.Join(dir, "reconcile", "test", "passwords.sealed")
	sealed, err := os.ReadFile(sealedPath)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte(pdfFixturePassword)) {
		t.Error("保存的密碼不得是明文")
	}
	if out := must("", "reconcile", "password", "list"); !strings.Contains(out, "sample-pdf") || strings.Contains(out, pdfFixturePassword) {
		t.Errorf("密碼清單 = %q", out)
	}
	if out := must("", "reconcile", "profile", "test", "--profile", "sample-pdf", "--file", pdfFixture, "--use-saved-password"); !strings.Contains(out, "讀到 3 筆明細") {
		t.Errorf("用保存的密碼讀取 = %q", out)
	}
	sealer, err := defaultLocalSealer()
	if err != nil {
		t.Fatal(err)
	}
	other, err := dpapi.New("kuramai-other")
	if err != nil {
		t.Fatal(err)
	}
	blob, err := sealer.Seal([]byte(pdfFixturePassword))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Open(blob); err == nil {
		t.Error("不同的 entropy 也能解開保存的密碼")
	}
	var stored struct {
		SchemaVersion int               `json:"schema_version"`
		Env           string            `json:"env"`
		Passwords     map[string][]byte `json:"passwords"`
	}
	if err := json.Unmarshal(sealed, &stored); err != nil {
		t.Fatal(err)
	}
	ciphertext := stored.Passwords["sample-pdf"]
	ciphertext[len(ciphertext)-1] ^= 0xFF
	corrupted, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sealedPath, corrupted, 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ := run("", "--json", "reconcile", "profile", "test", "--profile", "sample-pdf", "--file", pdfFixture, "--use-saved-password")
	if env := mustEnvelope(t, code, out, ""); code != exitErr || env.Error == nil || env.Error.Code != "SAVED_PASSWORD_UNREADABLE" || env.Error.Category != "auth" {
		t.Errorf("密文損毀 = %d %s", code, out)
	}
	if out := must("", "reconcile", "password", "list"); !strings.Contains(out, "無法使用") {
		t.Errorf("密文損毀後的清單 = %q", out)
	}
	must("", "reconcile", "password", "delete", "--profile", "sample-pdf")
}
