package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/JayWu07291/kuramai/internal/checkutil"
)

const (
	privacyLocalFile = ".privacy-local.json"
	privacySelfTest  = "cmd/check/privacy_guard_test.go"
)

type privacyProblem struct {
	File string
	Line int
	Rule string
}

type localSecret struct {
	Label string
	Value string
}

type privacyLocalConfig struct {
	AccountID  string   `json:"accountId"`
	ProdBucket string   `json:"prodBucket"`
	TestBucket string   `json:"testBucket"`
	Buckets    []string `json:"buckets"`
}

var (
	privacySkipFiles = map[string]bool{
		"go.sum":       true,
		"tools/go.sum": true,
	}
	rePrivacySkipExt = regexp.MustCompile(`(?i)\.(?:png|jpe?g|gif|webp|ico|svg|woff2?|ttf|otf|pdf|zip|ipa)$`)
	reWorkflowFile   = regexp.MustCompile(`^(?:\.github/workflows/[^/]+\.ya?ml|\.source/workflows/[^/]+\.ts)$`)

	forbiddenTrackedPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?:^|/)\.privacy-local\.json$`),
		regexp.MustCompile(`(?i)\.creds$`),
		regexp.MustCompile(`(?i)\.db(?:-(?:wal|shm))?$`),
		regexp.MustCompile(`(?i)\.enc$`),
		regexp.MustCompile(`(?:^|/)\.env(?:\.local)?$`),
		regexp.MustCompile(`(?i)\.(?:pem|p12|mobileprovision|key)$`),
	}

	safeEmailUsers = map[string]bool{"me": true, "user": true, "you": true, "test": true, "example": true, "alice": true, "bob": true}
	safePathUsers  = map[string]bool{"user": true, "<user>": true, "source": true}
	safeSigV4Keys  = map[string]bool{
		"akiaiosfodnn7example":                     true,
		"wjalrxutnfemi/k7mdeng/bpxrficyexamplekey": true,
	}
	safeHexPlaceholders = map[string]bool{
		"0123456789abcdef0123456789abcdef":                                 true,
		"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef": true,
		"fedcba9876543210fedcba9876543210":                                 true,
		"fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210": true,
	}

	reR2PublicURL    = regexp.MustCompile(`(?i)\bpub-[0-9a-f]{32}\.r2\.dev\b`)
	reR2S3Endpoint   = regexp.MustCompile(`(?i)\b([0-9a-f]{32})\.r2\.cloudflarestorage\.com\b`)
	reKuramaiSecret  = regexp.MustCompile(`(?i)\b(kuramai-(?:pair|key):v1:)([^\s"'` + "`" + `<>)\]}、，。；：]*)`)
	reR2KeyContext   = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:r2|access[_-]?key(?:[_-]?id)?|secret[_-]?(?:access[_-]?)?key|s3[_-]?(?:access|secret)|aws[_-](?:access[_-]?key[_-]?id|secret[_-]?access[_-]?key))(?:$|[^a-z0-9])`)
	reHexToken       = regexp.MustCompile(`(?i)(?:^|[^0-9a-f])([0-9a-f]{32}|[0-9a-f]{64})(?:$|[^0-9a-f])`)
	rePersonalEmail  = regexp.MustCompile(`(?i)\b([A-Za-z0-9._%+-]+)@(?:gmail|googlemail|outlook|hotmail|live|yahoo|icloud|me|proton|protonmail)\.[A-Za-z]{2,}\b`)
	reLocalUserPath  = regexp.MustCompile(`(?i)(?:^|[\s"'` + "`" + `(=:,])(?:(?:[A-Za-z]:[\\/]|/mnt/[a-z]/|/)Users[\\/]|/ho` + `me/)([^\\/\s"'` + "`" + `<>]+)`)
	reLocalDrivePath = regexp.MustCompile(`(?i)(?:[A-Za-z]:[\\/]|/mnt/[a-z]/)(?:OneDrive|GitHub|KuramaiData|LedgerData)(?:[\\/]|$)`)
	reGenericSecret  = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----|op:` + `//[^\s"'` + "`" + `]+|\b(?:ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z\-_]{35}|sk-[A-Za-z0-9]{20,})\b`)

	reWorkflowSelfHosted = regexp.MustCompile(`\bself-hosted\b|['"]?runsOn['"]?\s*:\s*['"` + "`" + `]self\.`)
	reWorkflowVars       = regexp.MustCompile(`(?i)(?:\$\{\{\s*vars\.|\bctx\.vars\.|['"]?vars['"]?\s*:\s*\[[^\]]*['"])(?:CLOUDFLARE_ACCOUNT_ID|[A-Z0-9_]*(?:URL|BUCKET|DOMAIN|TOKEN|SECRET|KEY|ID))`)
)

