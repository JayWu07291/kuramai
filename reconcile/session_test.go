package reconcile

import (
	"errors"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func TestOnlyUniqueExactTransactionsAreMatchedAutomatically(t *testing.T) {
	t.Parallel()
	pendingFill := spend("fill", "2026-11-05", 100000)
	pendingFill.PendingFill = true
	deleted := spend("deleted", "2026-11-05", 100000)
	deleted.DeletedAt = &deleted.UpdatedAt
	other := spend("other", "2026-11-05", 100000)
	other.AccountID = cash.ID
	incoming := rules.TransactionRow{
		ID: "transfer", Kind: rules.KindTransfer, Date: "2026-11-05", AccountID: cash.ID, ToAccountID: ptr(bank.ID),
		OrigCurrency: rules.HomeCurrency, OrigAmount: 100000, AccountDelta: -100000, ToAccountDelta: ptr(int64(100000)),
	}
	spent := line("2026-11-05", "午餐", -100000)
	for _, tc := range []struct {
		name  string
		rows  []rules.TransactionRow
		lines []StatementLine
		want  []ItemStatus
	}{
		{"唯一同金額", []rules.TransactionRow{spend("a", "2026-11-08", 100000)}, []StatementLine{spent}, []ItemStatus{StatusMatchedAuto}},
		{"轉入的轉帳", []rules.TransactionRow{incoming}, []StatementLine{line("2026-11-05", "存入", 100000)}, []ItemStatus{StatusMatchedAuto}},
		{"超出日期視窗", []rules.TransactionRow{spend("a", "2026-11-09", 100000)}, []StatementLine{spent}, []ItemStatus{StatusPending}},
		{"金額差千分之一", []rules.TransactionRow{spend("a", "2026-11-05", 100001)}, []StatementLine{spent}, []ItemStatus{StatusPending}},
		{"金額差不到 10%", []rules.TransactionRow{spend("a", "2026-11-05", 99000)}, []StatementLine{spent}, []ItemStatus{StatusPending}},
		{"方向相反", []rules.TransactionRow{spend("a", "2026-11-05", -100000)}, []StatementLine{spent}, []ItemStatus{StatusPending}},
		{"2 筆候選", []rules.TransactionRow{spend("a", "2026-11-05", 100000), spend("b", "2026-11-06", 100000)}, []StatementLine{spent}, []ItemStatus{StatusPending}},
		{"2 筆明細搶 1 筆交易", []rules.TransactionRow{spend("a", "2026-11-05", 100000)}, []StatementLine{spent, spent}, []ItemStatus{StatusPending, StatusPending}},
		{"估算金額剛好相同", []rules.TransactionRow{estimate("a", "2026-11-05", 500000, 100000)}, []StatementLine{spent}, []ItemStatus{StatusPending}},
		{"估算金額讓候選不唯一", []rules.TransactionRow{spend("a", "2026-11-05", 100000), estimate("b", "2026-11-05", 500000, 100000)}, []StatementLine{spent}, []ItemStatus{StatusPending}},
		{"待補算", []rules.TransactionRow{pendingFill}, []StatementLine{spent}, []ItemStatus{StatusPending}},
		{"已刪除和別的帳戶", []rules.TransactionRow{deleted, other}, []StatementLine{spent}, []ItemStatus{StatusPending}},
		{"期初餘額", []rules.TransactionRow{opening(-100000)}, []StatementLine{line("2026-11-01", "午餐", -100000)}, []ItemStatus{StatusPending}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := openTestStore(t)
			got := start(t, s, ledgerOf(1, tc.rows...), tc.lines...)
			if !slices.Equal(statuses(got), tc.want) {
				t.Errorf("狀態 = %v，要 %v", statuses(got), tc.want)
			}
			for _, it := range got.Items {
				if it.Status == StatusPending && it.Resolution != nil {
					t.Errorf("待確認的明細帶有決定 %+v", it.Resolution)
				}
			}
		})
	}
}

func TestCandidatesPutExactAndOriginalCurrencyFirst(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	in := line("2026-11-05", "JR EAST", -210000)
	in.OrigCurrency, in.OrigAmountMilli = "jpy", ptr(int64(-1000000))
	got := start(t, s, ledgerOf(1,
		spend("near", "2026-11-05", 209000), estimate("yen", "2026-11-04", 1000000, 200000), spend("x", "2026-11-05", 210000), spend("y", "2026-11-06", 210000),
	), in)
	if want := []string{"x", "y", "yen", "near"}; !slices.Equal(got.Items[0].CandidateTxIDs, want) {
		t.Errorf("候選 = %v，要 %v", got.Items[0].CandidateTxIDs, want)
	}
}

func settleStub(e rules.Entry, home int64) (rules.Entry, error) {
	expense, ok := e.(rules.Expense)
	if !ok {
		return nil, errors.New("只預期支出")
	}
	expense.PaymentMethod, expense.HomeAmount = rules.MethodEPay, home
	return expense, nil
}

