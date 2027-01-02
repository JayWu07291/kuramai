package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/internal/dpapi"
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/reconcile"
	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

const (
	pdfFixture         = "../../cliproto/testdata/synthetic-statement-aes256.pdf"
	pdfFixturePassword = "範例密碼"
	maskedName         = "王○明"
)

type boundSealer struct{ entropy string }

func (s boundSealer) tag(plain []byte) []byte {
	mac := hmac.New(sha256.New, []byte(s.entropy))
	mac.Write(plain)
	return mac.Sum(nil)
}

func flipped(in []byte) []byte {
	out := bytes.Clone(in)
	for i := range out {
		out[i] ^= 0xFF
	}
	return out
}

func (s boundSealer) Seal(plain []byte) ([]byte, error) {
	return append(s.tag(plain), flipped(plain)...), nil
}

func (s boundSealer) Open(sealed []byte) ([]byte, error) {
	plain := flipped(sealed[sha256.Size:])
	if !hmac.Equal(sealed[:sha256.Size], s.tag(plain)) {
		return nil, errors.New("entropy 不同")
	}
	return plain, nil
}

type brokenSealer struct{ boundSealer }

func (brokenSealer) Open([]byte) ([]byte, error) {
	return nil, fmt.Errorf("%w: %w", dpapi.ErrUnsealFailed, syscall.Errno(13))
}

func (h *cliHarness) watchDataDir(t *testing.T) func() {
	t.Helper()
	long := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(h.dir, long, long); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		info, err := os.Stat(h.dir)
		if err != nil || !info.ModTime().Equal(long) {
			t.Errorf("資料目錄裡建立過暫存項目：%v（%v）", info.ModTime(), err)
		}
	}
}

func newReconcileHarness(t *testing.T) *writeHarness {
	t.Helper()
	h := newWriteHarness(t)
	h.sealer = boundSealer{"a"}
	h.rates = rateFunc(fixedRate)
	h.commit(t, "test",
		saveCash(),
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "bank", Name: "範例銀行", Kind: rules.AccountBank, Currency: "TWD", Icon: "landmark"}},
		rules.NewTransaction{TxID: rules.OpeningTxID("bank"), CreatedAt: h.now, Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "bank", Amount: 10000000}},
		rules.NewTransaction{TxID: rules.OpeningTxID("cash"), CreatedAt: h.now, Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "cash"}},
	)
	h.addTx(t, "market", "2026-11-05", "TWD", 180000)
	h.addTx(t, "abroad", "2026-11-06", "JPY", 1000000)
	return h
}

func (h *writeHarness) addTx(t *testing.T, id, date, currency string, amount int64) {
	t.Helper()
	_, err := h.client(t).TxAdd(context.Background(), cliproto.TxAddRequest{ID: &id, TxInput: cliproto.TxInput{
		Kind: cliproto.TxKindExpense, Date: date, Item: "午餐", SubcategoryID: "lunch", AccountID: "bank", PaymentMethod: "card", Currency: &currency, AmountMilli: &amount,
	}}, cliproto.RatedWriteOptions{})
	if err != nil {
		t.Fatal(err)
	}
}

type statementJSON struct {
	SchemaVersion      int             `json:"schema_version"`
	AccountID          string          `json:"account_id"`
	EndingDate         string          `json:"ending_date,omitempty"`
	EndingBalanceMilli *int64          `json:"ending_balance_milli,omitempty"`
	Lines              []statementItem `json:"lines"`
}

type statementItem struct {
	Date            string `json:"date"`
	Description     string `json:"description"`
	AmountMilli     int64  `json:"amount_milli"`
	ExternalID      string `json:"external_id,omitempty"`
	OrigCurrency    string `json:"orig_currency,omitempty"`
	OrigAmountMilli *int64 `json:"orig_amount_milli,omitempty"`
}

