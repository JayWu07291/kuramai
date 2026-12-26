package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivacyStaticRulesAndWhitelists(t *testing.T) {
	blocked := []struct {
		name string
		file string
		line string
	}{
		{"r2 public url", "a.md", "https://pub-a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4.r2.dev/ios/source.json"},
		{"r2 s3 endpoint", "a.go", "https://a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4.r2.cloudflarestorage.com/b"},
		{"kuramai pair secret", "a.md", "kuramai-pair:v1:eyJrZXkiOiIxMjM0NSJ9"},
		{"kuramai key secret", "a.md", "kuramai-key:v1:abcdef1234567890"},
		{"r2 access key with context", "a.go", `R2_ACCESS_KEY_ID = "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4"`},
		{"r2 secret key with context", "a.go", `secret_access_key = "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4"`},
		{"personal email", "a.md", "realperson123@gmail.com"},
		{"local user path", "a.md", `C:\Users\alice99\secret.txt`},
		{"local drive path", "a.md", `E:\GitHub\kuramai`},
		{"private key header", "a.txt", "-----BEGIN RSA " + "PRIVATE KEY-----"},
		{"1password op uri", "a.md", "op://Private/Kuramai/key"},
		{"local linux home path", "a.md", "/ho" + "me/alice99/repos/kuramai"},
		{"local wsl mnt drive path", "a.md", "/mnt/e/GitHub/kuramai"},
		{"local wsl mnt users path", "a.md", "/mnt/c/Users/alice99/secret.txt"},
		{"workflow self-hosted", ".github/workflows/ci.yml", "runs-on: self-hosted"},
		{"source workflow self runner", ".source/workflows/ci.ts", "runsOn: 'self.laptop'"},
		{"source workflow quoted self runner", ".source/workflows/ci.ts", `"runsOn": "self.laptop"`},
		{"workflow sensitive var", ".github/workflows/ci.yml", "${{ vars.R2_BUCKET }}"},
		{"source workflow ctx.vars sensitive", ".source/workflows/ci.ts", "ctx.vars.R2_BUCKET"},
		{"source workflow vars list sensitive", ".source/workflows/ci.ts", "vars: ['CLOUDFLARE_ACCOUNT_ID']"},
	}
	for _, tc := range blocked {
		t.Run("block/"+tc.name, func(t *testing.T) {
			if got := privacyTextProblems(tc.file, tc.line, nil); len(got) == 0 {
				t.Errorf("expected violation for %q", tc.line)
			}
		})
	}

	allowed := []struct {
		name string
		file string
		line string
	}{
		{"workers.dev no longer blocked", "docs/adr/0001.md", "https://foo.bar.workers.dev"},
		{"cloudflareaccess no longer blocked", "docs/adr/0001.md", "https://myteam.cloudflareaccess.com"},
		{"pair prefix only", "docs/adr/0004.md", "共用 `kuramai-pair:v1:` 配對字串"},
		{"pair placeholder angle", "a.md", "kuramai-pair:v1:<payload>"},
		{"pair example prefix", "a.md", "kuramai-pair:v1:example-token"},
		{"key test prefix", "a.md", "kuramai-key:v1:test-1234"},
		{"r2 endpoint zero", "a.go", "https://00000000000000000000000000000000.r2.cloudflarestorage.com"},
		{"r2 endpoint sequential", "a.go", "https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com"},
		{"r2 endpoint angle", "a.md", "https://<account_id>.r2.cloudflarestorage.com"},
		{"r2 key repeated placeholder", "a.go", `R2_ACCESS_KEY_ID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"`},
		{"sigv4 official vector", "sigv4_test.go", `accessKey = "AKIAIOSFODNN7EXAMPLE"`},
		{"commit sha without key context", "a.md", "sha256: a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4"},
		{"safe email", "a.md", "example@gmail.com"},
		{"safe path", "a.md", `C:\Users\<user>\AppData`},
		{"safe linux placeholder path", "a.md", "/ho" + "me/<user>/repos"},
		{"safe source ci home path", "a.md", "/ho" + "me/source"},
		{"safe url with home segment", "a.md", "https://example.com/ho" + "me/dashboard"},
		{"safe relative path with home segment", "a.md", "app/ho" + "me/view.go"},
	}
	for _, tc := range allowed {
		t.Run("allow/"+tc.name, func(t *testing.T) {
			if got := privacyTextProblems(tc.file, tc.line, nil); len(got) > 0 {
				t.Errorf("unexpected violation for %q: %+v", tc.line, got)
			}
		})
	}
}

func TestPrivacyForbiddenTrackedAndLocalSecrets(t *testing.T) {
	files := []string{
		".privacy-local.json",
		"prod.creds",
		"prod.db",
		"prod.db-wal",
		"prod.db-shm",
		"000001.enc",
		".env",
		".env.local",
		"cert.pem",
		"id.p12",
		"app.mobileprovision",
		"priv.key",
		"ok.go",
		".claude/worktrees/wt/prod.db",
	}
	got := forbiddenTrackedFiles(files)
	if len(got) != 12 {
		t.Fatalf("forbidden count = %d, want 12: %+v", len(got), got)
	}

	secrets := localSecretsFrom(&privacyLocalConfig{
		AccountID:  "mysecretacctid1234",
		ProdBucket: "kuramai-prod-private",
		TestBucket: "kuramai-test-private",
	})
	selfProblems := privacyTextProblems(privacySelfTest, "leak: kuramai-prod-private and https://a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4.r2.cloudflarestorage.com", secrets)
	if len(selfProblems) != 1 || !strings.Contains(selfProblems[0].Rule, "prodBucket") {
		t.Fatalf("self test should skip static rules but still check local secrets, got %+v", selfProblems)
	}
}

func TestLoadPrivacyLocalFailsOnMalformedJSON(t *testing.T) {
	emptyDir := t.TempDir()
	secrets, err := loadPrivacyLocal(emptyDir)
	if err != nil || len(secrets) != 0 {
		t.Fatalf("missing local file want nil, nil, got %+v, %v", secrets, err)
	}

	badDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(badDir, privacyLocalFile), []byte("{bad json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadPrivacyLocal(badDir); err == nil {
		t.Fatal("malformed .privacy-local.json should return error")
	}
}
