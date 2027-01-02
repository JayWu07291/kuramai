package cliproto

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestClientReconcilesThroughTheCompiledExecutable(t *testing.T) {
	t.Parallel()
	const (
		fixture     = "testdata/synthetic-statement-aes256.pdf"
		pdfPassword = "範例密碼"
		passphrase  = "備份用的長密碼"
		maskedName  = "王○明"
	)
	ctx := context.Background()
	runner := newScopedRunner(buildKuramaiWithCredStore(t, nil))
	r2 := newFakeR2(t)
	dir := runner.useDataDir(t)
	client := stubClient(t, RunnerFunc(func(ctx context.Context, req Request) (Response, error) {
		for _, arg := range req.Args {
			for _, secret := range []string{pdfPassword, passphrase, maskedName} {
				if strings.Contains(arg, secret) {
					t.Errorf("引數 %v 含有不得出現在指令列的內容", req.Args)
				}
			}
		}
		resp, err := runner.Run(ctx, req)
		if len(resp.Stderr) != 0 {
			t.Errorf("run(%v) 的標準錯誤必須空白：%s", req.Args, resp.Stderr)
		}
		return resp, err
	}))
	check := func(what string, err error, ok bool, got any) {
		t.Helper()
		if err != nil || !ok {
			t.Fatalf("%s = %+v（%v）", what, got, err)
		}
	}

	resp, err := runner.Run(ctx, Request{Args: []string{"init", "--env", "test", "--endpoint", r2.URL, "--bucket", fakeBucket, "--access-key", "a", "--secret-key", "s"}})
	check("init", err, resp.ExitCode == 0, resp)
	account, err := client.AccountAdd(ctx, AccountAddRequest{ID: new("bank"), Name: "範例銀行", Kind: "bank", OpeningDate: "2026-11-01", OpeningAmountMilli: 10000000}, WriteOptions{})
	check("AccountAdd", err, account.Data.Account.ID == "bank", account)
	addTx := func(id, date, currency string, amount int64) {
		t.Helper()
		added, err := client.TxAdd(ctx, TxAddRequest{ID: &id, TxInput: TxInput{
			Kind: TxKindExpense, Date: date, SubcategoryID: "lunch", AccountID: "bank", PaymentMethod: "card", Currency: &currency, AmountMilli: &amount,
		}}, RatedWriteOptions{RateOptions: RateOptions{Offline: true, Rates: []RateOverride{{RateQuery: RateQuery{Currency: "JPY", Date: "2026-11-06"}, Rate: 0.21}}}})
		check("TxAdd", err, added.Data.Transaction != nil, added)
	}
	addTx("market", "2026-11-05", "TWD", 180000)
	addTx("abroad", "2026-11-06", "JPY", 1000000)

	profile := StatementProfile{
		ID: "sample-pdf", Name: "範例銀行", Format: StatementFormatPDF, AccountID: "bank", DateFormat: "yyy/mm/dd",
		Columns:            StatementColumns{Date: "交易日期", Description: "摘要", Debit: "支出金額", Credit: "存入金額", Balance: "餘額", Note: "附註"},
		EndingBalanceRegex: `期末餘額：(?P<date>[\d/]+) (?P<balance>[\d,]+) 元`,
	}
	saved, err := client.ReconcileProfileSet(ctx, profile)
	check("ReconcileProfileSet", err, saved.Data.Profile.ID == profile.ID, saved)
	profiles, err := client.ReconcileProfileList(ctx)
	check("ReconcileProfileList", err, len(profiles.Data.Profiles) == 1, profiles)
	tested, err := client.ReconcileProfileTest(ctx, ProfileTestRequest{ProfileID: profile.ID, File: fixture, StatementPassword: StatementPassword{Password: pdfPassword}})
	check("ReconcileProfileTest", err, slices.Equal(tested.Data.UnmappedNames, []string{maskedName}) && tested.Data.StatementSummary.LineCount == 3, tested)
	sealed, err := client.ReconcilePasswordSet(ctx, PasswordSetRequest{ProfileID: profile.ID, AccountID: "bank", Password: pdfPassword})
	check("ReconcilePasswordSet", err, sealed.Data.ProfileID == profile.ID, sealed)
	passwords, err := client.ReconcilePasswordList(ctx)
	check("ReconcilePasswordList", err, slices.Equal(passwords.Data.Passwords, []SavedPassword{{ProfileID: profile.ID, AccountID: "bank", Usable: true}}), passwords)

	request := ReconcileStartRequest{AccountID: "bank", File: fixture, ProfileID: profile.ID, StatementPassword: StatementPassword{UseSavedPassword: true}}
	_, err = client.ReconcileStart(ctx, request)
	if d := wantExit(t, err, CodeUnmappedCounterparty, ExitUsage); d == nil || d.UnmappedCount != 1 || d.UnmappedNames != nil {
		t.Fatalf("預設的 details = %+v，要只有人數", d)
	}
	request.ShowUnmapped = true
	_, err = client.ReconcileStart(ctx, request)
	if d := wantExit(t, err, CodeUnmappedCounterparty, ExitUsage); d == nil || d.UnmappedCount != 1 || !slices.Equal(d.UnmappedNames, []string{maskedName}) {
		t.Fatalf("--show-unmapped 的 details = %+v", d)
	}
	request.ShowUnmapped = false
	named, err := client.ReconcileNicknameSet(ctx, NicknameSetRequest{NicknameRule: NicknameRule{Nickname: "室友", Patterns: []string{maskedName}}})
	check("ReconcileNicknameSet", err, named.Data.Nickname != nil && named.Data.Nickname.ID != "" && named.Data.SelfNames == nil, named)
	sanitized, err := client.ReconcileNicknameTest(ctx, NicknameTestRequest{Text: "轉帳 " + maskedName})
	check("ReconcileNicknameTest", err, sanitized.Data.SanitizedText != nil && *sanitized.Data.SanitizedText == "轉帳 室友", sanitized)

	started, err := client.ReconcileStart(ctx, request)
	check("ReconcileStart", err, started.Data.Counts == ReconcileCounts{Total: 3, MatchedAuto: 1, Pending: 2}, started)
	aborted, err := client.ReconcileAbort(ctx, ReconcileAbortRequest{AccountID: "bank"})
	check("ReconcileAbort", err, aborted.Data.AccountID == "bank", aborted)
	_, err = client.ReconcileShow(ctx, ReconcileShowRequest{AccountID: "bank"})
	wantExit(t, err, CodeNotFound, ExitError)
	request.StatementPassword = StatementPassword{Password: pdfPassword}
	started, err = client.ReconcileStart(ctx, request)
	check("再次 ReconcileStart", err, started.Data.Counts.Pending == 2, started)
	shown, err := client.ReconcileShow(ctx, ReconcileShowRequest{AccountID: "bank"})
	check("ReconcileShow", err, shown.Data.RevisionID == started.Data.RevisionID, shown)
	resolve := ReconcileResolveRequest{AccountID: "bank", SessionID: shown.Data.SessionID, RevisionID: shown.Data.RevisionID, Resolutions: []ReconcileResolution{
		{ItemID: "line-002", Action: ReconcileActionSettleFX, TxID: "abroad"},
		{ItemID: "line-003", Action: ReconcileActionBackfill, NewTx: &ReconcileNewTx{Kind: TxKindExpense, Item: "聚餐", SubcategoryID: "dinner", PaymentMethod: "remit"}},
	}}
	resolved, err := client.ReconcileResolve(ctx, resolve)
	check("ReconcileResolve", err, resolved.Data.Counts.Resolved == 2 && resolved.Data.Items[2].Resolution.Action == ReconcileActionBackfill, resolved)
	_, err = client.ReconcileResolve(ctx, resolve)
	wantExit(t, err, CodeSessionConflict, ExitError)

	addTx("later", "2026-12-01", "TWD", 1000)
	_, err = client.ReconcileCommit(ctx, ReconcileCommitRequest{AccountID: "bank"})
	wantExit(t, err, CodeVersionConflict, ExitError)
	refreshed, err := client.ReconcileRefresh(ctx, ReconcileRefreshRequest{AccountID: "bank"})
	check("ReconcileRefresh", err, refreshed.Data.Counts.Resolved == 2 && refreshed.Data.Counts.Invalidated == 0, refreshed)

	backupDB, bundle := filepath.Join(t.TempDir(), "備份.db"), filepath.Join(t.TempDir(), "對帳.bundle")
	backup, err := client.BackupWithOptions(ctx, BackupRequest{Out: backupDB, IncludeLocal: bundle, Passphrase: passphrase})
	check("Backup", err, backup.Data.LocalPath == bundle && backup.Data.LocalSizeBytes > 0 && backup.Data.SizeBytes > 0, backup)

	committed, err := client.ReconcileCommit(ctx, ReconcileCommitRequest{AccountID: "bank", ExpectedSessionID: refreshed.Data.SessionID, ExpectedRevisionID: refreshed.Data.RevisionID, Sync: true})
	check("ReconcileCommit", err, committed.Outcome == OutcomeOK && committed.Data.SessionClosed && committed.Sync.Uploaded && committed.Data.LedgerVersion == refreshed.Data.LedgerVersion+1, committed)
	r2.update(func() {
		if len(r2.objects) != 1 {
			t.Errorf("雲端有 %d 份快照，要 1 份", len(r2.objects))
		}
	})
	settled, err := client.TxGet(ctx, TxGetRequest{ID: "abroad"})
	check("TxGet", err, !settled.Data.Transaction.IsEstimate && settled.Data.Transaction.SubcatAmountMilli == 215000, settled)

	restoreRequest := BackupRestoreLocalRequest{In: bundle, Passphrase: passphrase}
	_, err = client.BackupRestoreLocal(ctx, restoreRequest)
	wantExit(t, err, CodeReconcileDataExists, ExitError)
	passwordsFile := filepath.Join(dir, "reconcile", "test", "passwords.sealed")
	before, err := os.ReadFile(passwordsFile)
	check("passwords.sealed", err, len(before) > 0, before)
	restoreRequest.Replace = true
	restored, err := client.BackupRestoreLocal(ctx, restoreRequest)
	check("BackupRestoreLocal", err, restored.Data.Env == EnvTest && restored.Data.SizeBytes == backup.Data.LocalSizeBytes, restored)
	after, err := os.ReadFile(passwordsFile)
	check("還原後的 passwords.sealed", err, slices.Equal(after, before), after)

	runner.useDataDir(t)
	_, err = client.BackupRestoreLocal(ctx, BackupRestoreLocalRequest{In: bundle, Passphrase: "錯誤的密碼"})
	wantExit(t, err, CodeBundleWrongPassword, ExitError)
	restored, err = client.BackupRestoreLocal(ctx, BackupRestoreLocalRequest{In: bundle, Passphrase: passphrase})
	check("還原到新電腦", err, restored.Outcome == OutcomeOK, restored)
	names, err := client.ReconcileNicknameList(ctx)
	check("ReconcileNicknameList", err, len(names.Data.Nicknames) == 1 && names.Data.Nicknames[0].ID == named.Data.Nickname.ID, names)
	_, err = client.ReconcileShow(ctx, ReconcileShowRequest{AccountID: "bank"})
	wantExit(t, err, CodeNotFound, ExitError)
	passwords, err = client.ReconcilePasswordList(ctx)
	check("新電腦沒有保存的密碼", err, len(passwords.Data.Passwords) == 0, passwords)
	_, err = client.ReconcileNicknameDelete(ctx, NicknameDeleteRequest{ID: named.Data.Nickname.ID})
	check("ReconcileNicknameDelete", err, true, nil)
	_, err = client.ReconcilePasswordDelete(ctx, PasswordDeleteRequest{ProfileID: profile.ID})
	wantExit(t, err, CodeNotFound, ExitError)
	_, err = client.ReconcileProfileDelete(ctx, ProfileDeleteRequest{ID: profile.ID})
	check("ReconcileProfileDelete", err, true, nil)
}