func statementOf(t *testing.T, ending *int64, lines ...statementItem) string {
	t.Helper()
	s := statementJSON{SchemaVersion: 1, AccountID: "bank", EndingBalanceMilli: ending, Lines: lines}
	if ending != nil {
		s.EndingDate = "2026-11-30"
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return writeTempFile(t, "statement.json", raw)
}

func (h *writeHarness) start(t *testing.T, file string) cliproto.ReconcileSessionResult {
	t.Helper()
	res, err := h.client(t).ReconcileStart(context.Background(), cliproto.ReconcileStartRequest{AccountID: "bank", File: file})
	if err != nil {
		t.Fatal(err)
	}
	return res.Data
}

func decisions(s cliproto.ReconcileSessionResult, resolutions ...cliproto.ReconcileResolution) cliproto.ReconcileResolveRequest {
	return cliproto.ReconcileResolveRequest{AccountID: s.AccountID, SessionID: s.SessionID, RevisionID: s.RevisionID, Resolutions: resolutions}
}

func (h *writeHarness) resolve(t *testing.T, s cliproto.ReconcileSessionResult, resolutions ...cliproto.ReconcileResolution) cliproto.ReconcileSessionResult {
	t.Helper()
	res, err := h.client(t).ReconcileResolve(context.Background(), decisions(s, resolutions...))
	if err != nil || res.Outcome != cliproto.OutcomeOK {
		t.Fatalf("ReconcileResolve() = %+v（%v）", res, err)
	}
	return res.Data
}

func (h *writeHarness) storedTx(t *testing.T, id string) cliproto.Transaction {
	t.Helper()
	res, err := h.client(t).TxGet(context.Background(), cliproto.TxGetRequest{ID: id})
	if err != nil {
		t.Fatal(err)
	}
	return *res.Data.Transaction
}

func backfillLunch(item, note string) cliproto.ReconcileResolution {
	return cliproto.ReconcileResolution{ItemID: item, Action: cliproto.ReconcileActionBackfill, NewTx: &cliproto.ReconcileNewTx{
		Kind: cliproto.TxKindExpense, Item: "聚餐", Note: note, SubcategoryID: "lunch", PaymentMethod: "remit",
	}}
}

func settle(item, txID string) cliproto.ReconcileResolution {
	return cliproto.ReconcileResolution{ItemID: item, Action: cliproto.ReconcileActionSettleFX, TxID: txID}
}

func pdfProfile() cliproto.StatementProfile {
	return cliproto.StatementProfile{
		ID: "sample-pdf", Name: "範例銀行", Format: "pdf", AccountID: "bank", DateFormat: "yyy/mm/dd",
		Columns:            cliproto.StatementColumns{Date: "交易日期", Description: "摘要", Debit: "支出金額", Credit: "存入金額", Balance: "餘額", Note: "附註"},
		EndingBalanceRegex: `期末餘額：(?P<date>[\d/]+) (?P<balance>[\d,]+) 元`,
	}
}

func (h *writeHarness) saveProfile(t *testing.T, p cliproto.StatementProfile) {
	t.Helper()
	if _, err := h.client(t).ReconcileProfileSet(context.Background(), p); err != nil {
		t.Fatal(err)
	}
}

func (h *writeHarness) nameRoommate(t *testing.T) cliproto.NicknameRule {
	t.Helper()
	res, err := h.client(t).ReconcileNicknameSet(context.Background(), cliproto.NicknameSetRequest{NicknameRule: cliproto.NicknameRule{Nickname: "室友", Patterns: []string{maskedName}}})
	if err != nil || res.Data.Nickname == nil || res.Data.Nickname.ID == "" {
		t.Fatalf("ReconcileNicknameSet() = %+v（%v）", res, err)
	}
	return *res.Data.Nickname
}

func (h *cliHarness) localFiles(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(h.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(path, ".lock") || strings.Contains(filepath.Base(path), ".db") {
			return err
		}
		raw, err := os.ReadFile(path)
		rel, _ := filepath.Rel(h.dir, path)
		out[filepath.ToSlash(rel)] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func schemaObjects(t *testing.T, path string) (userVersion int64, objects []string) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	v, err := db.Query(ctx, "PRAGMA user_version")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(ctx, "SELECT type || ' ' || name || ' ' || COALESCE(sql, '') FROM sqlite_master ORDER BY 1")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows.Values {
		objects = append(objects, row[0].(string))
	}
	return v.Values[0][0].(int64), objects
}

func assertReplays(t *testing.T, path string) {
	t.Helper()
	ctx := context.Background()
	s := openTestStore(t, path)
	defer func() { _ = s.Close() }()
	set, err := s.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	txs, stamp, err := s.ReadFilteredTransactions(ctx, view.TxFilter{IncludeOpening: true, Limit: ledger.NoLimit})
	if err != nil {
		t.Fatal(err)
	}
	rows := make([]rules.TransactionRow, len(txs))
	for i, tx := range txs {
		rows[i] = tx.Row
	}
	replayed, err := rules.Replay(stamp.Version, set, rows)
	if err != nil {
		t.Fatal(err)
	}
	if d := rules.Diff(rules.NewLedger(stamp.Version, set).WithTransactions(rows...), replayed); len(rows) == 0 || len(d) != 0 {
		t.Errorf("%d 筆交易重放後不同：%v", len(rows), d)
	}
}

func TestReconciledSnapshotOnR2NeverContainsTheRealName(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newReconcileHarness(t)
	h.pair(t)
	c := h.client(t)
	h.saveProfile(t, pdfProfile())
	request := func(password string) cliproto.ReconcileStartRequest {
		return cliproto.ReconcileStartRequest{AccountID: "bank", File: pdfFixture, Format: "pdf", ProfileID: "sample-pdf", StatementPassword: cliproto.StatementPassword{Password: password}}
	}
	_, err := c.ReconcileStart(ctx, request(""))
	h.wantCommandError(t, err, "PDF_PASSWORD_REQUIRED", 1)
	_, err = c.ReconcileStart(ctx, request("錯誤密碼"))
	h.wantCommandError(t, err, "PDF_WRONG_PASSWORD", 1)
	_, err = c.ReconcileStart(ctx, request(pdfFixturePassword))
	if d := h.wantCommandError(t, err, "UNMAPPED_COUNTERPARTY", 2); d == nil || d.UnmappedCount != 1 || d.UnmappedNames != nil || strings.Contains(err.Error(), maskedName) {
		t.Fatalf("未對映的對象 = %+v（%v）", d, err)
	}
	for name, content := range h.localFiles(t) {
		if strings.Contains(content, maskedName) {
			t.Errorf("對帳失敗後 %s 留下真實姓名", name)
		}
	}
	h.nameRoommate(t)
	started, err := c.ReconcileStart(ctx, request(pdfFixturePassword+"\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	s := started.Data
	if want := (cliproto.ReconcileCounts{Total: 3, MatchedAuto: 1, Pending: 2}); s.Counts != want || *s.EndingBalanceMilli != 9105000 || *s.EndingDate != "2026-11-30" || *s.ProfileID != "sample-pdf" {
		t.Fatalf("對帳草稿 = %+v", s)
	}
	if want := (cliproto.StatementSummary{LineCount: 3, FirstDate: new("2026-11-05"), LastDate: new("2026-11-08"), OutflowMilli: 895000}); !reflect.DeepEqual(s.StatementSummary, want) {
		t.Errorf("摘要 = %+v，要 %+v", s.StatementSummary, want)
	}
	if line := s.Items[2].Line; line.CounterpartyNickname == nil || *line.CounterpartyNickname != "室友" || line.Description != "跨行轉帳 室友" {
		t.Errorf("假名化的明細 = %+v", line)
	}
	before := h.storedTx(t, "abroad")
	s = h.resolve(t, s, settle("line-002", "abroad"), backfillLunch("line-003", "和"+maskedName+"吃飯"))
	version := h.storedVersion(t)

	committed, err := c.ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank", ExpectedSessionID: s.SessionID, ExpectedRevisionID: s.RevisionID, Sync: true})
	if err != nil || committed.Outcome != cliproto.OutcomeOK || !committed.Data.SessionClosed || committed.Data.BalanceMismatch != nil || committed.Data.LedgerVersion != version+1 || len(committed.Data.ChangedTransactionIDs) != 2 {
		t.Fatalf("ReconcileCommit() = %+v（%v）", committed, err)
	}
	if want := (cliproto.SyncResult{Uploaded: true, Seq: 1}); *committed.Sync != want || len(h.srv.Keys()) != 1 {
		t.Fatalf("sync = %+v，雲端 %v", committed.Sync, h.srv.Keys())
	}

	creds := h.loadCreds(t)
	obj, _ := h.srv.Get(h.srv.Keys()[0])
	raw, _, err := kuramaisync.OpenSnapshot(obj.Body, map[string][]byte{creds.KeyID: creds.Key})
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(raw, []byte(maskedName)); n != 0 {
		t.Errorf("解密後的快照出現 %d 次真實姓名", n)
	}
	if !bytes.Contains(raw, []byte("和室友吃飯")) {
		t.Error("解密後的快照沒有補記交易的對象暱稱")
	}
	snapshot := writeTempFile(t, "snapshot.db", raw)
	fresh := filepath.Join(t.TempDir(), "fresh.db")
	if err := openTestStore(t, fresh).Close(); err != nil {
		t.Fatal(err)
	}
	userVersion, objects := schemaObjects(t, snapshot)
	if _, want := schemaObjects(t, fresh); userVersion != 1 || len(want) == 0 || !slices.Equal(objects, want) {
		t.Errorf("快照的 user_version = %d，結構 = %v，要 %v", userVersion, objects, want)
	}
	assertReplays(t, snapshot)
	restored := openTestStore(t, snapshot)
	defer func() { _ = restored.Close() }()
	settled, err := restored.Transaction(ctx, "abroad")
	if err != nil || settled.Row.IsEstimate || settled.Row.PendingFill || settled.Row.AccountDelta != -215000 || settled.Row.SubcatAmount != 215000 {
		t.Errorf("快照裡核銷的交易 = %+v（%v）", settled.Row, err)
	}
	if r := settled.Row; r.OrigCurrency != "JPY" || r.OrigAmount != 1000000 || r.MarketRate == nil || float64(*r.MarketRate) != 0.21 || before.SubcatAmountMilli != 210000 || !before.IsEstimate {
		t.Errorf("核銷前 %+v，核銷後 %+v", before, r)
	}
	for name, content := range h.localFiles(t) {
		if name != "reconcile/test/nicknames.json" && strings.Contains(content, maskedName) {
			t.Errorf("本機檔案 %s 含有真實姓名", name)
		}
	}
	_, err = c.ReconcileShow(ctx, cliproto.ReconcileShowRequest{AccountID: "bank"})
	h.wantCommandError(t, err, "NOT_FOUND", 1)
}

func TestNamesAfterATransferWordNeverReachTheLedgerOrR2(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for text, names := range map[string][]string{
		"轉給 陳小華":     {"陳小華"},
		"轉給 陳•華":     {"陳•華"},
		"付給 付小華":     {"付小華"},
		"付給 付小華、陳小華": {"付小華", "陳小華"},
		"來自 行小華":     {"行小華"},
		"轉帳給王•小明":    {"王•小", "王•小明"},
		"收款王•小明":     {"王•小"},
	} {
		t.Run(text, func(t *testing.T) {
			h := newReconcileHarness(t)
			h.pair(t)
			leaked := func(content string) bool {
				return slices.ContainsFunc(names, func(name string) bool { return strings.Contains(content, name) })
			}
			wantBlocked := func(where string, err error) {
				t.Helper()
				d := h.wantCommandError(t, err, "UNMAPPED_COUNTERPARTY", 2)
				if d == nil || d.UnmappedCount != len(names) || d.UnmappedNames != nil {
					t.Errorf("%s的 details = %+v，要只有人數 %d", where, d, len(names))
				}
				for file, content := range h.localFiles(t) {
					if leaked(content) {
						t.Errorf("%s被擋下後 %s 留下姓名", where, file)
					}
				}
			}
			_, err := h.client(t).ReconcileStart(ctx, cliproto.ReconcileStartRequest{AccountID: "bank", File: statementOf(t, nil, statementItem{Date: "2026-11-08", Description: text, AmountMilli: -500000})})
			wantBlocked("摘要", err)

			s := h.start(t, statementOf(t, nil, statementItem{Date: "2026-11-08", Description: "跨行轉帳", AmountMilli: -500000}))
			_, err = h.client(t).ReconcileResolve(ctx, decisions(s, backfillLunch("line-001", text)))
			wantBlocked("補記的備註", err)

			h.resolve(t, s, backfillLunch("line-001", ""))
			if _, err := h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank", Sync: true}); err != nil {
				t.Fatal(err)
			}
			raw := h.decryptedSnapshot(t)
			if leaked(string(raw)) || !bytes.Contains(raw, []byte("聚餐")) {
				t.Error("解密後的快照含有姓名，或沒有補記的交易")
			}
		})
	}
}

func TestBankWordsAndStoreNamesAreNotTreatedAsPeople(t *testing.T) {
	t.Parallel()
	h := newReconcileHarness(t)
	for _, text := range []string{"支付給付款項", "代收自來水費", "代收自動扣繳", "往來自行轉帳", "星巴克・台北店", "全家・便利超商"} {
		s := h.start(t, statementOf(t, nil, statementItem{Date: "2026-11-08", Description: text, AmountMilli: -500000}))
		if got := s.Items[0].Line.Description; got != text {
			t.Errorf("摘要 = %q，要 %q", got, text)
		}
		h.resolve(t, s, backfillLunch("line-001", text))
		if _, err := h.client(t).ReconcileAbort(context.Background(), cliproto.ReconcileAbortRequest{AccountID: "bank"}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUnmappedNamesAppearOnlyWhenAskedFor(t *testing.T) {
	t.Parallel()
	h := newReconcileHarness(t)
	file := statementOf(t, nil, statementItem{Date: "2026-11-08", Description: "轉帳 " + maskedName, AmountMilli: -500000})
	args := []string{"reconcile", "start", "--env", "test", "--account", "bank", "--file", file}
	code, out, errOut := h.run(args...)
	if code != 2 || out != "" || strings.Contains(errOut, maskedName) || !strings.Contains(errOut, "（1 個）") || !strings.Contains(errOut, "--show-unmapped") || !strings.Contains(errOut, "reconcile nickname set --env test") {
		t.Errorf("預設 = %d %q %q", code, out, errOut)
	}
	code, out, errOut = h.run(append(args, "--json")...)
	if env := mustEnvelope(t, code, out, errOut); code != 2 || strings.Contains(out, maskedName) || env.Error.Details == nil || env.Error.Details.UnmappedCount != 1 {
		t.Errorf("預設的封套 = %d %s", code, out)
	}
	args = append(args, "--show-unmapped")
	code, out, errOut = h.run(args...)
	if code != 2 || out != "" || !strings.Contains(errOut, "還沒有對象暱稱："+maskedName) {
		t.Errorf("--show-unmapped = %d %q %q", code, out, errOut)
	}
	code, out, errOut = h.run(append(args, "--json")...)
	if env := mustEnvelope(t, code, out, errOut); code != 2 || !slices.Equal(env.Error.Details.UnmappedNames, []string{maskedName}) || strings.Contains(env.Error.Message, maskedName) {
		t.Errorf("--show-unmapped 的封套 = %d %s", code, out)
	}
}

func TestShowAndSettingsNeverOpenTheLedger(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newWriteHarness(t)
	h.sealer = boundSealer{"a"}
	c := h.client(t)
	_, err := c.ReconcileShow(ctx, cliproto.ReconcileShowRequest{AccountID: "bank"})
	h.wantCommandError(t, err, "NOT_FOUND", 1)
	_, err = c.ReconcileAbort(ctx, cliproto.ReconcileAbortRequest{AccountID: "bank"})
	h.wantCommandError(t, err, "NOT_FOUND", 1)
	_, err = c.ReconcileRefresh(ctx, cliproto.ReconcileRefreshRequest{AccountID: "bank", Sync: true})
	h.wantCommandError(t, err, "NOT_FOUND", 1)
	_, err = c.ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank", Sync: true})
	h.wantCommandError(t, err, "NOT_FOUND", 1)
	h.nameRoommate(t)
	h.saveProfile(t, pdfProfile())
	untouched := h.watchDataDir(t)
	tested, err := c.ReconcileProfileTest(ctx, cliproto.ProfileTestRequest{ProfileID: "sample-pdf", File: pdfFixture, StatementPassword: cliproto.StatementPassword{Password: pdfFixturePassword}})
	if err != nil || len(tested.Data.Lines) != 3 || len(tested.Data.UnmappedNames) != 0 || tested.Data.StatementSummary.OutflowMilli != 895000 || *tested.Data.EndingBalanceMilli != 9105000 {
		t.Errorf("ReconcileProfileTest() = %+v（%v）", tested, err)
	}
	untouched()
	requireNoLedger(t, h.cliHarness)
	h.wantNoCloudRequests(t)
}

func TestStaleOrMissingRevisionsCannotResolve(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newReconcileHarness(t)
	s := h.start(t, statementOf(t, nil,
		statementItem{Date: "2026-11-08", Description: "咖啡", AmountMilli: -60000}, statementItem{Date: "2026-11-09", Description: "點心", AmountMilli: -40000}))
	ignore := cliproto.ReconcileResolution{ItemID: "line-001", Action: cliproto.ReconcileActionIgnore}
	next := h.resolve(t, s, ignore)
	if next.RevisionID == s.RevisionID || next.SessionID != s.SessionID || next.Counts.Ignored != 1 {
		t.Fatalf("決定後 = %+v", next)
	}
	for name, edit := range map[string]func(*cliproto.ReconcileResolveRequest){
		"沒有 session_id":  func(r *cliproto.ReconcileResolveRequest) { r.SessionID = "" },
		"沒有 revision_id": func(r *cliproto.ReconcileResolveRequest) { r.RevisionID = "" },
		"別的 session_id":  func(r *cliproto.ReconcileResolveRequest) { r.SessionID = "other" },
		"舊的 revision_id": func(r *cliproto.ReconcileResolveRequest) { r.RevisionID = s.RevisionID },
	} {
		req := decisions(next, ignore)
		edit(&req)
		_, err := h.client(t).ReconcileResolve(ctx, req)
		if h.wantCommandError(t, err, "SESSION_CONFLICT", 1); t.Failed() {
			t.Fatalf("%s 沒有被拒絕", name)
		}
	}
	for _, req := range []cliproto.ReconcileCommitRequest{{AccountID: "bank", ExpectedSessionID: "other"}, {AccountID: "bank", ExpectedRevisionID: s.RevisionID}} {
		_, err := h.client(t).ReconcileCommit(ctx, req)
		h.wantCommandError(t, err, "SESSION_CONFLICT", 1)
	}
	_, err := h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank"})
	h.wantCommandError(t, err, "PENDING_ITEMS", 1)
	_, err = h.client(t).ReconcileStart(ctx, cliproto.ReconcileStartRequest{AccountID: "bank", File: "missing.json"})
	h.wantCommandError(t, err, "SESSION_EXISTS", 1)
	if shown, err := h.client(t).ReconcileShow(ctx, cliproto.ReconcileShowRequest{AccountID: "bank"}); err != nil || !reflect.DeepEqual(shown.Data, next) {
		t.Errorf("ReconcileShow() = %+v（%v），要 %+v", shown.Data, err, next)
	}
	if _, err := h.client(t).ReconcileAbort(ctx, cliproto.ReconcileAbortRequest{AccountID: "bank"}); err != nil {
		t.Fatal(err)
	}
	_, err = h.client(t).ReconcileShow(ctx, cliproto.ReconcileShowRequest{AccountID: "bank"})
	h.wantCommandError(t, err, "NOT_FOUND", 1)
}

func TestResolveRejectsBadDecisions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newReconcileHarness(t)
	h.commit(t, "test", rules.SaveSubcategory{Subcategory: rules.Subcategory{ID: "old", CategoryID: "food", Kind: rules.KindExpense, Name: "舊的", Icon: "coffee", Swatch: 1, Archived: true}})
	s := h.start(t, statementOf(t, nil, statementItem{Date: "2026-11-06", Description: "國外刷卡", AmountMilli: -215000}, statementItem{Date: "2026-11-09", Description: "點心", AmountMilli: -40000}))
	backfill := func(edit func(*cliproto.ReconcileNewTx)) cliproto.ReconcileResolution {
		r := backfillLunch("line-002", "")
		edit(r.NewTx)
		return r
	}
	for name, tc := range map[string]struct {
		decision cliproto.ReconcileResolution
		code     cliproto.Code
		exit     int
	}{
		"clear 不支援":  {cliproto.ReconcileResolution{ItemID: "line-001", Action: "clear"}, "USAGE_ERROR", 2},
		"沒有 tx_id":   {settle("line-001", ""), "USAGE_ERROR", 2},
		"沒有 new_tx":  {cliproto.ReconcileResolution{ItemID: "line-001", Action: "backfill"}, "USAGE_ERROR", 2},
		"忽略卻帶 tx_id": {cliproto.ReconcileResolution{ItemID: "line-001", Action: "ignore", TxID: "abroad"}, "USAGE_ERROR", 2},
		"沒有這筆明細":     {settle("line-009", "abroad"), "NOT_FOUND", 1},
		"估算金額不能配對":   {cliproto.ReconcileResolution{ItemID: "line-001", Action: "match", TxID: "abroad"}, "INVALID_RESOLUTION", 2},
		"沒有這個子類別":    {backfill(func(n *cliproto.ReconcileNewTx) { n.SubcategoryID = "nope" }), "INVALID_SUBCATEGORY", 2},
		"封存的子類別":     {backfill(func(n *cliproto.ReconcileNewTx) { n.SubcategoryID = "old" }), "INVALID_SUBCATEGORY", 2},
		"系統子類別":      {backfill(func(n *cliproto.ReconcileNewTx) { n.SubcategoryID = rules.FxGainLossID }), "SYSTEM_SUBCATEGORY", 2},
		"沒有對映的備註":    {backfill(func(n *cliproto.ReconcileNewTx) { n.Note = "請" + maskedName }), "UNMAPPED_COUNTERPARTY", 2},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := h.client(t).ReconcileResolve(ctx, decisions(s, tc.decision))
			h.wantCommandError(t, err, tc.code, tc.exit)
		})
	}
	if _, err := h.client(t).ReconcileResolve(ctx, decisions(s)); err == nil {
		t.Error("沒有決定時沒有錯誤")
	}

	res, err := h.client(t).ReconcileResolve(ctx, decisions(s, settle("line-001", "abroad"), cliproto.ReconcileResolution{ItemID: "line-002", Action: "match", TxID: "market"}))
	if err != nil || res.Outcome != cliproto.OutcomePartial || res.Error.Code != "INVALID_RESOLUTION" || !strings.Contains(res.Error.Message, "前 1 個決定已經存好") {
		t.Fatalf("第 2 個決定失敗 = %+v（%v）", res, err)
	}
	if res.Data.RevisionID == s.RevisionID || res.Data.Counts.Resolved != 1 || res.Data.Counts.Pending != 1 {
		t.Errorf("部分完成的草稿 = %+v", res.Data)
	}
	h.resolve(t, res.Data, backfillLunch("line-002", ""))
}

func TestCommitNeedsARefreshAfterTheLedgerChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newReconcileHarness(t)
	h.addTx(t, "typo", "2026-11-09", "TWD", 90000)
	s := h.start(t, statementOf(t, new(int64(9510000)),
		statementItem{Date: "2026-11-05", Description: "超市", AmountMilli: -180000},
		statementItem{Date: "2026-11-06", Description: "國外刷卡", AmountMilli: -215000},
		statementItem{Date: "2026-11-09", Description: "晚餐", AmountMilli: -95000},
	))
	s = h.resolve(t, s, settle("line-002", "abroad"), cliproto.ReconcileResolution{ItemID: "line-003", Action: "adjust_amount", TxID: "typo"})
	edited := cliproto.TxEditRequest{ID: "typo", TxInput: cliproto.TxInput{
		Kind: "expense", Date: "2026-11-09", Item: "晚餐", SubcategoryID: "dinner", AccountID: "bank", PaymentMethod: "card", AmountMilli: new(int64(92000)),
	}}
	if _, err := h.client(t).TxEdit(ctx, edited, cliproto.RatedWriteOptions{}); err != nil {
		t.Fatal(err)
	}
	version := h.storedVersion(t)
	_, err := h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank"})
	h.wantCommandError(t, err, "VERSION_CONFLICT", 1)
	if !strings.Contains(err.Error(), "kuramai reconcile refresh --env test --account bank") {
		t.Errorf("錯誤沒有說明怎麼重新比對：%v", err)
	}
	_, err = h.client(t).ReconcileResolve(ctx, decisions(s, settle("line-002", "abroad")))
	h.wantCommandError(t, err, "VERSION_CONFLICT", 1)

	refreshed, err := h.client(t).ReconcileRefresh(ctx, cliproto.ReconcileRefreshRequest{AccountID: "bank"})
	if err != nil {
		t.Fatal(err)
	}
	r := refreshed.Data
	if r.LedgerVersion != version || r.Counts.Invalidated != 1 || r.Items[1].Status != "resolved" || !r.Items[2].Invalidated || r.Items[2].Status != "pending" || r.Items[0].Status != "matched_auto" {
		t.Fatalf("重新比對後 = %+v", r)
	}
	h.resolve(t, r, cliproto.ReconcileResolution{ItemID: "line-003", Action: "adjust_amount", TxID: "typo"})
	committed, err := h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank"})
	if err != nil || committed.Sync != nil || committed.Data.LedgerVersion != version+1 {
		t.Fatalf("ReconcileCommit() = %+v（%v）", committed, err)
	}
	if tx := h.storedTx(t, "typo"); tx.SubcatAmountMilli != 95000 {
		t.Errorf("金額修正後 = %+v", tx)
	}
	assertReplays(t, filepath.Join(h.dir, "test.db"))
}

func TestBalanceMismatchBlocksTheCommitUnlessAllowedOrFixed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	lines := []statementItem{{Date: "2026-11-05", Description: "超市", AmountMilli: -180000}, {Date: "2026-11-06", Description: "國外刷卡", AmountMilli: -215000}, {Date: "2026-11-12", Description: "手續費", AmountMilli: -9000}}
	mismatched := func(t *testing.T) (*writeHarness, cliproto.ReconcileSessionResult, int64) {
		h := newReconcileHarness(t)
		s := h.start(t, statementOf(t, new(int64(9596000)), lines...))
		s = h.resolve(t, s, settle("line-002", "abroad"), cliproto.ReconcileResolution{ItemID: "line-003", Action: "ignore"})
		version := h.storedVersion(t)
		_, err := h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank"})
		want := &cliproto.BalanceMismatch{EndingDate: "2026-11-30", ExpectedMilli: 9596000, ComputedMilli: 9605000, DeltaMilli: -9000}
		if d := h.wantCommandError(t, err, "BALANCE_MISMATCH", 1); d == nil || !reflect.DeepEqual(d.BalanceMismatch, want) {
			t.Fatalf("details = %+v，要 %+v", d, want)
		}
		if h.storedVersion(t) != version || !h.storedTx(t, "abroad").IsEstimate {
			t.Error("餘額斷言不符時寫入了帳本")
		}
		return h, s, version
	}
	t.Run("覆寫", func(t *testing.T) {
		h, _, version := mismatched(t)
		res, err := h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank", AllowBalanceMismatch: true})
		if err != nil || res.Data.LedgerVersion != version+1 || res.Data.BalanceMismatch == nil || res.Data.BalanceMismatch.DeltaMilli != -9000 {
			t.Errorf("ReconcileCommit() = %+v（%v）", res, err)
		}
	})
	t.Run("補記", func(t *testing.T) {
		h, s, version := mismatched(t)
		h.resolve(t, s, backfillLunch("line-003", ""))
		res, err := h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank"})
		if err != nil || res.Data.LedgerVersion != version+1 || res.Data.BalanceMismatch != nil {
			t.Errorf("ReconcileCommit() = %+v（%v）", res, err)
		}
	})
}

func TestOverlappingStatementsImportEachLineOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newReconcileHarness(t)
	market := statementItem{Date: "2026-11-05", Description: "超市", AmountMilli: -180000, ExternalID: "T1"}
	coffee := statementItem{Date: "2026-11-08", Description: "咖啡", AmountMilli: -60000}
	h.resolve(t, h.start(t, statementOf(t, nil, market, coffee)), backfillLunch("line-002", ""))
	if _, err := h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank"}); err != nil {
		t.Fatal(err)
	}
	version, count := h.storedVersion(t), liveTxCount(t, h.cliHarness)
	s := h.start(t, statementOf(t, nil, market, coffee))
	if want := (cliproto.ReconcileCounts{AlreadyCommitted: 2}); s.Counts != want || s.StatementSummary.FirstDate != nil {
		t.Errorf("重複匯入 = %+v", s)
	}
	res, err := h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank"})
	if err != nil || res.Data.LedgerVersion != version || h.storedVersion(t) != version || liveTxCount(t, h.cliHarness) != count {
		t.Errorf("重複提交 = %+v（%v）", res, err)
	}
	changed := market
	changed.AmountMilli = -181000
	_, err = h.client(t).ReconcileStart(ctx, cliproto.ReconcileStartRequest{AccountID: "bank", File: statementOf(t, nil, changed)})
	h.wantCommandError(t, err, "EXTERNAL_ID_CONFLICT", 1)
}