func isRepeatedHex(s string) bool {
	if s == "" {
		return true
	}
	first := s[0]
	for i := 1; i < len(s); i++ {
		if s[i] != first {
			return false
		}
	}
	return true
}

func isSafeHexValue(hex string) bool {
	lower := strings.ToLower(hex)
	return isRepeatedHex(lower) || safeHexPlaceholders[lower]
}

func hasRealKuramaiSecret(line string) bool {
	matches := reKuramaiSecret.FindAllStringSubmatchIndex(line, -1)
	for _, m := range matches {
		payloadStart, payloadEnd := m[4], m[5]
		if payloadStart == payloadEnd {
			if payloadEnd < len(line) && line[payloadEnd] == '<' {
				continue
			}
			continue
		}
		payload := strings.ToLower(line[payloadStart:payloadEnd])
		if strings.HasPrefix(payload, "example") || strings.HasPrefix(payload, "test-") {
			continue
		}
		return true
	}
	return false
}

func hasRealR2Endpoint(line string) bool {
	for _, m := range reR2S3Endpoint.FindAllStringSubmatch(line, -1) {
		if !isSafeHexValue(m[1]) {
			return true
		}
	}
	return false
}

func hasRealR2ContextKey(line string) bool {
	if !reR2KeyContext.MatchString(line) {
		return false
	}
	for _, m := range reHexToken.FindAllStringSubmatch(line, -1) {
		if !isSafeHexValue(m[1]) {
			return true
		}
	}
	return false
}

func hasRealGenericSecret(line string) bool {
	for _, m := range reGenericSecret.FindAllString(line, -1) {
		if safeSigV4Keys[strings.ToLower(m)] {
			continue
		}
		return true
	}
	return false
}

func hasRealPersonalEmail(line string) bool {
	for _, m := range rePersonalEmail.FindAllStringSubmatch(line, -1) {
		if !safeEmailUsers[strings.ToLower(m[1])] {
			return true
		}
	}
	return false
}

func hasRealLocalPath(line string) bool {
	if reLocalDrivePath.MatchString(line) {
		return true
	}
	for _, m := range reLocalUserPath.FindAllStringSubmatch(line, -1) {
		if !safePathUsers[strings.ToLower(m[1])] {
			return true
		}
	}
	return false
}

type privacyLineRule struct {
	name string
	test func(string) bool
}

var privacyTextRules = []privacyLineRule{
	{name: "禁止硬編碼公開 r2.dev 網址", test: reR2PublicURL.MatchString},
	{name: "禁止硬編碼真實 R2 S3 端點", test: hasRealR2Endpoint},
	{name: "禁止寫入真實配對字串或復原金鑰", test: hasRealKuramaiSecret},
	{name: "禁止寫入 R2 Access Key ID 或 Secret Access Key", test: hasRealR2ContextKey},
	{name: "禁止寫入個人 Email 地址", test: hasRealPersonalEmail},
	{name: "禁止寫入本機檔案路徑", test: hasRealLocalPath},
	{name: "禁止寫入私鑰、權杖或 1Password op:// 參照", test: hasRealGenericSecret},
}

var privacyWorkflowRules = []privacyLineRule{
	{name: "Public Repo 的 workflow 不得使用 self-hosted runner", test: reWorkflowSelfHosted.MatchString},
	{name: "workflow 的雲端識別碼與網址必須放 Secrets，不得放 vars", test: reWorkflowVars.MatchString},
}

func localSecretsFrom(cfg *privacyLocalConfig) []localSecret {
	if cfg == nil {
		return nil
	}
	var out []localSecret
	seen := map[string]bool{}
	add := func(label, raw string) {
		val := strings.ToLower(strings.TrimSpace(raw))
		if len(val) < 6 || seen[val] {
			return
		}
		seen[val] = true
		out = append(out, localSecret{Label: label, Value: val})
	}
	add("accountId", cfg.AccountID)
	add("prodBucket", cfg.ProdBucket)
	add("testBucket", cfg.TestBucket)
	for i, b := range cfg.Buckets {
		add(fmt.Sprintf("buckets[%d]", i), b)
	}
	return out
}

