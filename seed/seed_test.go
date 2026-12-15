package seed_test

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/seed"
)

var today = time.Date(2026, 11, 12, 9, 0, 0, 0, time.FixedZone("Asia/Taipei", 8*60*60))

func populateStoreAt(t *testing.T, now time.Time) (*ledger.Store, seed.Summary) {
	t.Helper()
	defaults := rules.DefaultSettings()
	store, err := ledger.Open(context.Background(), filepath.Join(t.TempDir(), "seed.db"), ledger.OpenOptions{Defaults: &defaults})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	sum, err := seed.Populate(context.Background(), store, now)
	if err != nil {
		t.Fatalf("寫入種子資料失敗：%v", err)
	}
	return store, sum
}

func populateStore(t *testing.T) (*ledger.Store, seed.Summary) {
	t.Helper()
	return populateStoreAt(t, today)
}

func TestDefaultsAreTheDefaultCategories(t *testing.T) {
	d := seed.DefaultSettings()
	if len(d.Categories) != 13 || len(d.Subcategories) != 35 {
		t.Fatalf("讀到 %d 個主類別、%d 個子類別，要 13 和 35", len(d.Categories), len(d.Subcategories))
	}
	wantSystem := map[string]bool{
		rules.FxGainLossID:        false,
		rules.UnrecordedExpenseID: false,
		rules.InvestGainLossID:    false,
	}
	for _, s := range d.Subcategories {
		if s.ID == "salary" && s.Kind != rules.KindIncome {
			t.Errorf("薪資的種類是 %q，要跟著主類別薪水是 income", s.Kind)
		}
		if _, ok := wantSystem[s.ID]; ok && s.IsSystem {
			wantSystem[s.ID] = true
		}
	}
	for id, found := range wantSystem {
		if !found {
			t.Errorf("缺少系統子類別 %s", id)
		}
	}
}