func TestTheAccountSeesOpeningCountsAndTransfers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newReconcileHarness(t)
	h.commit(t, "test",
		rules.NewTransaction{TxID: "atm", CreatedAt: h.now, Entry: rules.Transfer{Date: "2026-11-07", FromAccountID: "bank", ToAccountID: "cash", Amount: 1000000}},
		rules.NewTransaction{TxID: "count", CreatedAt: h.now, Entry: rules.CashCount{Date: "2026-11-09", PaymentAccountID: "bank", ActualAmount: 8000000}},
	)
	s := h.start(t, statementOf(t, new(int64(8500000)),
		statementItem{Date: "2026-11-07", Description: "ATM", AmountMilli: -1000000}, statementItem{Date: "2026-11-12", Description: "存入現金", AmountMilli: 500000}))
	if s.Items[0].Status != "matched_auto" || s.Items[0].Resolution.TxID != "atm" {
		t.Errorf("轉帳明細 = %+v", s.Items[0])
	}
	h.resolve(t, s, cliproto.ReconcileResolution{ItemID: "line-002", Action: "backfill", NewTx: &cliproto.ReconcileNewTx{Kind: "transfer", Item: "存現金", OtherAccountID: "cash"}})
	res, err := h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank"})
	if err != nil || res.Data.BalanceMismatch != nil || len(res.Data.ChangedTransactionIDs) != 1 {
		t.Fatalf("ReconcileCommit() = %+v（%v）", res, err)
	}
	if tx := h.storedTx(t, res.Data.ChangedTransactionIDs[0]); tx.Account.ID != "cash" || tx.ToAccount == nil || tx.ToAccount.ID != "bank" {
		t.Errorf("補記的轉帳 = %+v", tx)
	}
}

