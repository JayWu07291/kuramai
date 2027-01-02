package reconcile

import (
	"bytes"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func ignoreAll(t *testing.T, s *Store, l LedgerState, draft Session) {
	t.Helper()
	for _, it := range draft.Items {
		if it.Status == StatusPending {
			if _, err := decide(s, l, it.ID, ResolutionInput{Action: ActionIgnore}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := commit(s); err != nil {
		t.Fatal(err)
	}
}

func TestOverlappingStatementsSkipCommittedLines(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	if err := s.SaveNicknames(nicknames); err != nil {
		t.Fatal(err)
	}
	l := ledgerOf(1, spend("a", "2026-11-05", 100000))
	coffee := line("2026-11-10", "咖啡", -60000)
	toFriend := line("2026-11-11", "轉帳 王○明", -500000)
	numbered := line("2026-11-12", "超市", -80000)
	numbered.ExternalID = "T1"
	first := start(t, s, l, line("2026-11-05", "午餐", -100000), coffee, coffee, toFriend, numbered)
	if first.Items[1].Line.Fingerprint == first.Items[2].Line.Fingerprint {
		t.Error("同日同金額的 2 筆明細指紋相同")
	}
	if _, err := s.StartSession(StartInput{Ledger: l, Now: testNow}); !errors.Is(err, ErrSessionExists) {
		t.Errorf("重複開始對帳得到 %v", err)
	}
	ignoreAll(t, s, l, first)

	renamed := nicknames
	renamed.Counterparties = []NicknameRule{{Nickname: "阿明", Patterns: []string{"王○明"}}}
	if err := s.SaveNicknames(renamed); err != nil {
		t.Fatal(err)
	}
	reworded := numbered
	reworded.Description = "超市購物"
	second := start(t, s, l, coffee, coffee, coffee, toFriend, reworded, line("2026-11-05", " 午餐 ", -100000), line("2026-11-15", "新的明細", -100000))
	if second.AlreadyCommitted != 5 || len(second.Items) != 2 {
		t.Fatalf("跳過 %d 筆、留下 %d 筆，要 5 筆和 2 筆", second.AlreadyCommitted, len(second.Items))
	}
	if second.Items[1].Status != StatusPending || len(second.Items[1].CandidateTxIDs) != 0 {
		t.Errorf("已對過帳的交易又成為候選：%+v", second.Items[1])
	}
	ignoreAll(t, s, l, second)
	history, err := s.History(bank.ID)
	if err != nil || len(history.Entries) != 7 {
		t.Errorf("對帳歷史有 %d 筆（%v），要 7 筆", len(history.Entries), err)
	}
	if history.Entries[0].TxID != "a" {
		t.Errorf("第 1 筆歷史 = %+v，要記住交易 a", history.Entries[0])
	}
	third := start(t, s, l, coffee, coffee, coffee, toFriend, numbered)
	if len(third.Items) != 0 {
		t.Errorf("第 3 次匯入留下 %+v", third.Items)
	}
}

func TestStoreKeepsEnvironmentsApartAndNeverTouchesTheLedger(t *testing.T) {
	t.Parallel()
	s, dir := openTestStore(t)
	for _, name := range []string{"prod.db", "test.db"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("ledger"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SaveNicknames(nicknames); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveProfile(csvProfile()); err != nil {
		t.Fatal(err)
	}
	l := ledgerOf(1)
	ignoreAll(t, s, l, start(t, s, l, line("2026-11-05", "午餐", -100000)))
	start(t, s, l)
	want := []string{"prod.db", "reconcile/test.lock", "reconcile/test/" + accountFile(historyDir, bank.ID), "reconcile/test/nicknames.json", "reconcile/test/profiles.json", "reconcile/test/" + accountFile(sessionsDir, bank.ID), "test.db"}
	files := filesUnder(t, dir)
	if got := slices.Sorted(maps.Keys(files)); !slices.Equal(got, want) {
		t.Errorf("檔案 = %v，要 %v", got, want)
	}
	if files["prod.db"] != "ledger" || files["test.db"] != "ledger" {
		t.Error("對帳改了帳本檔案")
	}
	prod, err := OpenStore(dir, EnvProd)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prod.Session(bank.ID); !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("正式環境讀到測試環境的草稿：%v", err)
	}
	if err := os.Rename(filepath.Join(dir, "reconcile", "test"), filepath.Join(dir, "reconcile", "prod")); err != nil {
		t.Fatal(err)
	}
	if _, err := prod.Session(bank.ID); !errors.Is(err, ErrEnvMismatch) {
		t.Errorf("別的環境的檔案得到 %v，要 ErrEnvMismatch", err)
	}
	for _, env := range []Env{"", "dev", "../test"} {
		if _, err := OpenStore(dir, env); err == nil {
			t.Errorf("環境 %q 沒有錯誤", env)
		}
	}
}

func TestAccountIDsBecomeSafeFileNames(t *testing.T) {
	t.Parallel()
	seen := map[string]string{}
	for _, id := range []string{"../../test", "帳戶", "CON", "a:b", "", "bank", "BANK", "Bank", fileKey("bank")} {
		key := strings.ToLower(fileKey(id))
		if key != fileKey(id) || !bundledFile(accountFile(historyDir, id)) {
			t.Errorf("fileKey(%q) = %q", id, fileKey(id))
		}
		if had, ok := seen[key]; ok {
			t.Errorf("帳戶 %q 和 %q 共用檔名", id, had)
		}
		seen[key] = id
	}
}

func TestProfilesAreSavedReplacedAndDeleted(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	p := csvProfile()
	for _, name := range []string{"舊名", "新名"} {
		p.Name = name
		if err := s.SaveProfile(p); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.Profile(p.ID); err != nil || got.Name != "新名" {
		t.Errorf("Profile() = %+v（%v）", got, err)
	}
	if all, err := s.Profiles(); err != nil || len(all) != 1 {
		t.Errorf("有 %d 個設定檔（%v），要 1 個", len(all), err)
	}
	if err := s.DeleteProfile(p.ID); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{s.DeleteProfile(p.ID), func() error { _, err := s.Profile(p.ID); return err }()} {
		if !errors.Is(err, ErrProfileNotFound) {
			t.Errorf("刪除後得到 %v，要 ErrProfileNotFound", err)
		}
	}
}

type xorSealer byte

func (x xorSealer) Seal(plain []byte) ([]byte, error) {
	out := []byte{byte(x)}
	for _, b := range plain {
		out = append(out, b^byte(x))
	}
	return out, nil
}

func (x xorSealer) Open(sealed []byte) ([]byte, error) {
	if len(sealed) == 0 || sealed[0] != byte(x) {
		return nil, errors.New("解不開")
	}
	out, err := x.Seal(sealed[1:])
	return out[1:], err
}

func TestPasswordStoreSealsOnePasswordPerProfile(t *testing.T) {
	t.Parallel()
	s, dir := openTestStore(t)
	passwords, err := NewPasswordStore(s, xorSealer(0x5A))
	if err != nil {
		t.Fatal(err)
	}
	if err := passwords.Set("missing", bank.ID, "pw"); !errors.Is(err, ErrProfileNotFound) {
		t.Errorf("沒有設定檔時得到 %v", err)
	}
	if err := s.SaveProfile(csvProfile()); err != nil {
		t.Fatal(err)
	}
	if err := passwords.Set("sample-csv", bank.ID, "範例密碼"); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := passwords.Get("sample-csv"); err != nil || !ok || got != "範例密碼" {
		t.Errorf("Get() = %q %v %v", got, ok, err)
	}
	if strings.Contains(filesUnder(t, dir)["reconcile/test/passwords.sealed"], "範例密碼") {
		t.Error("密碼檔含有明文")
	}
	other, err := NewPasswordStore(s, xorSealer(0x33))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := other.Get("sample-csv"); err == nil {
		t.Error("別的密封方式也能讀到密碼")
	}
	if err := passwords.Delete("sample-csv"); err != nil {
		t.Fatal(err)
	}
	if left, err := passwords.List(); err != nil || len(left) != 0 {
		t.Errorf("刪除後還有 %v（%v）", left, err)
	}
	if err := passwords.Delete("sample-csv"); !errors.Is(err, ErrPasswordNotFound) {
		t.Errorf("重複刪除得到 %v，要 ErrPasswordNotFound", err)
	}
	if _, err := NewPasswordStore(s, nil); err == nil {
		t.Error("沒有密封方式卻能保存密碼")
	}
}

func TestBundleRoundTripsWithTheRightPassphraseAndEnvironment(t *testing.T) {
	t.Parallel()
	source, dir := openTestStore(t)
	if err := source.SaveNicknames(nicknames); err != nil {
		t.Fatal(err)
	}
	if err := source.SaveProfile(csvProfile()); err != nil {
		t.Fatal(err)
	}
	l := ledgerOf(1, spend("a", "2026-11-05", 100000))
	ignoreAll(t, source, l, start(t, source, l, line("2026-11-05", "午餐", -100000)))
	start(t, source, l, line("2026-11-06", "轉帳 王○明", -7000))
	if err := source.write(passwordsFile, []byte("sealed")); err != nil {
		t.Fatal(err)
	}
	if _, err := source.ExportBundle(""); err == nil {
		t.Error("空的備份密碼沒有錯誤")
	}
	bundle, err := source.ExportBundle("備份密碼")
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"王○明", "室友", "午餐", "範例銀行"} {
		if bytes.Contains(bundle, []byte(secret)) {
			t.Errorf("備份檔看得到 %q", secret)
		}
	}

	target, targetDir := openTestStore(t)
	if err := target.ImportBundle(bundle, "錯誤密碼", ImportOptions{}); !errors.Is(err, ErrIncorrectPassword) {
		t.Errorf("錯誤密碼得到 %v", err)
	}
	prod, err := OpenStore(targetDir, EnvProd)
	if err != nil {
		t.Fatal(err)
	}
	if err := prod.ImportBundle(bundle, "備份密碼", ImportOptions{}); !errors.Is(err, ErrEnvMismatch) {
		t.Errorf("環境不同得到 %v", err)
	}
	relabeled := bytes.Replace(bundle, []byte(`"env":"test"`), []byte(`"env":"prod"`), 1)
	if err := prod.ImportBundle(relabeled, "備份密碼", ImportOptions{}); !errors.Is(err, ErrIncorrectPassword) {
		t.Errorf("竄改環境得到 %v", err)
	}
	for name, broken := range map[string][]byte{"空檔案": nil, "只有開頭": bundle[:30], "改了 1 個 byte": append(slices.Clone(bundle[:len(bundle)-1]), bundle[len(bundle)-1]^1)} {
		if err := target.ImportBundle(broken, "備份密碼", ImportOptions{}); err == nil {
			t.Errorf("%s：沒有錯誤", name)
		}
	}
	if files := filesUnder(t, targetDir); len(files) != 0 {
		t.Fatalf("被拒絕的還原寫了檔案：%v", files)
	}
	if err := target.ImportBundle(bundle, "備份密碼", ImportOptions{}); err != nil {
		t.Fatal(err)
	}
	want := filesUnder(t, dir)
	delete(want, "reconcile/test/"+passwordsFile)
	delete(want, "reconcile/test/"+accountFile(sessionsDir, bank.ID))
	if _, err := target.Session(bank.ID); !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("還原後的草稿得到 %v，要 ErrSessionNotFound", err)
	}
	if got := filesUnder(t, targetDir); !maps.Equal(got, want) {
		t.Errorf("還原後的檔案 = %v，要 %v", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
	}

	if err := target.ImportBundle(bundle, "備份密碼", ImportOptions{}); !errors.Is(err, ErrStoreNotEmpty) {
		t.Errorf("已有資料時得到 %v", err)
	}
	extra := History{SchemaVersion: schemaVersion, Env: EnvTest, AccountID: "extra"}
	if err := target.writeJSON(accountFile(historyDir, "extra"), extra); err != nil {
		t.Fatal(err)
	}
	if err := target.write(passwordsFile, []byte("目的地的密碼")); err != nil {
		t.Fatal(err)
	}
	start(t, target, ledgerOf(1), line("2026-11-07", "咖啡", -6000))
	if err := target.ImportBundle(bundle, "備份密碼", ImportOptions{Replace: true}); err != nil {
		t.Fatal(err)
	}
	want["reconcile/test/"+passwordsFile] = "目的地的密碼"
	if got := filesUnder(t, targetDir); !maps.Equal(got, want) {
		t.Errorf("取代後的檔案 = %v", slices.Sorted(maps.Keys(got)))
	}
}

func hundredLinePDF(t testing.TB) ([]byte, LedgerState) {
	t.Helper()
	var rows [][]string
	var txs []rules.TransactionRow
	balance := int64(90000)
	for i := range 100 {
		day := i%28 + 1
		amount := int64(100 + i)
		balance -= amount
		rows = append(rows, []string{"115/11/" + twoDigits(day), "跨行轉帳 王○明", rocAmount(amount), "", fmt.Sprint(balance), "聚餐"})
		txs = append(txs, spend("tx-"+rocAmount(amount), "2026-11-"+twoDigits(day), amount*rules.AmountScale))
	}
	return buildPDF(t, pdfAES256, "pw", statementPages(pdfHeader, rows, fmt.Sprintf("期末餘額：115/11/30 %d 元", balance), 40)), ledgerOf(1, txs...)
}

func twoDigits(n int) string { return string([]byte{'0' + byte(n/10), '0' + byte(n%10)}) }

func rocAmount(n int64) string {
	return string([]byte{'0' + byte(n/100), '0' + byte(n/10%10), '0' + byte(n%10)})
}

func reconcileHundredLines(t testing.TB, data []byte, l LedgerState) Session {
	t.Helper()
	statement, err := ParseStatement(data, pdfProfile(), "pw")
	if err != nil {
		t.Fatal(err)
	}
	in := StartInput{Statement: statement, Profile: pdfProfile(), Ledger: l, Now: testNow}
	sanitized, err := in.sanitized(nicknames)
	if err != nil {
		t.Fatal(err)
	}
	got, err := newSession(EnvTest, in, sanitized, History{})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestHundredLineEncryptedPDFMatchesEndToEnd(t *testing.T) {
	t.Parallel()
	data, l := hundredLinePDF(t)
	got := reconcileHundredLines(t, data, l)
	if len(got.Items) != 100 {
		t.Fatalf("得到 %d 筆明細，要 100 筆", len(got.Items))
	}
	for _, it := range got.Items {
		if it.Status != StatusMatchedAuto || it.Line.CounterpartyNickname != "室友" {
			t.Errorf("%s = %+v", it.ID, it)
		}
	}
}

func BenchmarkHundredLineEncryptedPDF(b *testing.B) {
	data, l := hundredLinePDF(b)
	for b.Loop() {
		reconcileHundredLines(b, data, l)
	}
}

func TestDeletingAProfileForgetsItsPassword(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	passwords, err := NewPasswordStore(s, xorSealer(0x5A))
	if err != nil {
		t.Fatal(err)
	}
	other := csvProfile()
	other.ID = "other"
	for _, p := range []Profile{csvProfile(), other} {
		if err := errors.Join(s.SaveProfile(p), passwords.Set(p.ID, p.AccountID, "密碼-"+p.ID)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteProfile("sample-csv"); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := passwords.Get("sample-csv"); !errors.Is(err, ErrProfileNotFound) || ok || got != "" {
		t.Errorf("刪除設定檔後 Get() = %q %v %v", got, ok, err)
	}
	stored, err := s.passwords()
	if err != nil || len(stored) != 1 {
		t.Errorf("還保存 %d 個密碼（%v），要 1 個", len(stored), err)
	}
	if err := s.SaveProfile(csvProfile()); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := passwords.Get("sample-csv"); err != nil || ok {
		t.Errorf("重建設定檔後 Get() = %q %v %v，要沒有密碼", got, ok, err)
	}
	if got, ok, err := passwords.Get("other"); err != nil || !ok || got != "密碼-other" {
		t.Errorf("別的設定檔的密碼 = %q %v %v", got, ok, err)
	}
	stored["sample-csv"] = stored["other"]
	if err := s.savePasswords(stored); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := passwords.Get("sample-csv"); err == nil || ok {
		t.Errorf("換位的密封密碼讀出 %q", got)
	}
}

func TestAbortChecksWhoOwnsTheDraft(t *testing.T) {
	t.Parallel()
	s, dir := openTestStore(t)
	draft := start(t, s, ledgerOf(1), line("2026-11-05", "午餐", -1000))
	name := accountFile(sessionsDir, "other")
	if err := s.writeJSON(name, draft); err != nil {
		t.Fatal(err)
	}
	if err := s.AbortSession("other"); err == nil {
		t.Error("刪掉了別的付款帳戶的草稿")
	}
	if _, ok := filesUnder(t, dir)["reconcile/test/"+name]; !ok {
		t.Error("別的付款帳戶的草稿不見了")
	}
	if err := s.AbortSession(bank.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.AbortSession(bank.ID); !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("再次中止得到 %v", err)
	}
}

func filledStore(t *testing.T) (*Store, string) {
	t.Helper()
	s, dir := openTestStore(t)
	if err := errors.Join(s.SaveNicknames(nicknames), s.SaveProfile(csvProfile())); err != nil {
		t.Fatal(err)
	}
	l := ledgerOf(1, spend("a", "2026-11-05", 100000))
	ignoreAll(t, s, l, start(t, s, l, line("2026-11-05", "午餐", -100000)))
	start(t, s, l, line("2026-11-06", "轉帳 王○明", -7000))
	return s, dir
}

func bundleSealer(t *testing.T, s *Store) func(files map[string][]byte) []byte {
	t.Helper()
	salt := randomBytes(t, bundleSaltSize)
	aead, err := bundleAEAD("pw", salt)
	if err != nil {
		t.Fatal(err)
	}
	return func(files map[string][]byte) []byte { return sealBundle(t, s, aead, salt, files) }
}

func sealBundle(t *testing.T, s *Store, aead cipher.AEAD, salt []byte, files map[string][]byte) []byte {
	t.Helper()
	nonce := randomBytes(t, bundleNonceSize)
	header, err := json.Marshal(bundleHeader{Version: schemaVersion, Env: s.env, Salt: salt, Nonce: nonce})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := json.Marshal(bundleContent{Files: files})
	if err != nil {
		t.Fatal(err)
	}
	out := slices.Concat([]byte(bundleMagic), header, []byte("\n"))
	return aead.Seal(out, nonce, plain, out)
}

func TestRestoreValidatesEverythingBeforeTouchingLiveFiles(t *testing.T) {
	t.Parallel()
	source, _ := filledStore(t)
	files := map[string][]byte{}
	stored, err := source.files()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range stored.bundled {
		if files[name], err = source.read(name); err != nil {
			t.Fatal(err)
		}
	}
	history, session := accountFile(historyDir, bank.ID), accountFile(sessionsDir, bank.ID)
	target, dir := filledStore(t)
	if err := target.write(passwordsFile, []byte("sealed")); err != nil {
		t.Fatal(err)
	}
	draft, err := source.read(session)
	if err != nil {
		t.Fatal(err)
	}
	seal := bundleSealer(t, target)
	before := filesUnder(t, dir)
	swap := func(name, old, replacement string) func(map[string][]byte) {
		return func(m map[string][]byte) {
			if !bytes.Contains(m[name], []byte(old)) {
				t.Fatalf("%s 沒有 %q", name, old)
			}
			m[name] = bytes.Replace(m[name], []byte(old), []byte(replacement), 1)
		}
	}
	for name, edit := range map[string]func(map[string][]byte){
		"歷史不是 JSON": func(m map[string][]byte) { m[history] = []byte("{") },
		"歷史的原幣不完整":  swap(history, `"amount_milli": `, `"orig_currency": "JPY", "amount_milli": `),
		"帶了草稿":      func(m map[string][]byte) { m[session] = draft },
		"歷史的環境不同":   swap(history, `"env": "test"`, `"env": "prod"`),
		"歷史的帳戶不同":   swap(history, `"account_id": "bank"`, `"account_id": "cash"`),
		"歷史的指紋無效":   swap(history, `"fingerprint": "`, `"fingerprint": "x`),
		"暱稱是真實姓名":   swap(nicknamesFile, `"室友"`, `"王大明"`),
		"設定檔無效":     swap(profilesFile, `"format": "csv"`, `"format": "xls"`),
		"不認得的檔案":    func(m map[string][]byte) { m[passwordsFile] = []byte("x") },
		"跳出資料夾":     func(m map[string][]byte) { m["../prod/nicknames.json"] = m[nicknamesFile] },
	} {
		broken := maps.Clone(files)
		edit(broken)
		if err := target.ImportBundle(seal(broken), "pw", ImportOptions{Replace: true}); err == nil {
			t.Errorf("%s：沒有錯誤", name)
		}
		if after := filesUnder(t, dir); !maps.Equal(after, before) {
			t.Fatalf("%s：被拒絕的還原改了檔案", name)
		}
	}
	if err := target.ImportBundle(seal(files), "pw", ImportOptions{Replace: true}); err != nil {
		t.Fatal(err)
	}
	after := filesUnder(t, dir)
	if after["reconcile/test/"+passwordsFile] != "sealed" {
		t.Error("還原後密碼檔不見了")
	}
	if _, ok := after["reconcile/test/"+session]; ok || len(after) != len(before)-1 {
		t.Errorf("還原後的檔案 = %v", slices.Sorted(maps.Keys(after)))
	}
}

func TestInterruptedRestoreRecoversTheOldFiles(t *testing.T) {
	t.Parallel()
	s, dir := filledStore(t)
	before := filesUnder(t, dir)
	if err := os.Rename(s.dir, s.previous()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(s.staging(), 0o700); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(dir, EnvTest)
	if err != nil {
		t.Fatal(err)
	}
	if after := filesUnder(t, dir); !maps.Equal(after, before) {
		t.Errorf("中斷後重開的檔案 = %v", slices.Sorted(maps.Keys(after)))
	}
	if _, err := reopened.Session(bank.ID); err != nil {
		t.Error(err)
	}
}

func TestLinksInsideTheStoreAreRejected(t *testing.T) {
	t.Parallel()
	bundled, _ := filledStore(t)
	bundle, err := bundled.ExportBundle("pw")
	if err != nil {
		t.Fatal(err)
	}
	for name, at := range map[string]string{"草稿資料夾": "test/sessions", "環境資料夾": "test", "對帳資料夾": "", "設定檔": "test/" + profilesFile} {
		t.Run(name, func(t *testing.T) {
			s, dir := filledStore(t)
			outside := filepath.Join(t.TempDir(), "outside")
			path := filepath.Join(dir, "reconcile", filepath.FromSlash(at))
			if err := os.Rename(path, outside); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, path); err != nil {
				t.Skipf("這台電腦不能建立連結：%v", err)
			}
			info, err := os.Stat(outside)
			if err != nil {
				t.Fatal(err)
			}
			if info.IsDir() {
				if err := os.WriteFile(filepath.Join(outside, "marker"), []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := filesUnder(t, filepath.Dir(outside))
			if err := s.ImportBundle(bundle, "pw", ImportOptions{Replace: true}); !errors.Is(err, ErrUnsafePath) {
				t.Errorf("還原得到 %v，要 ErrUnsafePath", err)
			}
			if _, err := s.ExportBundle("pw"); !errors.Is(err, ErrUnsafePath) {
				t.Errorf("備份得到 %v，要 ErrUnsafePath", err)
			}
			if at != "test/"+profilesFile {
				if _, err := decide(s, ledgerOf(1, spend("a", "2026-11-05", 100000)), "line-001", ResolutionInput{Action: ActionIgnore}); !errors.Is(err, ErrUnsafePath) {
					t.Errorf("決定得到 %v，要 ErrUnsafePath", err)
				}
			} else if err := s.SaveProfile(csvProfile()); !errors.Is(err, ErrUnsafePath) {
				t.Errorf("保存設定檔得到 %v，要 ErrUnsafePath", err)
			}
			if after := filesUnder(t, filepath.Dir(outside)); !maps.Equal(after, before) {
				t.Error("連結外的檔案被改了")
			}
		})
	}
}

func TestARestoredDraftNeverReusesARevision(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	l := ledgerOf(1)
	first := start(t, s, l, line("2026-11-05", "晚餐", -90000))
	session := accountFile(sessionsDir, bank.ID)
	copied, err := s.read(session)
	if err != nil {
		t.Fatal(err)
	}
	added := resolved(t, s, l, "line-001", ResolutionInput{Action: ActionAddTx, NewTx: &NewTx{Kind: rules.KindExpense, SubcategoryID: "dinner"}})
	if changes, err := added.BuildCommitChanges(l, CommitOptions{Now: testNow, Nicknames: &nicknames}); err != nil || len(changes) != 1 {
		t.Fatalf("產生 %+v（%v），要 1 個變更", changes, err)
	}
	if err := s.write(session, copied); err != nil {
		t.Fatal(err)
	}
	stale := ResolutionInput{Action: ActionIgnore, ExpectedSessionID: added.SessionID, ExpectedRevisionID: added.RevisionID}
	if _, err := s.ResolveItem(l, "line-001", stale); !errors.Is(err, ErrSessionConflict) {
		t.Errorf("還原後送出舊決定得到 %v，要 ErrSessionConflict", err)
	}
	ignored, err := s.ResolveItem(l, "line-001", ResolutionInput{Action: ActionIgnore, ExpectedSessionID: first.SessionID, ExpectedRevisionID: first.RevisionID})
	if err != nil {
		t.Fatal(err)
	}
	if ignored.SessionID != added.SessionID || ignored.Revision != added.Revision || ignored.RevisionID == added.RevisionID {
		t.Fatalf("修訂版 = %d/%s 和 %d/%s", added.Revision, added.RevisionID, ignored.Revision, ignored.RevisionID)
	}
	forged := ignored
	forged.Items = added.Items
	for name, written := range map[string]Session{"還原前的草稿": added, "換掉決定的草稿": forged} {
		if err := s.CommitSession(written, testNow); !errors.Is(err, ErrSessionConflict) {
			t.Errorf("提交%s得到 %v，要 ErrSessionConflict", name, err)
		}
	}
	if h, err := s.History(bank.ID); err != nil || len(h.Entries) != 0 {
		t.Errorf("被拒絕的提交寫了歷史 %+v（%v）", h.Entries, err)
	}
	if err := commit(s); err != nil {
		t.Fatal(err)
	}
}

func TestAStaleDecisionCannotLandOnANewDraft(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	l := ledgerOf(1)
	old := start(t, s, l, line("2026-11-05", "晚餐", -90000))
	if err := s.AbortSession(bank.ID); err != nil {
		t.Fatal(err)
	}
	current := start(t, s, l, line("2026-11-20", "手續費", -5000))
	dinner := ResolutionInput{Action: ActionAddTx, NewTx: &NewTx{Kind: rules.KindExpense, SubcategoryID: "dinner", Item: "晚餐"}}
	for name, expected := range map[string][2]string{
		"沒有識別碼":   {"", ""},
		"沒有草稿識別碼": {"", current.RevisionID},
		"沒有修訂識別碼": {current.SessionID, ""},
		"舊草稿的識別碼": {old.SessionID, old.RevisionID},
		"草稿識別碼過期": {old.SessionID, current.RevisionID},
		"修訂識別碼過期": {current.SessionID, old.RevisionID},
	} {
		in := dinner
		in.ExpectedSessionID, in.ExpectedRevisionID = expected[0], expected[1]
		if _, err := s.ResolveItem(l, "line-001", in); !errors.Is(err, ErrSessionConflict) {
			t.Errorf("%s：得到 %v，要 ErrSessionConflict", name, err)
		}
	}
	if got, err := s.Session(bank.ID); err != nil || got.Items[0].Status != StatusPending {
		t.Errorf("新草稿 = %+v（%v），要維持待確認", got.Items, err)
	}
}

func interruptRestore(t *testing.T, s *Store) {
	t.Helper()
	if err := errors.Join(os.Rename(s.dir, s.previous()), os.MkdirAll(s.staging(), 0o700)); err != nil {
		t.Fatal(err)
	}
}

func TestAnOpenStoreRecoversBeforeItReadsAnything(t *testing.T) {
	t.Parallel()
	s, dir := filledStore(t)
	if err := s.AbortSession(bank.ID); err != nil {
		t.Fatal(err)
	}
	interruptRestore(t, s)
	got := start(t, s, ledgerOf(1), line("2026-11-06", "林範例 自行轉入", 7000))
	if got.Items[0].Line.Description != "本人 自行轉入" {
		t.Errorf("摘要 = %q，要換成本人", got.Items[0].Line.Description)
	}
	checkNoRealNames(t, dir)

	for name, read := range map[string]func() (int, error){
		"Nicknames": func() (int, error) { c, err := s.Nicknames(); return len(c.SelfNames), err },
		"Profiles":  func() (int, error) { p, err := s.Profiles(); return len(p), err },
		"Profile":   func() (int, error) { p, err := s.Profile("sample-csv"); return len(p.ID), err },
		"History":   func() (int, error) { h, err := s.History(bank.ID); return len(h.Entries), err },
		"Session":   func() (int, error) { d, err := s.Session(bank.ID); return len(d.Items), err },
	} {
		interruptRestore(t, s)
		if n, err := read(); err != nil || n == 0 {
			t.Errorf("還原中斷後 %s 讀到 %d 筆（%v）", name, n, err)
		}
		if err := os.RemoveAll(s.staging()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPasswordsBelongToOneAccount(t *testing.T) {
	t.Parallel()
	source, _ := openTestStore(t)
	moved := csvProfile()
	moved.AccountID = "other"
	if err := source.SaveProfile(moved); err != nil {
		t.Fatal(err)
	}
	bundle, err := source.ExportBundle("pw")
	if err != nil {
		t.Fatal(err)
	}
	s, _ := openTestStore(t)
	passwords, err := NewPasswordStore(s, xorSealer(0x5A))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(s.SaveProfile(csvProfile()), passwords.Set("sample-csv", bank.ID, "範例密碼")); err != nil {
		t.Fatal(err)
	}
	if err := s.ImportBundle(bundle, "pw", ImportOptions{Replace: true}); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := passwords.Get("sample-csv"); err == nil || ok || got != "" {
		t.Errorf("還原成別的付款帳戶後 Get() = %q %v %v，要錯誤", got, ok, err)
	}
	if got, err := passwords.List(); err != nil || !slices.Equal(got, []SavedPassword{{ProfileID: "sample-csv", AccountID: "other"}}) {
		t.Errorf("還原後的密碼清單 = %+v（%v），要無法使用", got, err)
	}
	stored := filesUnder(t, s.dir)[passwordsFile]
	if err := passwords.Set("sample-csv", bank.ID, "新密碼"); !errors.Is(err, ErrAccountMismatch) || filesUnder(t, s.dir)[passwordsFile] != stored {
		t.Errorf("付款帳戶不同時保存密碼得到 %v，要 ErrAccountMismatch 而且不改密碼檔", err)
	}
	if err := passwords.Set("sample-csv", "other", "新密碼"); err != nil {
		t.Fatal(err)
	}
	if got, err := passwords.List(); err != nil || !slices.Equal(got, []SavedPassword{{ProfileID: "sample-csv", AccountID: "other", Usable: true}}) {
		t.Errorf("重新保存後的密碼清單 = %+v（%v）", got, err)
	}
	if got, ok, err := passwords.Get("sample-csv"); err != nil || !ok || got != "新密碼" {
		t.Errorf("重新保存後 Get() = %q %v %v", got, ok, err)
	}
	if err := s.SaveProfile(csvProfile()); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := passwords.Get("sample-csv"); err != nil || ok {
		t.Errorf("設定檔換付款帳戶後 Get() = %q %v %v，要沒有密碼", got, ok, err)
	}
}

func TestAPasswordWithoutAProfileCanBeListedAndDeleted(t *testing.T) {
	t.Parallel()
	source, _ := openTestStore(t)
	if err := source.SaveNicknames(nicknames); err != nil {
		t.Fatal(err)
	}
	bundle, err := source.ExportBundle("pw")
	if err != nil {
		t.Fatal(err)
	}
	s, _ := openTestStore(t)
	passwords, err := NewPasswordStore(s, xorSealer(0x5A))
	if err != nil {
		t.Fatal(err)
	}
	unreadable, err := NewPasswordStore(s, xorSealer(0x33))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(s.SaveProfile(csvProfile()), passwords.Set("sample-csv", bank.ID, "範例密碼"), s.ImportBundle(bundle, "pw", ImportOptions{Replace: true})); err != nil {
		t.Fatal(err)
	}
	if got, err := passwords.List(); err != nil || !slices.Equal(got, []SavedPassword{{ProfileID: "sample-csv", AccountID: bank.ID}}) {
		t.Errorf("沒有設定檔的密碼清單 = %+v（%v）", got, err)
	}
	if got, err := unreadable.List(); err != nil || !slices.Equal(got, []SavedPassword{{ProfileID: "sample-csv"}}) {
		t.Errorf("解不開而且沒有設定檔的密碼清單 = %+v（%v）", got, err)
	}
	if err := unreadable.Delete("sample-csv"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.passwords(); err != nil || len(got) != 0 {
		t.Errorf("刪除後密碼檔還有 %d 個密碼（%v）", len(got), err)
	}
}

func TestADraftAloneBlocksARestoreWithoutReplace(t *testing.T) {
	t.Parallel()
	source, _ := filledStore(t)
	bundle, err := source.ExportBundle("pw")
	if err != nil {
		t.Fatal(err)
	}
	target, dir := openTestStore(t)
	start(t, target, ledgerOf(1), line("2026-11-07", "咖啡", -6000))
	before := filesUnder(t, dir)
	if err := target.ImportBundle(bundle, "pw", ImportOptions{}); !errors.Is(err, ErrStoreNotEmpty) {
		t.Errorf("只有草稿時得到 %v，要 ErrStoreNotEmpty", err)
	}
	if after := filesUnder(t, dir); !maps.Equal(after, before) {
		t.Error("被拒絕的還原改了檔案")
	}
}

func TestConcurrentNicknameChangesLoseNothing(t *testing.T) {
	t.Parallel()
	s, dir := openTestStore(t)
	doomed, err := s.UpsertNickname(NicknameRule{Nickname: "要刪除", Patterns: []string{"0000-000"}})
	if err != nil {
		t.Fatal(err)
	}
	const writers = 16
	errs := make([]error, writers+2)
	var wg sync.WaitGroup
	for i := range writers {
		wg.Go(func() {
			own, err := OpenStore(dir, EnvTest)
			if err == nil {
				_, err = own.UpsertNickname(NicknameRule{Nickname: fmt.Sprintf("對象 %d", i), Patterns: []string{fmt.Sprintf("0123-%03d", i)}})
			}
			errs[i] = err
		})
	}
	wg.Go(func() { _, errs[writers] = s.SetSelfNames([]string{"林範例"}) })
	wg.Go(func() { errs[writers+1] = s.DeleteNickname(doomed.ID) })
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	got, err := s.Nicknames()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, rule := range got.Counterparties {
		seen[rule.Nickname] = true
	}
	if len(got.Counterparties) != writers || len(seen) != writers || seen[doomed.Nickname] || !slices.Equal(got.SelfNames, []string{"林範例"}) {
		t.Errorf("同時寫入後 = %+v，要 %d 個對象暱稱和本人姓名", got, writers)
	}
}

func TestNicknameChangesKeepTheFileWhenTheyFail(t *testing.T) {
	t.Parallel()
	s, dir := openTestStore(t)
	rule, err := s.UpsertNickname(NicknameRule{Nickname: " 室友 ", Patterns: []string{"王○明"}})
	if err != nil || rule.ID == "" || rule.Nickname != "室友" {
		t.Fatalf("UpsertNickname() = %+v（%v）", rule, err)
	}
	before := filesUnder(t, dir)
	_, duplicate := s.UpsertNickname(NicknameRule{Nickname: "同事", Patterns: []string{"王○明"}})
	_, short := s.SetSelfNames([]string{"林"})
	for name, tc := range map[string][2]error{
		"比對文字重複":  {duplicate, ErrInvalidNickname},
		"本人姓名太短":  {short, ErrInvalidNickname},
		"沒有這個識別碼": {s.DeleteNickname("missing"), ErrNicknameNotFound},
	} {
		if !errors.Is(tc[0], tc[1]) {
			t.Errorf("%s得到 %v，要 %v", name, tc[0], tc[1])
		}
	}
	if after := filesUnder(t, dir); !maps.Equal(after, before) {
		t.Error("失敗的變更改了檔案")
	}
	rule.Nickname = "阿明"
	if _, err := s.UpsertNickname(rule); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Nicknames(); err != nil || len(got.Counterparties) != 1 || got.Counterparties[0].Nickname != "阿明" {
		t.Errorf("改名後 = %+v（%v）", got, err)
	}
}