func TestSeedPopulatesComprehensiveDemoFeatures(t *testing.T) {
	ctx := context.Background()
	store, sum := populateStore(t)
	if sum.Commits < 40 || sum.Transactions < 800 || sum.LedgerVersion <= 0 {
		t.Fatalf("種子摘要不合理：%+v", sum)
	}

	settings, err := store.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	accountKinds := map[rules.AccountKind]bool{}
	archivedAccounts := map[string]bool{}
	var hasForeignIC bool
	for _, a := range settings.PaymentAccounts {
		accountKinds[a.Kind] = true
		if a.Archived {
			archivedAccounts[a.ID] = true
		}
		if a.Kind == rules.AccountICCard && a.Currency != rules.HomeCurrency {
			hasForeignIC = true
		}
	}
	for _, kind := range []rules.AccountKind{rules.AccountCash, rules.AccountBank, rules.AccountICCard, rules.AccountInvestment} {
		if !accountKinds[kind] {
			t.Errorf("種子資料缺少帳戶種類 %q", kind)
		}
	}
	if !hasForeignIC {
		t.Error("種子資料缺少外幣電子票證帳戶")
	}

	if settings.Budget.Total <= 0 || len(settings.Budget.ByCategory) < 5 {
		t.Errorf("種子資料缺少預算：%+v", settings.Budget)
	}

	recurring, err := store.RecurringList(ctx)
	if err != nil {
		t.Fatal(err)
	}
	recFreqs := map[rules.RecurringFreq]bool{}
	recKinds := map[rules.Kind]bool{}
	recEnds := map[rules.RecurringEndKind]bool{}
	var recActive, recStopped bool
	for _, r := range recurring {
		recFreqs[r.Freq] = true
		recKinds[r.Kind] = true
		recEnds[r.EndKind] = true
		if r.Stopped {
			recStopped = true
		} else {
			recActive = true
		}
	}
	for _, f := range []rules.RecurringFreq{rules.FreqWeekly, rules.FreqMonthly, rules.FreqYearly} {
		if !recFreqs[f] {
			t.Errorf("定期交易缺少週期 %q", f)
		}
	}
	for _, k := range []rules.Kind{rules.KindExpense, rules.KindIncome, rules.KindTransfer} {
		if !recKinds[k] {
			t.Errorf("定期交易缺少交易種類 %q", k)
		}
	}
	for _, ek := range []rules.RecurringEndKind{rules.EndNever, rules.EndUntil, rules.EndCount} {
		if !recEnds[ek] {
			t.Errorf("定期交易缺少結束條件 %q", ek)
		}
	}
	if !recActive || !recStopped {
		t.Errorf("定期交易應同時包含進行中與已停止：active=%v stopped=%v", recActive, recStopped)
	}

	txs, err := store.RecentTransactions(ctx, "", 5000)
	if err != nil {
		t.Fatal(err)
	}
	if len(txs) < 800 || len(txs) >= 4000 {
		t.Errorf("種子資料有 %d 筆存活非期初交易，預期 800 到 3999 筆", len(txs))
	}

	archivedCats := map[string]bool{}
	for _, c := range settings.Categories {
		if c.Archived {
			archivedCats[c.ID] = true
		}
	}
	archivedSubs := map[string]bool{}
	usedSubs := map[string]bool{}
	for _, s := range settings.Subcategories {
		if s.Archived {
			archivedSubs[s.ID] = true
		}
	}

	scenarios := []struct {
		name  string
		match func(view.TransactionView) bool
	}{
		{"外幣自有市場匯率", func(tv view.TransactionView) bool {
			tx := tv.Row
			return tx.OrigCurrency != rules.HomeCurrency && tx.MarketRate != nil && !tx.IsEstimate && tx.Kind == rules.KindExpense
		}},
		{"依市場匯率估算", func(tv view.TransactionView) bool {
			tx := tv.Row
			return tx.IsEstimate && tx.MarketRate != nil && tx.Kind == rules.KindExpense
		}},
		{"外幣估算收入", func(tv view.TransactionView) bool {
			tx := tv.Row
			return tx.IsEstimate && tx.MarketRate != nil && tx.Kind == rules.KindIncome
		}},
		{"外幣帳戶收入", func(tv view.TransactionView) bool {
			tx := tv.Row
			return tx.OrigCurrency != rules.HomeCurrency && !tx.IsEstimate && tx.MarketRate != nil && tx.Kind == rules.KindIncome
		}},
		{"電子支付付外幣", func(tv view.TransactionView) bool {
			tx := tv.Row
			return tx.OrigCurrency != rules.HomeCurrency && tx.PaymentMethod != nil && *tx.PaymentMethod == rules.MethodEPay && !tx.IsEstimate
		}},
		{"待補算", func(tv view.TransactionView) bool { return tv.Row.PendingFill }},
		{"已補算估算交易", func(tv view.TransactionView) bool {
			tx := tv.Row
			return tx.IsEstimate && !tx.PendingFill && tx.MarketRate != nil && tx.UpdatedAt != tx.CreatedAt
		}},
		{"退款", func(tv view.TransactionView) bool { return tv.Row.Kind == rules.KindExpense && tv.Row.OrigAmount < 0 }},
		{"兌換台幣換外幣", func(tv view.TransactionView) bool {
			tx := tv.Row
			return tx.Kind == rules.KindTransfer && tx.SubcategoryID != nil && *tx.SubcategoryID == rules.FxGainLossID && tx.OrigCurrency == rules.HomeCurrency
		}},
		{"兌換外幣換台幣", func(tv view.TransactionView) bool {
			tx := tv.Row
			return tx.Kind == rules.KindTransfer && tx.SubcategoryID != nil && *tx.SubcategoryID == rules.FxGainLossID && tx.OrigCurrency != rules.HomeCurrency
		}},
		{"投資獲利賣出", func(tv view.TransactionView) bool {
			tx := tv.Row
			return tx.Kind == rules.KindTransfer && tx.SubcategoryID != nil && *tx.SubcategoryID == rules.InvestGainLossID && tx.SubcatAmount > 0
		}},
		{"投資虧損賣出", func(tv view.TransactionView) bool {
			tx := tv.Row
			return tx.Kind == rules.KindTransfer && tx.SubcategoryID != nil && *tx.SubcategoryID == rules.InvestGainLossID && tx.SubcatAmount < 0
		}},
		{"盤點", func(tv view.TransactionView) bool { return tv.Row.Kind == rules.KindCashCount }},
		{"零差額盤點", func(tv view.TransactionView) bool {
			tx := tv.Row
			return tx.Kind == rules.KindCashCount && tx.OrigAmount == 0 && tx.SubcategoryID == nil
		}},
		{"外幣盤點", func(tv view.TransactionView) bool {
			tx := tv.Row
			return tx.Kind == rules.KindCashCount && tx.OrigCurrency != rules.HomeCurrency
		}},
		{"重算盤點", func(tv view.TransactionView) bool {
			tx := tv.Row
			return tx.Kind == rules.KindCashCount && tx.UpdatedAt != tx.CreatedAt
		}},
		{"定期產生交易", func(tv view.TransactionView) bool { return tv.Row.RecurringID != nil }},
		{"店家", func(tv view.TransactionView) bool { return tv.Row.MerchantID != nil }},
		{"標籤", func(tv view.TransactionView) bool { return len(tv.Row.TagIDs) > 0 }},
		{"多標籤", func(tv view.TransactionView) bool { return len(tv.Row.TagIDs) >= 2 }},
		{"備註", func(tv view.TransactionView) bool { return tv.Row.Note != nil && *tv.Row.Note != "" }},
		{"修改", func(tv view.TransactionView) bool {
			tx := tv.Row
			return tx.UpdatedAt != tx.CreatedAt && tx.Kind != rules.KindCashCount
		}},
		{"封存的主類別底下有交易", func(tv view.TransactionView) bool { return archivedCats[tv.CategoryID] }},
		{"封存的子類別底下有交易", func(tv view.TransactionView) bool {
			return tv.Row.SubcategoryID != nil && archivedSubs[*tv.Row.SubcategoryID]
		}},
		{"封存的帳戶底下有交易", func(tv view.TransactionView) bool { return archivedAccounts[tv.Row.AccountID] }},
	}

	methods := map[rules.PaymentMethod]bool{}
	covered := make([]bool, len(scenarios))
	liveByRecurring := map[string]int{}
	for _, tv := range txs {
		tx := tv.Row
		if tx.Date > today.Format(time.DateOnly) {
			t.Errorf("交易 %s 的交易日 %s 在今天之後", tx.ID, tx.Date)
		}
		if tx.PaymentMethod != nil {
			methods[*tx.PaymentMethod] = true
		}
		if tx.SubcategoryID != nil {
			usedSubs[*tx.SubcategoryID] = true
		}
		if tx.RecurringID != nil {
			liveByRecurring[*tx.RecurringID]++
		}
		for i, sc := range scenarios {
			if !covered[i] && sc.match(tv) {
				covered[i] = true
			}
		}
	}
	for _, m := range []rules.PaymentMethod{rules.MethodCash, rules.MethodCard, rules.MethodRemit, rules.MethodEPay, rules.MethodTap} {
		if !methods[m] {
			t.Errorf("種子資料缺少付款方式 %q", m)
		}
	}
	for _, s := range settings.Subcategories {
		if !usedSubs[s.ID] {
			t.Errorf("子類別 %s（%s）沒有任何交易", s.ID, s.Name)
		}
	}
	for i, sc := range scenarios {
		if !covered[i] {
			t.Errorf("種子資料缺少%s", sc.name)
		}
	}

	var hasSkippedRecurring bool
	for _, r := range recurring {
		if !r.Stopped && r.GeneratedCount > liveByRecurring[r.ID] {
			hasSkippedRecurring = true
		}
	}
	if !hasSkippedRecurring {
		t.Error("種子資料缺少跳過排定日的定期交易範例")
	}
	if n, err := store.GenerateDueRecurring(ctx, today.Format(time.DateOnly), today); err != nil || n != 0 {
		t.Errorf("重跑定期交易應不補回已跳過的排定日：n=%d err=%v", n, err)
	}

	pending, err := store.PendingRateKeys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) < 2 {
		t.Errorf("待補算匯率組數 = %d，要至少 2 組", len(pending))
	}

	accountsData, err := store.Accounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(accountsData.CashAndBank) == 0 || len(accountsData.Foreign) == 0 || len(accountsData.ICCard) < 2 || len(accountsData.Investment) == 0 || len(accountsData.Archived) == 0 {
		t.Errorf("付款帳戶分類有缺：cash/bank=%d foreign=%d ic=%d invest=%d archived=%d",
			len(accountsData.CashAndBank), len(accountsData.Foreign), len(accountsData.ICCard), len(accountsData.Investment), len(accountsData.Archived))
	}
	assertActiveBalancesPositive(t, today.Format(time.DateOnly), accountsData)
	for _, a := range accountsData.Archived {
		if a.Balance != 0 {
			t.Errorf("已封存的帳戶 %s 餘額 %d 應已結清為 0", a.Account.Name, a.Balance)
		}
	}

	budgetStatus, err := store.BudgetStatus(ctx, today.Format("2006-01"), today.Format(time.DateOnly))
	if err != nil {
		t.Fatal(err)
	}
	if budgetStatus.TotalLimit != settings.Budget.Total || budgetStatus.Remaining <= 0 || budgetStatus.DailyAvailable <= 0 {
		t.Errorf("總預算狀態不合理：%+v", budgetStatus)
	}
	var hasNormal, hasNear, hasOver bool
	for _, cb := range budgetStatus.ByCategory {
		switch {
		case cb.Percent >= 1.0:
			hasOver = true
		case cb.Percent >= 0.8:
			hasNear = true
		case cb.Spent > 0:
			hasNormal = true
		}
	}
	if !hasNormal || !hasNear || !hasOver {
		t.Errorf("主類別預算應同時呈現正常、警戒與超支：normal=%v near=%v over=%v (%+v)", hasNormal, hasNear, hasOver, budgetStatus.ByCategory)
	}

	streak, err := store.Streak(ctx, today.Format(time.DateOnly))
	if err != nil {
		t.Fatal(err)
	}
	if !streak.RecordedToday || streak.Days < 21 {
		t.Errorf("連續記帳狀態不理想：%+v", streak)
	}

	for _, sq := range []view.StatsQuery{
		{Tab: view.TabExpense, Period: view.PeriodMonth, Anchor: today.Format("2006-01")},
		{Tab: view.TabExpense, Period: view.PeriodSixMonth, Anchor: today.Format("2006-01")},
		{Tab: view.TabExpense, Period: view.PeriodYear, Anchor: today.Format("2006")},
		{Tab: view.TabIncome, Period: view.PeriodSixMonth, Anchor: today.Format("2006-01")},
		{Tab: view.TabBalance, Period: view.PeriodSixMonth, Anchor: today.Format("2006-01")},
	} {
		st, err := store.Stats(ctx, sq)
		if err != nil {
			t.Fatalf("Stats(%+v) 失敗：%v", sq, err)
		}
		if st.Total == 0 || st.PrevTotal == nil || *st.PrevTotal == 0 {
			t.Errorf("Stats(%+v) 缺少本期或前期比較：total=%d prev=%v", sq, st.Total, st.PrevTotal)
		}
	}
}