func readyToCommit(t *testing.T) *writeHarness {
	t.Helper()
	h := newReconcileHarness(t)
	h.pair(t)
	s := h.start(t, statementOf(t, nil, statementItem{Date: "2026-11-06", Description: "國外刷卡", AmountMilli: -215000}, statementItem{Date: "2026-11-08", Description: "咖啡", AmountMilli: -60000}))
	unnamed := backfillLunch("line-002", "")
	unnamed.NewTx.Item = " "
	if got := h.resolve(t, s, settle("line-001", "abroad"), unnamed).Items[1].Resolution; got.NewTx.Item != "午餐" || got.BackfillTxID == "" || got.TxID != "" {
		t.Fatalf("沒有填品項的補記 = %+v", got)
	}
	return h
}

func TestCommitIsPartialWhenTheSessionCannotBeClosed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, sync := range map[string]bool{"只寫本機": false, "同步": true} {
		t.Run(name, func(t *testing.T) {
			h := readyToCommit(t)
			version, count := h.storedVersion(t), liveTxCount(t, h.cliHarness)
			blocker := filepath.Join(h.dir, "reconcile", "test", "history")
			if err := os.WriteFile(blocker, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			res, err := h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank", Sync: sync})
			if err != nil || res.Outcome != cliproto.OutcomePartial || res.Error.Code != "UNSAFE_PATH" || !strings.Contains(res.Error.Message, "帳本已經寫入") || !strings.Contains(res.Error.Message, "不得重複提交") || len(res.Data.ChangedTransactionIDs) != 2 {
				t.Fatalf("ReconcileCommit() = %+v（%v）", res, err)
			}
			if res.Data.LedgerVersion != version+1 || res.Data.SessionClosed || h.storedVersion(t) != version+1 || len(h.srv.Keys()) != 0 {
				t.Errorf("data = %+v，雲端 %v", res.Data, h.srv.Keys())
			}
			if err := os.Remove(blocker); err != nil {
				t.Fatal(err)
			}
			_, err = h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank"})
			h.wantCommandError(t, err, "VERSION_CONFLICT", 1)
			refreshed, err := h.client(t).ReconcileRefresh(ctx, cliproto.ReconcileRefreshRequest{AccountID: "bank"})
			if err != nil || refreshed.Data.Counts.Pending != 0 || refreshed.Data.Items[0].Resolution.Action != "match" || refreshed.Data.Items[1].Resolution.Action != "match" {
				t.Fatalf("ReconcileRefresh() = %+v（%v）", refreshed, err)
			}
			closed, err := h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank"})
			if err != nil || !closed.Data.SessionClosed || closed.Data.LedgerVersion != version+1 || liveTxCount(t, h.cliHarness) != count+1 {
				t.Errorf("補存對帳紀錄 = %+v（%v）", closed, err)
			}
		})
	}
}