func TestCommitBuildsOneChangePerDecision(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	epay := spend("epay", "2026-11-07", 70000)
	epay.PaymentMethod, epay.OrigCurrency, epay.OrigAmount = ptr(rules.MethodEPay), "JPY", 333000
	l := ledgerOf(7, opening(1000000), spend("same", "2026-11-02", 100000), spend("typo", "2026-11-04", 90000), estimate("yen", "2026-11-05", 1000000, 200000), epay)
	got, err := s.StartSession(StartInput{
		Statement: Statement{
			EndingDate: "2026-11-30", EndingBalanceMilli: ptr(int64(475000)),
			Lines: []StatementLine{
				line("2026-11-02", "午餐", -100000), line("2026-11-04", "晚餐", -95000), line("2026-11-05", "JR EAST", -210000),
				line("2026-11-07", "PAYPAY", -71000), line("2026-11-20", "ATM", -40000), line("2026-11-25", "手續費", -9000),
			},
		},
		Ledger: l, Now: testNow,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := got.BuildCommitChanges(l, CommitOptions{Now: testNow}); !errors.Is(err, ErrPendingItems) {
		t.Errorf("還有待確認時得到 %v", err)
	}
	if err := commit(s); !errors.Is(err, ErrPendingItems) {
		t.Errorf("還有待確認時 CommitSession 得到 %v", err)
	}
	for id, r := range map[string]ResolutionInput{
		"line-002": {Action: ActionAdjustAmount, TxID: "typo"},
		"line-003": {Action: ActionSettleFX, TxID: "yen"},
		"line-004": {Action: ActionAdjustAmount, TxID: "epay"},
		"line-005": {Action: ActionAddTx, NewTx: &NewTx{Kind: rules.KindTransfer, OtherAccountID: cash.ID, Item: "領錢"}},
		"line-006": {Action: ActionIgnore},
	} {
		if got, err = decide(s, l, id, r); err != nil {
			t.Fatalf("%s：%v", id, err)
		}
	}

	_, err = got.BuildCommitChanges(l, CommitOptions{Now: testNow, SettleHome: settleStub, Nicknames: &nicknames})
	var mismatch *BalanceMismatchError
	if !errors.As(err, &mismatch) || !errors.Is(err, ErrBalanceMismatch) {
		t.Fatalf("得到 %v，要 BalanceMismatchError", err)
	}
	if mismatch.ExpectedEndingMilli != 475000 || mismatch.ComputedEndingMilli != 484000 || mismatch.DiffMilli != -9000 {
		t.Errorf("餘額斷言 = %+v", mismatch.BalanceAssertion)
	}
	if _, err := got.BuildCommitChanges(l, CommitOptions{Now: testNow, AllowBalanceMismatch: true, Nicknames: &nicknames}); !errors.Is(err, ErrSettleUnsupported) {
		t.Errorf("沒有核銷方式時得到 %v", err)
	}
	if got, err = decide(s, l, "line-006", ResolutionInput{Action: ActionAddTx, NewTx: &NewTx{Kind: rules.KindExpense, SubcategoryID: "misc", PaymentMethod: rules.MethodRemit}}); err != nil {
		t.Fatal(err)
	}
	changes, err := got.BuildCommitChanges(l, CommitOptions{Now: testNow, SettleHome: settleStub, Nicknames: &nicknames})
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 5 {
		t.Fatalf("得到 %d 個變更，要 5 個：%+v", len(changes), changes)
	}
	if c, ok := changes[0].(rules.EditTransaction); !ok || c.TxID != "typo" || c.Entry.(rules.Expense).Amount != 95000 {
		t.Errorf("金額修正 = %+v", changes[0])
	}
	if c, ok := changes[1].(rules.EditTransaction); !ok || c.TxID != "yen" || c.Entry.(rules.Expense).HomeAmount != 210000 || c.Entry.(rules.Expense).Amount != 1000000 {
		t.Errorf("外幣核銷 = %+v", changes[1])
	}
	if c, ok := changes[2].(rules.EditTransaction); !ok || c.TxID != "epay" || c.Entry.(rules.Expense).HomeAmount != 71000 || c.Entry.(rules.Expense).Amount != 333000 {
		t.Errorf("電子支付的金額修正 = %+v", changes[2])
	}
	if c, ok := changes[3].(rules.NewTransaction); !ok || c.TxID == "" || c.Entry.(rules.Transfer).FromAccountID != bank.ID || c.Entry.(rules.Transfer).Amount != 40000 {
		t.Errorf("補記轉帳 = %+v", changes[3])
	}

	settings := rules.DefaultSettings()
	settings.PaymentAccounts = []rules.PaymentAccount{bank, cash}
	replayed, err := rules.Replay(l.Version, settings, []rules.TransactionRow{l.Rows[0], l.Rows[1], l.Rows[2]})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := replayed.Assemble(rules.AssembleInput{Changes: []rules.Change{changes[0], changes[3], changes[4]}, Now: testNow}); err != nil {
		t.Errorf("rules 不接受產生的變更：%v", err)
	}
}

func TestInvalidDecisionsAreRejectedWithoutChangingTheDraft(t *testing.T) {
	t.Parallel()
	s, dir := openTestStore(t)
	l := ledgerOf(1, spend("a", "2026-11-05", 100000), estimate("yen", "2026-11-05", 1000000, 200000), opening(5))
	start(t, s, l, line("2026-11-05", "午餐", -100000), line("2026-11-06", "晚餐", -120000))
	before := filesUnder(t, dir)
	for name, r := range map[string]ResolutionInput{
		"不認得的決定":  {Action: "delete", TxID: "a"},
		"找不到交易":   {Action: ActionMatch, TxID: "nope"},
		"已被配對":    {Action: ActionAdjustAmount, TxID: "a"},
		"期初餘額":    {Action: ActionAdjustAmount, TxID: rules.OpeningTxID(bank.ID)},
		"金額不同卻配對": {Action: ActionMatch, TxID: "yen"},
		"估算金額要核銷": {Action: ActionAdjustAmount, TxID: "yen"},
		"沒有交易內容":  {Action: ActionAddTx},
		"沒有子類別":   {Action: ActionAddTx, NewTx: &NewTx{Kind: rules.KindExpense}},
		"轉帳到自己":   {Action: ActionAddTx, NewTx: &NewTx{Kind: rules.KindTransfer, OtherAccountID: bank.ID}},
		"沒有原幣":    {Action: ActionAddTx, NewTx: &NewTx{Kind: rules.KindExpense, SubcategoryID: "lunch", UseOriginalCurrency: true}},
	} {
		if _, err := decide(s, l, "line-002", r); !errors.Is(err, ErrInvalidResolution) {
			t.Errorf("%s：得到 %v，要 ErrInvalidResolution", name, err)
		}
	}
	if _, err := decide(s, l, "line-002", ResolutionInput{Action: ActionAddTx, NewTx: &NewTx{Kind: rules.KindExpense, SubcategoryID: "lunch", Note: "請王○明"}}); !errors.Is(err, ErrUnmappedCounterparty) {
		t.Errorf("備註有遮罩姓名時得到 %v", err)
	}
	if _, err := decide(s, l, "line-009", ResolutionInput{Action: ActionIgnore}); !errors.Is(err, ErrItemNotFound) {
		t.Errorf("找不到明細時得到 %v", err)
	}
	l.Version = 2
	if _, err := decide(s, l, "line-002", ResolutionInput{Action: ActionIgnore}); !errors.Is(err, ErrStaleSession) {
		t.Errorf("帳本版本改變時得到 %v", err)
	}
	if after := filesUnder(t, dir); after["reconcile/test/"+accountFile(sessionsDir, bank.ID)] != before["reconcile/test/"+accountFile(sessionsDir, bank.ID)] {
		t.Error("被拒絕的決定改了草稿")
	}
}

func TestOriginalCurrencyBackfillKeepsTheStatementHomeAmount(t *testing.T) {
	t.Parallel()
	in := SanitizedLine{Date: "2026-11-05", AmountMilli: -210000, Currency: "TWD", OrigCurrency: "JPY", OrigAmountMilli: ptr(int64(1000000))}
	tx := NewTx{Kind: rules.KindExpense, SubcategoryID: "lunch", PaymentMethod: rules.MethodCard, UseOriginalCurrency: true}
	var home int64
	e, err := tx.entry(in, ledgerOf(1), func(e rules.Entry, milli int64) (rules.Entry, error) { home = milli; return e, nil })
	if err != nil {
		t.Fatal(err)
	}
	if got := e.(rules.Expense); got.Amount != 1000000 || got.Currency != "JPY" || home != 210000 {
		t.Errorf("補記 = %+v，核銷 %d", got, home)
	}
	in.AmountMilli = 210000
	if e, err = tx.entry(in, ledgerOf(1), keepEntry); err != nil || e.(rules.Expense).Amount != -1000000 {
		t.Errorf("退款補記 = %+v（%v），原幣要是 -1000000", e, err)
	}
}

func TestRefreshKeepsValidDecisionsAndFlagsTheRest(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	l := ledgerOf(1, spend("typo", "2026-11-04", 90000), spend("auto", "2026-11-10", 50000))
	start(t, s, l, line("2026-11-04", "晚餐", -95000), line("2026-11-20", "書店", -30000), line("2026-11-10", "藥局", -50000), line("2026-11-28", "超市", -7000))
	for id, r := range map[string]ResolutionInput{
		"line-001": {Action: ActionAdjustAmount, TxID: "typo"},
		"line-002": {Action: ActionAddTx, NewTx: &NewTx{Kind: rules.KindExpense, SubcategoryID: "books"}},
	} {
		if _, err := decide(s, l, id, r); err != nil {
			t.Fatal(err)
		}
	}
	fresh := ledgerOf(2, append(slices.Clone(l.Rows), spend("phone", "2026-11-20", 30000), spend("late", "2026-11-28", 7000), spend("twin", "2026-11-11", 50000))...)
	current, err := s.Session(bank.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := current.BuildCommitChanges(fresh, CommitOptions{Now: testNow}); err == nil {
		t.Error("帳本版本改變後還能提交")
	}
	got, err := s.RefreshSession(fresh)
	if err != nil {
		t.Fatal(err)
	}
	if want := []ItemStatus{StatusResolved, StatusPending, StatusPending, StatusMatchedAuto}; !slices.Equal(statuses(got), want) {
		t.Fatalf("狀態 = %v，要 %v", statuses(got), want)
	}
	if got.LedgerVersion != 2 || got.Items[0].Resolution.Action != ActionAdjustAmount {
		t.Errorf("保留的決定 = %+v，版本 %d", got.Items[0].Resolution, got.LedgerVersion)
	}
	for i, want := range map[int][]string{1: {"phone"}, 2: {"auto", "twin"}} {
		if it := got.Items[i]; !it.Invalidated || it.Resolution != nil || !slices.Equal(it.CandidateTxIDs, want) {
			t.Errorf("第 %d 筆 = %+v，要失效並列出 %v", i+1, it, want)
		}
	}
	if again, err := s.RefreshSession(fresh); err != nil || again.Items[1].Status != StatusPending {
		t.Errorf("再次重新整理後第 2 筆 = %+v（%v），要維持待確認", again.Items[1], err)
	}
	if got, err = decide(s, fresh, "line-002", ResolutionInput{Action: ActionMatch, TxID: "phone"}); err != nil || got.Items[1].Invalidated {
		t.Errorf("重新決定後 = %+v（%v）", got.Items[1], err)
	}
}

func TestRefreshAfterAnInterruptedCommitDoesNotWriteTwice(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	l := ledgerOf(1, spend("typo", "2026-11-04", 90000))
	start(t, s, l, line("2026-11-04", "晚餐", -95000), line("2026-11-20", "書店", -30000))
	if _, err := decide(s, l, "line-001", ResolutionInput{Action: ActionAdjustAmount, TxID: "typo"}); err != nil {
		t.Fatal(err)
	}
	draft, err := decide(s, l, "line-002", ResolutionInput{Action: ActionAddTx, NewTx: &NewTx{Kind: rules.KindExpense, SubcategoryID: "books"}})
	if err != nil {
		t.Fatal(err)
	}
	added := spend(draft.Items[1].Resolution.TxID, "2026-11-20", 30000)
	added.SubcategoryID, added.Item = ptr("books"), ""
	written := ledgerOf(2, spend("typo", "2026-11-04", 95000), added)
	got, err := s.RefreshSession(written)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := got.BuildCommitChanges(written, CommitOptions{Now: testNow})
	if err != nil || len(changes) != 0 {
		t.Errorf("已經寫入的決定又產生 %+v（%v）", changes, err)
	}
}

func TestBalanceAssertionRespectsCashCountsAndTheEndingDate(t *testing.T) {
	t.Parallel()
	count := rules.TransactionRow{ID: "count", Kind: rules.KindCashCount, Date: "2026-11-10", AccountID: bank.ID, AccountDelta: -1, ActualAmount: ptr(int64(800000)), CreatedAt: "2026-11-10T04:00:00Z"}
	l := ledgerOf(1, opening(1000000), spend("before", "2026-11-05", 90000), count, spend("after", "2026-11-12", 100000), spend("december", "2026-12-02", 5000))
	s, _ := openTestStore(t)
	_, err := s.StartSession(StartInput{Statement: Statement{EndingDate: "2026-11-30", EndingBalanceMilli: ptr(int64(700000)), Lines: []StatementLine{line("2026-11-05", "晚餐", -95000)}}, Ledger: l, Now: testNow})
	if err != nil {
		t.Fatal(err)
	}
	got, err := decide(s, l, "line-001", ResolutionInput{Action: ActionAdjustAmount, TxID: "before"})
	if err != nil {
		t.Fatal(err)
	}
	assertion, err := got.CheckBalanceAssertion(l, CommitOptions{})
	if err != nil || assertion == nil || !assertion.Matched {
		t.Errorf("餘額斷言 = %+v（%v），盤點後的餘額要是 700000", assertion, err)
	}
}

func TestStartSessionRejectsAccountsItCannotReconcile(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	for name, in := range map[string]StartInput{
		"投資帳戶":  {Ledger: LedgerState{Account: invest}},
		"別的帳戶":  {Ledger: ledgerOf(1), Statement: Statement{AccountID: "other"}},
		"幣別不同":  {Ledger: ledgerOf(1), Statement: Statement{Lines: []StatementLine{{Date: "2026-11-05", Currency: "JPY"}}}},
		"日期不合法": {Ledger: ledgerOf(1), Statement: Statement{Lines: []StatementLine{{Date: "115/11/05"}}}},
	} {
		if _, err := s.StartSession(in); err == nil {
			t.Errorf("%s：沒有錯誤", name)
		}
	}
}

func resolved(t *testing.T, s *Store, l LedgerState, id string, r ResolutionInput) Session {
	t.Helper()
	got, err := decide(s, l, id, r)
	if err != nil {
		t.Fatalf("%s：%v", id, err)
	}
	return got
}

func TestRefreshDropsDecisionsWhoseTransactionChanged(t *testing.T) {
	t.Parallel()
	received := rules.TransactionRow{
		ID: "tx", Kind: rules.KindTransfer, Date: "2026-11-02", AccountID: bank.ID, ToAccountID: ptr(cash.ID),
		OrigCurrency: rules.HomeCurrency, OrigAmount: 90000, AccountDelta: -90000, ToAccountDelta: ptr(int64(90000)),
	}
	shop := spend("tx", "2026-11-02", 90000)
	shop.MerchantID = ptr("a")
	for _, tc := range []struct {
		name   string
		before rules.TransactionRow
		action Action
		edit   func(*rules.TransactionRow)
	}{
		{"日期和金額", spend("tx", "2026-11-02", 90000), ActionAdjustAmount, func(r *rules.TransactionRow) {
			r.Date, r.OrigAmount, r.AccountDelta, r.SubcatAmount = "2026-12-25", 200000, -200000, 200000
		}},
		{"日期", spend("tx", "2026-11-02", 90000), ActionAdjustAmount, func(r *rules.TransactionRow) { r.Date = "2026-11-03" }},
		{"子類別", spend("tx", "2026-11-02", 90000), ActionAdjustAmount, func(r *rules.TransactionRow) { r.SubcategoryID = ptr("dinner") }},
		{"種類", spend("tx", "2026-11-02", 90000), ActionAdjustAmount, func(r *rules.TransactionRow) {
			r.Kind, r.PaymentMethod, r.OrigAmount, r.SubcatAmount = rules.KindIncome, nil, -90000, -90000
		}},
		{"待補算", spend("tx", "2026-11-02", 90000), ActionAdjustAmount, func(r *rules.TransactionRow) { r.PendingFill = true }},
		{"對應帳戶", received, ActionAdjustAmount, func(r *rules.TransactionRow) { r.ToAccountID = ptr(yen.ID) }},
		{"原幣金額", estimate("tx", "2026-11-02", 500000, 93000), ActionSettleFX, func(r *rules.TransactionRow) { r.OrigAmount = 600000 }},
		{"原幣幣別", estimate("tx", "2026-11-02", 500000, 93000), ActionSettleFX, func(r *rules.TransactionRow) { r.OrigCurrency = "USD" }},
		{"估算金額", estimate("tx", "2026-11-02", 500000, 93000), ActionSettleFX, func(r *rules.TransactionRow) { r.AccountDelta, r.SubcatAmount = -94000, 94000 }},
		{"金額已改成明細金額但日期也變了", spend("tx", "2026-11-02", 90000), ActionAdjustAmount, func(r *rules.TransactionRow) {
			r.Date, r.OrigAmount, r.AccountDelta, r.SubcatAmount = "2026-12-25", 95000, -95000, 95000
		}},
		{"店家和品項", shop, ActionAdjustAmount, func(r *rules.TransactionRow) {
			r.MerchantID, r.Item, r.UpdatedAt = ptr("b"), "晚餐", "2026-11-03T04:00:00Z"
		}},
		{"店家", shop, ActionAdjustAmount, func(r *rules.TransactionRow) { r.MerchantID = ptr("b") }},
		{"品項", shop, ActionAdjustAmount, func(r *rules.TransactionRow) { r.Item = "晚餐" }},
		{"備註", shop, ActionAdjustAmount, func(r *rules.TransactionRow) { r.Note = ptr("改過") }},
		{"更新時間", shop, ActionAdjustAmount, func(r *rules.TransactionRow) { r.UpdatedAt = "2026-11-03T04:00:00Z" }},
		{"估算交易的店家", estimate("tx", "2026-11-02", 500000, 93000), ActionSettleFX, func(r *rules.TransactionRow) { r.MerchantID = ptr("b") }},
		{"配對的店家", spend("tx", "2026-11-02", 95000), ActionMatch, func(r *rules.TransactionRow) { r.MerchantID = ptr("b") }},
		{"配對的日期", spend("tx", "2026-11-02", 95000), ActionMatch, func(r *rules.TransactionRow) { r.Date = "2026-11-04" }},
		{"已刪除", spend("tx", "2026-11-02", 90000), ActionAdjustAmount, func(r *rules.TransactionRow) { r.DeletedAt = &r.UpdatedAt }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := openTestStore(t)
			l := ledgerOf(1, tc.before)
			spent := line("2026-11-02", "晚餐", -95000)
			start(t, s, l, spent)
			resolved(t, s, l, "line-001", ResolutionInput{Action: tc.action, TxID: "tx"})
			if kept, err := s.RefreshSession(ledgerOf(2, tc.before)); err != nil || kept.Items[0].Status != StatusResolved {
				t.Fatalf("交易沒變時決定 = %+v（%v），要保留", kept.Items, err)
			}
			after := tc.before
			tc.edit(&after)
			fresh := ledgerOf(3, after)
			got, err := s.RefreshSession(fresh)
			if err != nil {
				t.Fatal(err)
			}
			if it := got.Items[0]; it.Status != StatusPending || !it.Invalidated || it.Resolution != nil {
				t.Errorf("交易改變後 = %+v，要退回待確認", it)
			}
			if changes, err := got.BuildCommitChanges(fresh, CommitOptions{Now: testNow, SettleHome: settleStub}); !errors.Is(err, ErrPendingItems) || len(changes) != 0 {
				t.Errorf("交易改變後產生 %+v（%v）", changes, err)
			}
		})
	}
}

func TestRefreshRecognizesOnlyTheExpectedInterruptedWrite(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		edit func(*rules.TransactionRow)
		want ItemStatus
	}{
		{"和決定相同", func(*rules.TransactionRow) {}, StatusResolved},
		{"別的日期", func(r *rules.TransactionRow) { r.Date = "2026-11-21" }, StatusPending},
		{"別的子類別", func(r *rules.TransactionRow) { r.SubcategoryID = ptr("lunch") }, StatusPending},
		{"別的品項", func(r *rules.TransactionRow) { r.Item = "午餐" }, StatusPending},
		{"別的店家", func(r *rules.TransactionRow) { r.MerchantID = ptr("b") }, StatusPending},
		{"寫入後又刪除", func(r *rules.TransactionRow) { r.DeletedAt = &r.UpdatedAt }, StatusPending},
	} {
		s, _ := openTestStore(t)
		l := ledgerOf(1)
		start(t, s, l, line("2026-11-20", "書店", -30000))
		draft := resolved(t, s, l, "line-001", ResolutionInput{Action: ActionAddTx, NewTx: &NewTx{Kind: rules.KindExpense, SubcategoryID: "books"}})
		written := spend(draft.Items[0].Resolution.TxID, "2026-11-20", 30000)
		written.SubcategoryID, written.Item = ptr("books"), ""
		tc.edit(&written)
		got, err := s.RefreshSession(ledgerOf(2, written))
		if err != nil {
			t.Fatal(err)
		}
		if it := got.Items[0]; it.Status != tc.want || tc.want == StatusResolved && it.Resolution.Action != ActionMatch {
			t.Errorf("%s：得到 %+v，要 %s", tc.name, it, tc.want)
		}
	}
}

func TestRefreshReopensABackfillWhenACandidateBecomesExact(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	l := ledgerOf(1, spend("a", "2026-11-05", 90000))
	start(t, s, l, line("2026-11-05", "晚餐", -95000))
	draft := resolved(t, s, l, "line-001", ResolutionInput{Action: ActionAddTx, NewTx: &NewTx{Kind: rules.KindExpense, SubcategoryID: "dinner"}})
	if it := draft.Items[0]; !slices.Equal(it.CandidateTxIDs, []string{"a"}) || len(it.ExactTxIDs) != 0 {
		t.Fatalf("候選 = %v、精確配對 = %v，要 [a] 和空的", it.CandidateTxIDs, it.ExactTxIDs)
	}
	fresh := ledgerOf(2, spend("a", "2026-11-05", 95000))
	got, err := s.RefreshSession(fresh)
	if err != nil {
		t.Fatal(err)
	}
	if it := got.Items[0]; it.Status != StatusPending || !it.Invalidated || !slices.Equal(it.ExactTxIDs, []string{"a"}) {
		t.Errorf("近似候選變成精確配對後 = %+v，要退回待確認", it)
	}
	draft = resolved(t, s, fresh, "line-001", ResolutionInput{Action: ActionAddTx, NewTx: &NewTx{Kind: rules.KindExpense, SubcategoryID: "dinner"}})
	if got, err = s.RefreshSession(ledgerOf(3, spend("a", "2026-11-05", 95000))); err != nil || got.Items[0].Status != StatusResolved {
		t.Errorf("看過精確配對仍選擇補記時 = %+v（%v），要保留", got.Items[0], err)
	}
	if draft.Revision >= got.Revision {
		t.Errorf("修訂版沒有增加：%d → %d", draft.Revision, got.Revision)
	}
}

func TestOriginalCurrencyEvidenceBlocksAutomaticMatches(t *testing.T) {
	t.Parallel()
	paid := estimate("paid", "2026-11-05", 500000, 95000)
	paid.IsEstimate, paid.PaymentMethod = false, ptr(rules.MethodEPay)
	for _, tc := range []struct {
		name string
		rows []rules.TransactionRow
		want ItemStatus
		list []string
	}{
		{"同額台幣交易和原幣估算", []rules.TransactionRow{spend("twd", "2026-11-05", 95000), estimate("yen", "2026-11-05", 500000, 93000)}, StatusPending, []string{"twd", "yen"}},
		{"只有同額台幣交易", []rules.TransactionRow{spend("twd", "2026-11-05", 95000)}, StatusPending, []string{"twd"}},
		{"原幣和台幣都相同", []rules.TransactionRow{paid}, StatusMatchedAuto, []string{"paid"}},
		{"原幣相同的 2 筆", []rules.TransactionRow{paid, estimate("yen", "2026-11-05", 500000, 93000)}, StatusPending, []string{"paid", "yen"}},
	} {
		s, _ := openTestStore(t)
		in := line("2026-11-05", "JR EAST", -95000)
		in.OrigCurrency, in.OrigAmountMilli = "JPY", ptr(int64(-500000))
		got := start(t, s, ledgerOf(1, tc.rows...), in).Items[0]
		if got.Status != tc.want || !slices.Equal(got.CandidateTxIDs, tc.list) {
			t.Errorf("%s：%s %v，要 %s %v", tc.name, got.Status, got.CandidateTxIDs, tc.want, tc.list)
		}
	}
}

func TestInvestmentSaleBackfillPostsTheProceeds(t *testing.T) {
	t.Parallel()
	bought := rules.TransactionRow{
		ID: "buy", Kind: rules.KindTransfer, Date: "2026-11-01", AccountID: bank.ID, ToAccountID: ptr(invest.ID),
		OrigCurrency: rules.HomeCurrency, OrigAmount: 500000, AccountDelta: -500000, ToAccountDelta: ptr(int64(500000)), CreatedAt: "2026-11-01T05:00:00Z",
	}
	l := ledgerOf(1, opening(500000), bought)
	s, _ := openTestStore(t)
	statement := Statement{EndingDate: "2026-11-30", EndingBalanceMilli: ptr(int64(100000)), Lines: []StatementLine{line("2026-11-10", "交割款", 100000)}}
	draft, err := s.StartSession(StartInput{Statement: statement, Ledger: l, Now: testNow})
	if err != nil {
		t.Fatal(err)
	}
	unknown := l
	unknown.Accounts = nil
	archived := l
	archived.Accounts = map[string]rules.PaymentAccount{invest.ID: {ID: invest.ID, Kind: rules.AccountInvestment, Currency: rules.HomeCurrency, SettlementAccountID: bank.ID, Archived: true}}
	elsewhere := l
	elsewhere.Accounts = map[string]rules.PaymentAccount{invest.ID: {ID: invest.ID, Kind: rules.AccountInvestment, Currency: rules.HomeCurrency, SettlementAccountID: cash.ID}}
	sale := NewTx{Kind: rules.KindTransfer, OtherAccountID: invest.ID, OtherAmountMilli: ptr(int64(80000))}
	costless, negative := sale, sale
	costless.OtherAmountMilli, negative.OtherAmountMilli = nil, ptr(int64(-1))
	for name, tc := range map[string]struct {
		l  LedgerState
		tx NewTx
	}{"沒有成本": {l, costless}, "成本是負數": {l, negative}, "帳戶不明": {unknown, sale}, "帳戶已封存": {archived, sale}, "別的交割帳戶": {elsewhere, sale}} {
		if _, err := decide(s, tc.l, "line-001", ResolutionInput{Action: ActionAddTx, NewTx: &tc.tx}); !errors.Is(err, ErrInvalidResolution) {
			t.Errorf("%s：得到 %v，要 ErrInvalidResolution", name, err)
		}
		forged := draft.clone()
		forged.Items[0].Status = StatusResolved
		forged.Items[0].Resolution = &Resolution{Action: ActionAddTx, TxID: "forged", NewTx: &tc.tx}
		forged.Items[0].Expected = &TxSnapshot{Kind: rules.KindTransfer, Date: "2026-11-10", AccountDelta: 100000}
		if got, err := forged.CheckBalanceAssertion(tc.l, CommitOptions{}); err == nil {
			t.Errorf("%s：餘額斷言得到 %+v，要錯誤", name, got)
		}
	}
	got := resolved(t, s, l, "line-001", ResolutionInput{Action: ActionAddTx, NewTx: &sale})
	assertion, err := got.CheckBalanceAssertion(l, CommitOptions{})
	if err != nil || !assertion.Matched {
		t.Errorf("餘額斷言 = %+v（%v）", assertion, err)
	}
	changes, err := got.BuildCommitChanges(l, CommitOptions{Now: testNow, Nicknames: &nicknames})
	if err != nil {
		t.Fatal(err)
	}
	if e := changes[0].(rules.NewTransaction).Entry.(rules.Transfer); e.FromAccountID != invest.ID || e.Amount != 80000 || e.ToAmount != 100000 {
		t.Errorf("賣出 = %+v", e)
	}
	settings := rules.DefaultSettings()
	settings.PaymentAccounts = []rules.PaymentAccount{bank, cash, invest}
	replayed, err := rules.Replay(l.Version, settings, l.Rows)
	if err != nil {
		t.Fatal(err)
	}
	written, err := replayed.Assemble(rules.AssembleInput{Changes: changes, Now: testNow})
	if err != nil {
		t.Fatal(err)
	}
	if after := replayed.Apply(written, 2); after.BookBalance(bank.ID) != 100000 || after.BookBalance(invest.ID) != 420000 {
		t.Errorf("寫入後銀行餘額 %d、投資成本 %d，要 100000 和 420000", after.BookBalance(bank.ID), after.BookBalance(invest.ID))
	}
}

func TestBalanceAssertionUsesWhatSettlementActuallyWrites(t *testing.T) {
	t.Parallel()
	l := ledgerOf(1, opening(500000), estimate("yen", "2026-11-05", 1000000, 200000))
	s, _ := openTestStore(t)
	statement := Statement{EndingDate: "2026-11-30", EndingBalanceMilli: ptr(int64(290000)), Lines: []StatementLine{line("2026-11-05", "JR EAST", -210000)}}
	if _, err := s.StartSession(StartInput{Statement: statement, Ledger: l, Now: testNow}); err != nil {
		t.Fatal(err)
	}
	got := resolved(t, s, l, "line-001", ResolutionInput{Action: ActionSettleFX, TxID: "yen"})
	if a, err := got.CheckBalanceAssertion(l, CommitOptions{SettleHome: settleStub}); err != nil || !a.Matched {
		t.Errorf("餘額斷言 = %+v（%v）", a, err)
	}
	for name, settle := range map[string]SettleHome{
		"沒有核銷":    keepEntry,
		"核銷成別的金額": func(e rules.Entry, home int64) (rules.Entry, error) { return settleStub(e, home+1000) },
		"改了原幣金額": func(e rules.Entry, home int64) (rules.Entry, error) {
			settled, err := settleStub(e, home)
			expense := settled.(rules.Expense)
			expense.Amount++
			return expense, err
		},
	} {
		opts := CommitOptions{Now: testNow, SettleHome: settle, AllowBalanceMismatch: true}
		if a, err := got.CheckBalanceAssertion(l, opts); err == nil {
			t.Errorf("%s：餘額斷言得到 %+v，要錯誤", name, a)
		}
		if changes, err := got.BuildCommitChanges(l, opts); !errors.Is(err, ErrInvalidResolution) || len(changes) != 0 {
			t.Errorf("%s：產生 %+v（%v）", name, changes, err)
		}
	}
}

func TestExchangeBackfillNeedsTheOtherAmount(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	l := ledgerOf(1)
	start(t, s, l, line("2026-11-10", "換匯", -21000), line("2026-11-11", "換回", 20000))
	exchange := NewTx{Kind: rules.KindTransfer, OtherAccountID: yen.ID}
	if _, err := decide(s, l, "line-001", ResolutionInput{Action: ActionAddTx, NewTx: &exchange}); !errors.Is(err, ErrInvalidResolution) {
		t.Errorf("沒有外幣金額時得到 %v", err)
	}
	exchange.OtherAmountMilli = ptr(int64(100000))
	resolved(t, s, l, "line-001", ResolutionInput{Action: ActionAddTx, NewTx: &exchange})
	got := resolved(t, s, l, "line-002", ResolutionInput{Action: ActionAddTx, NewTx: &exchange})
	for i, want := range []TxSnapshot{{AccountDelta: -21000, PeerDelta: 100000}, {AccountDelta: 20000, PeerDelta: -100000}} {
		if e := got.Items[i].Expected; e.AccountDelta != want.AccountDelta || e.PeerDelta != want.PeerDelta {
			t.Errorf("第 %d 筆兌換 = %+v，要 %+v", i+1, e, want)
		}
	}
}

func TestCommitRejectsASwappedLedgerWithTheSameVersion(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	l := ledgerOf(1, spend("a", "2026-11-05", 90000), spend("b", "2026-11-08", 1000))
	got := start(t, s, l, line("2026-11-05", "晚餐", -90000))
	if _, err := got.BuildCommitChanges(l, CommitOptions{Now: testNow}); err != nil {
		t.Fatal(err)
	}
	elsewhere := spend("a", "2026-11-05", 90000)
	elsewhere.MerchantID, elsewhere.Item, elsewhere.UpdatedAt = ptr("b"), "晚餐", "2026-11-06T04:00:00Z"
	for name, swapped := range map[string]LedgerState{
		"配對的交易換了店家和品項": ledgerOf(1, elsewhere, spend("b", "2026-11-08", 1000)),
		"配對的交易消失":      ledgerOf(1, spend("b", "2026-11-08", 1000)),
		"配對的交易改了":      ledgerOf(1, spend("a", "2026-11-06", 90000), spend("b", "2026-11-08", 1000)),
		"多了同額的交易":      ledgerOf(1, spend("a", "2026-11-05", 90000), spend("b", "2026-11-08", 1000), spend("c", "2026-11-05", 90000)),
		"別的交易改了金額":     ledgerOf(1, spend("a", "2026-11-05", 90000), spend("b", "2026-11-08", 2000)),
	} {
		if _, err := got.BuildCommitChanges(swapped, CommitOptions{Now: testNow}); !errors.Is(err, ErrStaleSession) {
			t.Errorf("%s：得到 %v，要 ErrStaleSession", name, err)
		}
		if _, err := decide(s, swapped, "line-001", ResolutionInput{Action: ActionIgnore}); !errors.Is(err, ErrStaleSession) {
			t.Errorf("%s：ResolveItem 得到 %v，要 ErrStaleSession", name, err)
		}
	}
	unchecked := got.clone()
	gone := ledgerOf(1)
	unchecked.LedgerDigest = gone.digest()
	if _, err := unchecked.BuildCommitChanges(gone, CommitOptions{Now: testNow}); !errors.Is(err, ErrStaleSession) {
		t.Errorf("配對的交易不存在時得到 %v", err)
	}
}

func TestCommitSessionRejectsADraftThatChangedMeanwhile(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	l := ledgerOf(1)
	start(t, s, l, line("2026-11-05", "晚餐", -90000))
	prepared := resolved(t, s, l, "line-001", ResolutionInput{Action: ActionAddTx, NewTx: &NewTx{Kind: rules.KindExpense, SubcategoryID: "dinner"}})
	current := resolved(t, s, l, "line-001", ResolutionInput{Action: ActionIgnore})
	if current.SessionID != prepared.SessionID || current.Revision != prepared.Revision+1 {
		t.Errorf("識別碼和修訂版 = %s/%d → %s/%d", prepared.SessionID, prepared.Revision, current.SessionID, current.Revision)
	}
	if err := s.CommitSession(prepared, testNow); !errors.Is(err, ErrSessionConflict) {
		t.Errorf("草稿改過後得到 %v，要 ErrSessionConflict", err)
	}
	if h, err := s.History(bank.ID); err != nil || len(h.Entries) != 0 {
		t.Errorf("被拒絕的提交寫了歷史 %+v（%v）", h.Entries, err)
	}
	if err := s.AbortSession(bank.ID); err != nil {
		t.Fatal(err)
	}
	replaced := start(t, s, l, line("2026-11-05", "晚餐", -90000))
	resolved(t, s, l, "line-001", ResolutionInput{Action: ActionIgnore})
	replaced.SessionID, replaced.Revision = prepared.SessionID, prepared.Revision
	if err := s.CommitSession(replaced, testNow); !errors.Is(err, ErrSessionConflict) {
		t.Errorf("換了新草稿後得到 %v，要 ErrSessionConflict", err)
	}
	if err := commit(s); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentDecisionsDoNotOverwriteEachOther(t *testing.T) {
	t.Parallel()
	s, dir := openTestStore(t)
	l := ledgerOf(1)
	const n = 20
	lines := make([]StatementLine, n)
	for i := range lines {
		lines[i] = line("2026-11-05", "晚餐", -int64(i+1)*1000)
	}
	first := start(t, s, l, lines...)
	errs := make(chan error, n)
	for _, it := range first.Items {
		go func() {
			other, err := OpenStore(dir, EnvTest)
			if err == nil {
				err = ErrSessionConflict
			}
			for errors.Is(err, ErrSessionConflict) {
				_, err = decide(other, l, it.ID, ResolutionInput{Action: ActionIgnore})
			}
			errs <- err
		}()
	}
	for range n {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	got, err := s.Session(bank.ID)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(statuses(got), StatusPending) || got.Revision != first.Revision+n {
		t.Errorf("狀態 = %v、修訂版 %d，要全部忽略而且是 %d", statuses(got), got.Revision, first.Revision+n)
	}
}

func TestRefreshReleasesStaleMatchesBeforeCheckingBackfills(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	l := ledgerOf(1, spend("a", "2026-11-05", 90000))
	draft := start(t, s, l, line("2026-11-05", "晚餐", -95000), line("2026-11-05", "午餐", -90000))
	if want := []ItemStatus{StatusPending, StatusMatchedAuto}; !slices.Equal(statuses(draft), want) {
		t.Fatalf("狀態 = %v，要 %v", statuses(draft), want)
	}
	resolved(t, s, l, "line-001", ResolutionInput{Action: ActionAddTx, NewTx: &NewTx{Kind: rules.KindExpense, SubcategoryID: "dinner"}})
	fresh := ledgerOf(2, spend("a", "2026-11-05", 95000), spend("b", "2026-11-05", 90000))
	got, err := s.RefreshSession(fresh)
	if err != nil {
		t.Fatal(err)
	}
	if it := got.Items[0]; it.Status != StatusPending || !it.Invalidated || !slices.Equal(it.ExactTxIDs, []string{"a"}) {
		t.Errorf("補記 = %+v，要退回待確認並列出 a", it)
	}
	if it := got.Items[1]; it.Status != StatusMatchedAuto || it.Resolution.TxID != "b" {
		t.Errorf("自動配對 = %+v，要改配 b", it)
	}
	if changes, err := got.BuildCommitChanges(fresh, CommitOptions{Now: testNow, Nicknames: &nicknames}); !errors.Is(err, ErrPendingItems) || len(changes) != 0 {
		t.Errorf("產生 %+v（%v），要 ErrPendingItems", changes, err)
	}
}

func TestRefreshRechecksDecisionsAfterAnotherOneIsReleased(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	l := ledgerOf(1, spend("a", "2026-11-05", 90000), spend("b", "2026-11-05", 80000))
	start(t, s, l, line("2026-11-05", "晚餐", -95000), line("2026-11-05", "點心", -85000))
	resolved(t, s, l, "line-001", ResolutionInput{Action: ActionAdjustAmount, TxID: "a"})
	resolved(t, s, l, "line-002", ResolutionInput{Action: ActionAdjustAmount, TxID: "b"})
	got, err := s.RefreshSession(ledgerOf(2, spend("a", "2026-11-05", 85000), spend("b", "2026-11-05", 80000)))
	if err != nil {
		t.Fatal(err)
	}
	if want := []ItemStatus{StatusPending, StatusPending}; !slices.Equal(statuses(got), want) || !slices.Equal(got.Items[1].ExactTxIDs, []string{"a"}) {
		t.Errorf("狀態 = %v、精確配對 = %v，要都退回待確認並列出 a", statuses(got), got.Items[1].ExactTxIDs)
	}
}