func TestSeedWorksOnMonthStartMidAndEnd(t *testing.T) {
	tz := time.FixedZone("Asia/Taipei", 8*60*60)
	for _, d := range []time.Time{
		time.Date(2026, 12, 1, 9, 0, 0, 0, tz),
		time.Date(2026, 12, 15, 22, 0, 0, 0, tz),
		time.Date(2026, 12, 31, 18, 0, 0, 0, tz),
	} {
		store, sum := populateStoreAt(t, d)
		if sum.Transactions < 800 {
			t.Errorf("%s 產生交易數 %d 過少", d.Format(time.DateOnly), sum.Transactions)
		}
		streak, err := store.Streak(context.Background(), d.Format(time.DateOnly))
		if err != nil || !streak.RecordedToday || streak.Days < 21 {
			t.Errorf("%s 連續記帳 %+v (%v)", d.Format(time.DateOnly), streak, err)
		}
		accountsData, err := store.Accounts(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		assertActiveBalancesPositive(t, d.Format(time.DateOnly), accountsData)
	}
}

func TestSeedIsDeterministicForSameCalendarDay(t *testing.T) {
	tz := time.FixedZone("Asia/Taipei", 8*60*60)
	s1, sum1 := populateStoreAt(t, time.Date(2026, 12, 15, 9, 15, 0, 0, tz))
	s2, sum2 := populateStoreAt(t, time.Date(2026, 12, 15, 21, 45, 30, 0, tz))
	if sum1 != sum2 {
		t.Fatalf("同日不同時刻摘要不同：%#v vs %#v", sum1, sum2)
	}
	tx1, err := s1.RecentTransactions(context.Background(), "", 5000)
	if err != nil {
		t.Fatal(err)
	}
	tx2, err := s2.RecentTransactions(context.Background(), "", 5000)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(tx1, tx2) {
		t.Fatal("同日不同時刻產生的交易內容不同")
	}
}

func assertActiveBalancesPositive(t *testing.T, label string, accountsData view.AccountsData) {
	t.Helper()
	for _, list := range [][]view.AccountSummary{accountsData.CashAndBank, accountsData.Foreign, accountsData.ICCard, accountsData.Investment} {
		for _, a := range list {
			if a.Balance <= 0 {
				t.Errorf("%s 帳戶 %s（%s）餘額 %d 應為正數", label, a.Account.Name, a.Account.Currency, a.Balance)
			}
		}
	}
}