func TestCommitIsPartialWhenTheUploadFails(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := readyToCommit(t)
	version := h.storedVersion(t)
	h.hook.putErr = errors.New("dial tcp: no route")
	res, err := h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank", Sync: true})
	if err != nil || res.Outcome != cliproto.OutcomePartial || res.Error.Code != "SYNC_INCOMPLETE" || res.Sync.Error == nil || res.Sync.Error.Code != "SYNC_FAILED" {
		t.Fatalf("ReconcileCommit() = %+v（%v）", res, err)
	}
	if res.Data.LedgerVersion != version+1 || !res.Data.SessionClosed || res.Sync.Uploaded {
		t.Errorf("data = %+v，sync = %+v", res.Data, res.Sync)
	}
	_, err = h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank"})
	h.wantCommandError(t, err, "NOT_FOUND", 1)
}

func TestPulledChangesAreReportedWhenReconcileStops(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := readyToCommit(t)
	h.mustRun(t, "sync")
	other := h.device(t)
	other.mustRun(t, "sync")
	other.addTx(t, "phone", "2026-11-10", "TWD", 1000)
	other.mustRun(t, "sync")
	version := other.storedVersion(t)

	committed, err := h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank", Sync: true})
	wantStoppedAfterPull(t, h, committed, err, "VERSION_CONFLICT", 2)
	if committed.Data.LedgerVersion != version || committed.Data.SessionClosed {
		t.Errorf("data = %+v", committed.Data)
	}
	other.addTx(t, "phone-2", "2026-11-10", "TWD", 2000)
	other.mustRun(t, "sync")
	refreshed, err := h.client(t).ReconcileRefresh(ctx, cliproto.ReconcileRefreshRequest{AccountID: "bank", Sync: true})
	if err != nil || refreshed.Outcome != cliproto.OutcomeOK || refreshed.Data.LedgerVersion != version+1 || refreshed.Data.Counts.Resolved != 2 {
		t.Fatalf("ReconcileRefresh(Sync) = %+v（%v）", refreshed, err)
	}
	done, err := h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank", Sync: true})
	if err != nil || !done.Sync.Uploaded || done.Sync.Seq != 4 {
		t.Fatalf("ReconcileCommit(Sync) = %+v（%v）", done, err)
	}

	third := h.device(t)
	started, err := third.client(t).ReconcileStart(ctx, cliproto.ReconcileStartRequest{AccountID: "bank", Sync: true, File: statementOf(t, nil, statementItem{Date: "2026-11-08", Description: maskedName, AmountMilli: -1})})
	wantStoppedAfterPull(t, h, started, err, "UNMAPPED_COUNTERPARTY", 4)
	if d := started.Error.Details; d == nil || d.UnmappedCount != 1 || d.UnmappedNames != nil {
		t.Errorf("details = %+v", started.Error.Details)
	}
	h.hook.listErr = errors.New("dial tcp: no route")
	_, err = h.client(t).ReconcileStart(ctx, cliproto.ReconcileStartRequest{AccountID: "bank", Sync: true, File: statementOf(t, nil)})
	h.wantCommandError(t, err, "SYNC_FAILED", 1)
}