func loadPrivacyLocal(root string) ([]localSecret, error) {
	path := filepath.Join(root, privacyLocalFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("讀取 %s 失敗：%w", privacyLocalFile, err)
	}
	var cfg privacyLocalConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("%s 格式無效：%w", privacyLocalFile, err)
	}
	return localSecretsFrom(&cfg), nil
}

func forbiddenTrackedFiles(files []string) []privacyProblem {
	var problems []privacyProblem
	for _, f := range files {
		if strings.HasPrefix(f, ".claude/worktrees/") {
			continue
		}
		for _, rx := range forbiddenTrackedPatterns {
			if rx.MatchString(f) {
				problems = append(problems, privacyProblem{File: f, Line: 0, Rule: "禁止追蹤本機私密設定、資料庫或金鑰檔案"})
				break
			}
		}
	}
	return problems
}

func privacyTextProblems(file, source string, secrets []localSecret) []privacyProblem {
	var problems []privacyProblem
	isWorkflow := reWorkflowFile.MatchString(file)
	skipGeneric := file == privacySelfTest
	lines := strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n")
	for i, line := range lines {
		lowered := strings.ToLower(line)
		if !skipGeneric {
			for _, rule := range privacyTextRules {
				if rule.test(line) {
					problems = append(problems, privacyProblem{File: file, Line: i + 1, Rule: rule.name})
				}
			}
			if isWorkflow {
				for _, rule := range privacyWorkflowRules {
					if rule.test(line) {
						problems = append(problems, privacyProblem{File: file, Line: i + 1, Rule: rule.name})
					}
				}
			}
		}
		for _, s := range secrets {
			if strings.Contains(lowered, s.Value) {
				problems = append(problems, privacyProblem{File: file, Line: i + 1, Rule: fmt.Sprintf("包含本機隱私清單的實際值（%s）", s.Label)})
			}
		}
	}
	return problems
}

func privacyScannedFiles(files []string) []string {
	var out []string
	for _, f := range files {
		if f == "" || strings.HasPrefix(f, ".claude/worktrees/") || privacySkipFiles[f] || rePrivacySkipExt.MatchString(f) {
			continue
		}
		out = append(out, f)
	}
	return out
}

func scanRepoPrivacy(files []string, read func(string) (string, error), secrets []localSecret) []privacyProblem {
	problems := forbiddenTrackedFiles(files)
	for _, f := range privacyScannedFiles(files) {
		content, err := read(f)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			continue
		}
		problems = append(problems, privacyTextProblems(f, content, secrets)...)
	}
	return problems
}

func formatPrivacyProblems(problems []privacyProblem) string {
	lines := make([]string, 0, len(problems))
	for _, p := range problems {
		if p.Line > 0 {
			lines = append(lines, fmt.Sprintf("%s:%d\t%s", p.File, p.Line, p.Rule))
		} else {
			lines = append(lines, fmt.Sprintf("%s\t%s", p.File, p.Rule))
		}
	}
	return strings.Join(lines, "\n")
}

func runPrivacyGuard(root string, args []string) error {
	secrets, err := loadPrivacyLocal(root)
	if err != nil {
		return err
	}
	if len(args) > 0 && args[0] == "--stdin" {
		label := "stdin"
		if len(args) > 1 {
			label = args[1]
		}
		raw, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}
		problems := privacyTextProblems(label, string(raw), secrets)
		if len(problems) > 0 {
			return fmt.Errorf("隱私檢查失敗：\n%s", formatPrivacyProblems(problems))
		}
		fmt.Printf("%s 通過隱私檢查。\n", label)
		return nil
	}
	files, err := checkutil.RepoFiles(root)
	if err != nil {
		return err
	}
	problems := scanRepoPrivacy(files, readRepoFile(root), secrets)
	if len(problems) > 0 {
		return fmt.Errorf("隱私檢查失敗：\n%s", formatPrivacyProblems(problems))
	}
	fmt.Printf("隱私檢查通過（已掃描 %d 個檔案）。\n", len(privacyScannedFiles(files)))
	return nil
}