func TestOriginalCurrencyBackfillUsesTheRateOptions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newReconcileHarness(t)
	h.rates = failIfCalledRates{t}
	s := h.start(t, statementOf(t, nil, statementItem{Date: "2026-11-10", Description: "JR", AmountMilli: -430000, OrigCurrency: "JPY", OrigAmountMilli: new(int64(-2000000))}))
	r := backfillLunch("line-001", "")
	r.NewTx.UseOriginalCurrency = true
	h.resolve(t, s, r)
	res, err := h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank", RateOptions: cliproto.RateOptions{
		Rates: []cliproto.RateOverride{{RateQuery: cliproto.RateQuery{Currency: "JPY", Date: "2026-11-10"}, Rate: 0.215}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	tx := h.storedTx(t, res.Data.ChangedTransactionIDs[0])
	if tx.IsEstimate || tx.PendingFill || tx.SubcatAmountMilli != 430000 || tx.OrigCurrency != "JPY" || tx.OrigAmountMilli != 2000000 {
		t.Errorf("補記的外幣交易 = %+v", tx)
	}
	assertReplays(t, filepath.Join(h.dir, "test.db"))
}

func TestAWriteDuringTheCommitKeepsTheSessionOpen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newReconcileHarness(t)
	s := h.start(t, statementOf(t, nil, statementItem{Date: "2026-11-10", Description: "JR", AmountMilli: -430000, OrigCurrency: "JPY", OrigAmountMilli: new(int64(-2000000))}))
	r := backfillLunch("line-001", "")
	r.NewTx.UseOriginalCurrency = true
	s = h.resolve(t, s, r)
	h.rates = rateFunc(func() (rules.Rate, error) {
		h.commit(t, "test", rules.SaveTag{Tag: rules.Tag{ID: "trip", Name: "旅行"}})
		return fixedRate()
	})
	count := liveTxCount(t, h.cliHarness)
	_, err := h.client(t).ReconcileCommit(ctx, cliproto.ReconcileCommitRequest{AccountID: "bank"})
	h.wantCommandError(t, err, "VERSION_CONFLICT", 1)
	if got := liveTxCount(t, h.cliHarness); got != count {
		t.Errorf("版本衝突時寫入了 %d 筆交易", got-count)
	}
	if shown, err := h.client(t).ReconcileShow(ctx, cliproto.ReconcileShowRequest{AccountID: "bank"}); err != nil || shown.Data.RevisionID != s.RevisionID {
		t.Errorf("版本衝突後的草稿 = %+v（%v）", shown, err)
	}
}

func TestReconcilePrintsReadableText(t *testing.T) {
	t.Parallel()
	h := newReconcileHarness(t)
	file := statementOf(t, new(int64(9605000)), statementItem{Date: "2026-11-05", Description: "超市", AmountMilli: -180000}, statementItem{Date: "2026-11-06", Description: "國外刷卡", AmountMilli: -215000})
	want := []string{"待確認 1", "期末餘額 2026-11-30：9605", "line-001\t2026-11-05\t-180 TWD\t超市\t自動配對\tmatch market", "line-002\t2026-11-06\t-215 TWD\t國外刷卡\t待確認\t候選：abroad"}
	out := h.mustRun(t, "reconcile", "start", "--account", "bank", "--file", file)
	for _, text := range want {
		if !strings.Contains(out, text) {
			t.Errorf("輸出缺少 %q：%s", text, out)
		}
	}
	shown, err := h.client(t).ReconcileShow(context.Background(), cliproto.ReconcileShowRequest{AccountID: "bank"})
	if err != nil {
		t.Fatal(err)
	}
	h.resolve(t, shown.Data, settle("line-002", "abroad"))
	if out := h.mustRun(t, "reconcile", "commit", "--account", "bank"); !strings.HasPrefix(out, "已提交付款帳戶 bank 的對帳：2 筆明細，異動 1 筆交易") || !strings.Contains(out, "尚未上傳") {
		t.Errorf("提交的輸出 = %q", out)
	}
}

func TestStartRejectsStatementsItCannotUse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newReconcileHarness(t)
	h.saveProfile(t, cliproto.StatementProfile{ID: "csv", Name: "範例", Format: "csv", AccountID: "bank", Columns: cliproto.StatementColumns{Date: "日期", Description: "摘要", Amount: "金額"}})
	csv := func(body string) string { return writeTempFile(t, "s.csv", []byte("日期,摘要,金額\n"+body)) }
	for name, tc := range map[string]struct {
		req  cliproto.ReconcileStartRequest
		code cliproto.Code
		exit int
	}{
		"不是 JSON":  {cliproto.ReconcileStartRequest{AccountID: "bank", File: writeTempFile(t, "x.json", []byte("x"))}, "INVALID_STATEMENT", 2},
		"別的帳戶":     {cliproto.ReconcileStartRequest{AccountID: "cash", File: statementOf(t, nil)}, "INVALID_STATEMENT", 2},
		"沒有這個帳戶":   {cliproto.ReconcileStartRequest{AccountID: "nope", File: statementOf(t, nil)}, "NOT_FOUND", 1},
		"沒有設定檔":    {cliproto.ReconcileStartRequest{AccountID: "bank", File: csv(""), ProfileID: "nope"}, "NOT_FOUND", 1},
		"設定檔的帳戶不同": {cliproto.ReconcileStartRequest{AccountID: "cash", File: csv(""), ProfileID: "csv"}, "USAGE_ERROR", 2},
		"格式和設定檔不同": {cliproto.ReconcileStartRequest{AccountID: "bank", File: csv(""), ProfileID: "csv", Format: "pdf"}, "USAGE_ERROR", 2},
		"CSV 不用密碼": {cliproto.ReconcileStartRequest{AccountID: "bank", File: csv(""), ProfileID: "csv", StatementPassword: cliproto.StatementPassword{Password: "x"}}, "USAGE_ERROR", 2},
		"金額無法解讀":   {cliproto.ReconcileStartRequest{AccountID: "bank", File: csv("2026-11-05,午餐,五元\n"), ProfileID: "csv"}, "INVALID_STATEMENT", 2},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := h.client(t).ReconcileStart(ctx, tc.req)
			h.wantCommandError(t, err, tc.code, tc.exit)
		})
	}
	res, err := h.client(t).ReconcileStart(ctx, cliproto.ReconcileStartRequest{AccountID: "bank", File: csv("2026-11-05,超市,-180\n"), ProfileID: "csv", Format: "csv"})
	if err != nil || res.Data.Counts.MatchedAuto != 1 {
		t.Errorf("CSV 對帳單 = %+v（%v）", res, err)
	}
}

func TestNicknamesAreManagedAndTestedLocally(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newWriteHarness(t)
	c := h.client(t)
	rule := h.nameRoommate(t)
	rule.Nickname = "阿明"
	if _, err := c.ReconcileNicknameSet(ctx, cliproto.NicknameSetRequest{NicknameRule: rule}); err != nil {
		t.Fatal(err)
	}
	_, err := c.ReconcileNicknameSet(ctx, cliproto.NicknameSetRequest{NicknameRule: rule, SelfNames: []string{"林範例"}})
	h.wantCommandError(t, err, "USAGE_ERROR", 2)
	self, err := c.ReconcileNicknameSet(ctx, cliproto.NicknameSetRequest{SelfNames: []string{"林範例"}})
	if err != nil || self.Data.Nickname != nil || !slices.Equal(self.Data.SelfNames, []string{"林範例"}) {
		t.Fatalf("設定本人姓名 = %+v（%v）", self, err)
	}
	again, err := c.ReconcileNicknameSet(ctx, cliproto.NicknameSetRequest{NicknameRule: rule})
	if err != nil || !reflect.DeepEqual(again.Data, cliproto.NicknameSetResult{Nickname: &rule}) {
		t.Errorf("設定對象暱稱的回應 = %+v（%v），要只有這個對象暱稱", again.Data, err)
	}
	list, err := c.ReconcileNicknameList(ctx)
	if want := (cliproto.NicknameListResult{SelfNames: []string{"林範例"}, Nicknames: []cliproto.NicknameRule{rule}}); err != nil || !reflect.DeepEqual(list.Data, want) {
		t.Errorf("ReconcileNicknameList() = %+v（%v），要 %+v", list.Data, err, want)
	}
	before, untouched := h.localFiles(t), h.watchDataDir(t)
	tested, err := c.ReconcileNicknameTest(ctx, cliproto.NicknameTestRequest{Text: "林範例 轉給 " + maskedName})
	if err != nil || tested.Data.SanitizedText == nil || *tested.Data.SanitizedText != "本人 轉給 阿明" || len(tested.Data.UnmappedNames) != 0 {
		t.Errorf("ReconcileNicknameTest() = %+v（%v）", tested.Data, err)
	}
	tested, err = c.ReconcileNicknameTest(ctx, cliproto.NicknameTestRequest{Text: "轉給 陳○華"})
	if err != nil || tested.Data.SanitizedText != nil || !slices.Equal(tested.Data.UnmappedNames, []string{"陳○華"}) {
		t.Errorf("沒有對映的姓名 = %+v（%v）", tested.Data, err)
	}
	h.stdin = strings.NewReader(`{"text":"` + maskedName + `"}`)
	if out := h.mustRun(t, "reconcile", "nickname", "test", "--input", "-"); out != "阿明\n" {
		t.Errorf("文字輸出 = %q", out)
	}
	untouched()
	if after := h.localFiles(t); !reflect.DeepEqual(after, before) {
		t.Errorf("測試改了本機檔案：%v", after)
	}
	for name, req := range map[string]cliproto.NicknameSetRequest{
		"沒有比對文字":  {NicknameRule: cliproto.NicknameRule{Nickname: "甲"}},
		"比對文字重複":  {NicknameRule: cliproto.NicknameRule{Nickname: "甲", Patterns: []string{maskedName}}},
		"暱稱含真實姓名": {NicknameRule: cliproto.NicknameRule{Nickname: "陳○華", Patterns: []string{"陳○華"}}},
	} {
		_, err := c.ReconcileNicknameSet(ctx, req)
		if h.wantCommandError(t, err, "INVALID_NICKNAME", 2); strings.Contains(err.Error(), "○") {
			t.Errorf("%s 的錯誤訊息含有姓名：%v", name, err)
		}
	}
	_, err = c.ReconcileNicknameSet(ctx, cliproto.NicknameSetRequest{})
	h.wantCommandError(t, err, "USAGE_ERROR", 2)
	if _, err := c.ReconcileNicknameDelete(ctx, cliproto.NicknameDeleteRequest{ID: rule.ID}); err != nil {
		t.Fatal(err)
	}
	_, err = c.ReconcileNicknameDelete(ctx, cliproto.NicknameDeleteRequest{ID: rule.ID})
	h.wantCommandError(t, err, "NOT_FOUND", 1)
	requireNoLedger(t, h.cliHarness)
}

func TestProfileWireFormatMatchesTheStoredProfile(t *testing.T) {
	t.Parallel()
	var compare func(t *testing.T, wire, stored reflect.Type)
	compare = func(t *testing.T, wire, stored reflect.Type) {
		t.Helper()
		name := func(f reflect.StructField) string { n, _, _ := strings.Cut(f.Tag.Get("json"), ","); return n }
		if wire.NumField() != stored.NumField() {
			t.Errorf("%s 有 %d 個欄位，%s 有 %d 個", wire, wire.NumField(), stored, stored.NumField())
		}
		for i := range min(wire.NumField(), stored.NumField()) {
			a, b := wire.Field(i), stored.Field(i)
			if name(a) != name(b) || a.Type.Kind() != b.Type.Kind() {
				t.Errorf("%s.%s 和 %s.%s 不同", wire, a.Name, stored, b.Name)
			}
			if a.Type.Kind() == reflect.Struct {
				compare(t, a.Type, b.Type)
			}
		}
	}
	compare(t, reflect.TypeFor[cliproto.StatementProfile](), reflect.TypeFor[reconcile.Profile]())
	compare(t, reflect.TypeFor[cliproto.ReconcileNewTx](), reflect.TypeFor[reconcile.NewTx]())
}

func TestProfilesAndSavedPasswords(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newWriteHarness(t)
	h.sealer = boundSealer{"a"}
	c := h.client(t)
	profile := pdfProfile()
	h.saveProfile(t, profile)
	h.nameRoommate(t)
	unnamed := profile
	unnamed.ID = ""
	created, err := c.ReconcileProfileSet(ctx, unnamed)
	if err != nil || created.Data.Profile.ID == "" {
		t.Fatalf("自動產生 id = %+v（%v）", created, err)
	}
	list, err := c.ReconcileProfileList(ctx)
	if err != nil || !reflect.DeepEqual(list.Data.Profiles, []cliproto.StatementProfile{profile, created.Data.Profile}) {
		t.Errorf("ReconcileProfileList() = %+v（%v）", list.Data, err)
	}
	broken := profile
	broken.Format = "xlsx"
	_, err = c.ReconcileProfileSet(ctx, broken)
	h.wantCommandError(t, err, "INVALID_PROFILE", 2)

	saved := cliproto.ProfileTestRequest{ProfileID: profile.ID, File: pdfFixture, StatementPassword: cliproto.StatementPassword{UseSavedPassword: true}}
	_, err = c.ReconcileProfileTest(ctx, saved)
	h.wantCommandError(t, err, "PDF_PASSWORD_REQUIRED", 1)
	set := cliproto.PasswordSetRequest{ProfileID: profile.ID, AccountID: "bank", Password: pdfFixturePassword}
	if res, err := c.ReconcilePasswordSet(ctx, set); err != nil || res.Data != (cliproto.SavedPassword{ProfileID: profile.ID, AccountID: "bank", Usable: true}) {
		t.Fatalf("ReconcilePasswordSet() = %+v（%v）", res, err)
	}
	set.AccountID = "cash"
	_, err = c.ReconcilePasswordSet(ctx, set)
	h.wantCommandError(t, err, "USAGE_ERROR", 2)
	set.ProfileID, set.AccountID = "nope", "bank"
	_, err = c.ReconcilePasswordSet(ctx, set)
	h.wantCommandError(t, err, "NOT_FOUND", 1)
	if res, err := c.ReconcileProfileTest(ctx, saved); err != nil || len(res.Data.Lines) != 3 {
		t.Errorf("用保存的密碼測試 = %+v（%v）", res, err)
	}
	passwords, err := c.ReconcilePasswordList(ctx)
	if want := []cliproto.SavedPassword{{ProfileID: profile.ID, AccountID: "bank", Usable: true}}; err != nil || !slices.Equal(passwords.Data.Passwords, want) {
		t.Errorf("ReconcilePasswordList() = %+v（%v）", passwords, err)
	}
	if out := h.mustRun(t, "reconcile", "password", "list", "--json"); strings.Contains(out, pdfFixturePassword) {
		t.Error("密碼清單含有明文")
	}
	for name, content := range h.localFiles(t) {
		if strings.Contains(content, pdfFixturePassword) {
			t.Errorf("%s 含有明文密碼", name)
		}
	}

	h.sealer = boundSealer{"b"}
	_, err = c.ReconcileProfileTest(ctx, saved)
	h.wantCommandError(t, err, "SAVED_PASSWORD_UNREADABLE", 1)
	h.sealer = brokenSealer{}
	_, err = c.ReconcileProfileTest(ctx, saved)
	h.wantCommandError(t, err, "SAVED_PASSWORD_UNREADABLE", 1)
	if out := h.mustRun(t, "reconcile", "password", "list"); !strings.Contains(out, "無法使用") {
		t.Errorf("解不開的密碼清單 = %q", out)
	}
	h.sealer = nil
	_, err = c.ReconcilePasswordList(ctx)
	h.wantCommandError(t, err, "DPAPI_UNSUPPORTED", 1)
	h.sealer = boundSealer{"a"}
	if _, err := c.ReconcilePasswordDelete(ctx, cliproto.PasswordDeleteRequest{ProfileID: profile.ID}); err != nil {
		t.Fatal(err)
	}
	_, err = c.ReconcilePasswordDelete(ctx, cliproto.PasswordDeleteRequest{ProfileID: profile.ID})
	h.wantCommandError(t, err, "NOT_FOUND", 1)
	if _, err := c.ReconcileProfileDelete(ctx, cliproto.ProfileDeleteRequest{ID: profile.ID}); err != nil {
		t.Fatal(err)
	}
	_, err = c.ReconcileProfileDelete(ctx, cliproto.ProfileDeleteRequest{ID: profile.ID})
	h.wantCommandError(t, err, "NOT_FOUND", 1)
}

func TestAPasswordLeftWithoutItsProfileCanBeDeleted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newReconcileHarness(t)
	h.saveProfile(t, pdfProfile())
	c := h.client(t)
	if _, err := c.ReconcilePasswordSet(ctx, cliproto.PasswordSetRequest{ProfileID: "sample-pdf", AccountID: "bank", Password: pdfFixturePassword}); err != nil {
		t.Fatal(err)
	}
	source := newWriteHarness(t)
	source.nameRoommate(t)
	dir := t.TempDir()
	bundle := filepath.Join(dir, "local.bundle")
	if _, err := source.client(t).BackupWithOptions(ctx, cliproto.BackupRequest{Out: filepath.Join(dir, "b.db"), IncludeLocal: bundle, Passphrase: bundlePassphrase}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.BackupRestoreLocal(ctx, cliproto.BackupRestoreLocalRequest{In: bundle, Passphrase: bundlePassphrase, Replace: true}); err != nil {
		t.Fatal(err)
	}
	list, err := c.ReconcilePasswordList(ctx)
	if want := []cliproto.SavedPassword{{ProfileID: "sample-pdf", AccountID: "bank"}}; err != nil || !slices.Equal(list.Data.Passwords, want) {
		t.Errorf("ReconcilePasswordList() = %+v（%v），要 %+v", list.Data, err, want)
	}
	if out := h.mustRun(t, "reconcile", "password", "list"); !strings.Contains(out, "sample-pdf") || !strings.Contains(out, "或刪除這個密碼") {
		t.Errorf("文字輸出 = %q", out)
	}
	if _, err := c.ReconcilePasswordDelete(ctx, cliproto.PasswordDeleteRequest{ProfileID: "sample-pdf"}); err != nil {
		t.Fatal(err)
	}
	if list, err = c.ReconcilePasswordList(ctx); err != nil || len(list.Data.Passwords) != 0 {
		t.Errorf("刪除後 = %+v（%v）", list.Data, err)
	}
	_, err = c.ReconcilePasswordDelete(ctx, cliproto.PasswordDeleteRequest{ProfileID: "sample-pdf"})
	h.wantCommandError(t, err, "NOT_FOUND", 1)
}

func TestLocalBackupRoundTripsWithoutThePasswords(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const passphrase = "備份用的長密碼"
	h := newReconcileHarness(t)
	h.saveProfile(t, pdfProfile())
	h.nameRoommate(t)
	if _, err := h.client(t).ReconcilePasswordSet(ctx, cliproto.PasswordSetRequest{ProfileID: "sample-pdf", AccountID: "bank", Password: pdfFixturePassword}); err != nil {
		t.Fatal(err)
	}
	s := h.start(t, statementOf(t, nil, statementItem{Date: "2026-11-08", Description: "咖啡", AmountMilli: -60000}))
	dir := t.TempDir()
	db, bundle := filepath.Join(dir, "backup.db"), filepath.Join(dir, "local.bundle")
	res, err := h.client(t).BackupWithOptions(ctx, cliproto.BackupRequest{Out: db, IncludeLocal: bundle, Passphrase: passphrase})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(bundle)
	dbInfo, dbErr := os.Stat(db)
	if err := errors.Join(err, dbErr); err != nil {
		t.Fatal(err)
	}
	if want := (cliproto.BackupResult{Path: db, SizeBytes: dbInfo.Size(), LedgerVersion: s.LedgerVersion, LocalPath: bundle, LocalSizeBytes: int64(len(raw))}); res.Data != want {
		t.Errorf("Backup() = %+v，要 %+v", res.Data, want)
	}
	if bytes.Contains(raw, []byte(maskedName)) || bytes.Contains(raw, []byte("nicknames")) {
		t.Error("本機對帳備份檔沒有加密")
	}

	restore := func(h *writeHarness, in, passphrase string, replace bool) error {
		_, err := h.client(t).BackupRestoreLocal(ctx, cliproto.BackupRestoreLocalRequest{In: in, Passphrase: passphrase, Replace: replace})
		return err
	}
	other := newWriteHarness(t)
	h.wantCommandError(t, restore(other, bundle, "錯誤密碼", false), "BUNDLE_WRONG_PASSWORD", 1)
	h.wantCommandError(t, restore(other, writeTempFile(t, "x", []byte("壞")), passphrase, false), "CORRUPT_BUNDLE", 2)
	if code, out, errOut := other.run("backup", "restore-local", "--env", "prod", "--json", "--in", bundle, "--passphrase-stdin"); code != 2 {
		t.Errorf("沒有密碼 = %d %s %s", code, out, errOut)
	}
	prod, err := cliproto.NewClient(cliproto.EnvProd, other.runner())
	if err != nil {
		t.Fatal(err)
	}
	_, err = prod.BackupRestoreLocal(ctx, cliproto.BackupRestoreLocalRequest{In: bundle, Passphrase: passphrase})
	h.wantCommandError(t, err, "ENV_MISMATCH", 1)
	if files := other.localFiles(t); len(files) != 0 {
		t.Errorf("還原失敗後留下 %v", files)
	}
	if err := restore(other, bundle, passphrase, false); err != nil {
		t.Fatal(err)
	}
	_, err = other.client(t).ReconcileShow(ctx, cliproto.ReconcileShowRequest{AccountID: "bank"})
	h.wantCommandError(t, err, "NOT_FOUND", 1)
	requireNoLedger(t, other.cliHarness)
	if _, ok := other.localFiles(t)["reconcile/test/passwords.sealed"]; ok {
		t.Error("備份檔帶了保存的密碼")
	}

	h.wantCommandError(t, restore(h, bundle, passphrase, false), "RECONCILE_DATA_EXISTS", 1)
	before := h.localFiles(t)
	maps.DeleteFunc(before, func(name, _ string) bool { return strings.Contains(name, "/sessions/") })
	version := h.storedVersion(t)
	if err := restore(h, bundle, passphrase, true); err != nil {
		t.Fatal(err)
	}
	after := h.localFiles(t)
	if !reflect.DeepEqual(after, before) || after["reconcile/test/passwords.sealed"] == "" || h.storedVersion(t) != version {
		t.Errorf("取代後 = %v，要 %v", after, before)
	}
}
