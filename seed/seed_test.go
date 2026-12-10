package seed_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/seed"
)

var today = time.Date(2026, 11, 12, 9, 0, 0, 0, time.FixedZone("Asia/Taipei", 8*60*60))

func populateStore(t *testing.T) (*ledger.Store, seed.Summary) {
	t.Helper()
	defaults := rules.DefaultSettings()
	store, err := ledger.Open(context.Background(), filepath.Join(t.TempDir(), "seed.db"), ledger.OpenOptions{Defaults: &defaults})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	sum, err := seed.Populate(context.Background(), store, today)
	if err != nil {
		t.Fatalf("寫入種子資料失敗：%v", err)
	}
	return store, sum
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

func TestSeedPopulatesAllFourAccountsFiveMethodsRecurringBudgetForeignAndCashCount(t *testing.T) {
	ctx := context.Background()
	store, sum := populateStore(t)
	if sum.Commits < 20 || sum.Transactions < 200 || sum.LedgerVersion <= 0 {
		t.Fatalf("種子摘要不合理：%+v", sum)
	}

	settings, err := store.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	accountKinds := map[rules.AccountKind]bool{}
	for _, a := range settings.PaymentAccounts {
		accountKinds[a.Kind] = true
	}
	for _, kind := range []rules.AccountKind{rules.AccountCash, rules.AccountBank, rules.AccountICCard, rules.AccountInvestment} {
		if !accountKinds[kind] {
			t.Errorf("種子資料缺少帳戶種類 %q", kind)
		}
	}

	if settings.Budget.Total <= 0 || len(settings.Budget.ByCategory) == 0 {
		t.Errorf("種子資料缺少預算：%+v", settings.Budget)
	}
	recurring, err := store.RecurringList(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(recurring) == 0 {
		t.Fatal("種子資料缺少定期交易")
	}

	txs, err := store.RecentTransactions(ctx, "", 2000)
	if err != nil {
		t.Fatal(err)
	}
	if len(txs) < 200 || len(txs) >= 1500 {
		t.Errorf("種子資料有 %d 筆存活非期初交易，要數百筆", len(txs))
	}

	archived := map[string]bool{}
	for _, c := range settings.Categories {
		if c.Archived {
			archived[c.ID] = true
		}
	}
	methods := map[rules.PaymentMethod]bool{}
	covered := map[string]bool{}
	for _, tv := range txs {
		tx := tv.Row
		if tx.Date > today.Format(time.DateOnly) {
			t.Errorf("交易 %s 的交易日 %s 在今天之後", tx.ID, tx.Date)
		}
		if tx.PaymentMethod != nil {
			methods[*tx.PaymentMethod] = true
		}
		foreign := tx.OrigCurrency != rules.HomeCurrency
		covered["外幣自有市場匯率"] = covered["外幣自有市場匯率"] || (foreign && tx.MarketRate != nil && !tx.IsEstimate && tx.Kind == rules.KindExpense)
		covered["依市場匯率估算"] = covered["依市場匯率估算"] || (tx.IsEstimate && tx.MarketRate != nil)
		covered["電子支付付外幣"] = covered["電子支付付外幣"] || (foreign && tx.PaymentMethod != nil && *tx.PaymentMethod == rules.MethodEPay && !tx.IsEstimate)
		covered["待補算"] = covered["待補算"] || tx.PendingFill
		covered["兌換"] = covered["兌換"] || (tx.Kind == rules.KindTransfer && tx.SubcategoryID != nil && *tx.SubcategoryID == rules.FxGainLossID)
		covered["投資賣出"] = covered["投資賣出"] || (tx.Kind == rules.KindTransfer && tx.SubcategoryID != nil && *tx.SubcategoryID == rules.InvestGainLossID)
		covered["盤點"] = covered["盤點"] || tx.Kind == rules.KindCashCount
		covered["重算盤點"] = covered["重算盤點"] || (tx.Kind == rules.KindCashCount && tx.UpdatedAt != tx.CreatedAt)
		covered["定期產生交易"] = covered["定期產生交易"] || tx.RecurringID != nil
		covered["店家"] = covered["店家"] || tx.MerchantID != nil
		covered["標籤"] = covered["標籤"] || len(tx.TagIDs) > 0
		covered["修改"] = covered["修改"] || (tx.UpdatedAt != tx.CreatedAt && tx.Kind != rules.KindCashCount)
		covered["封存的主類別底下有交易"] = covered["封存的主類別底下有交易"] || archived[tv.CategoryID]
	}
	for _, m := range []rules.PaymentMethod{rules.MethodCash, rules.MethodCard, rules.MethodRemit, rules.MethodEPay, rules.MethodTap} {
		if !methods[m] {
			t.Errorf("種子資料缺少付款方式 %q", m)
		}
	}
	for _, what := range []string{
		"外幣自有市場匯率", "依市場匯率估算", "電子支付付外幣", "待補算", "兌換",
		"投資賣出", "盤點", "重算盤點", "定期產生交易", "店家", "標籤", "修改", "封存的主類別底下有交易",
	} {
		if !covered[what] {
			t.Errorf("種子資料缺少%s", what)
		}
	}

	pending, err := store.PendingRateKeys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) == 0 {
		t.Error("種子資料缺少待補算匯率")
	}

	accountsData, err := store.Accounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(accountsData.CashAndBank) == 0 || len(accountsData.Foreign) == 0 || len(accountsData.ICCard) == 0 || len(accountsData.Investment) == 0 {
		t.Errorf("付款帳戶分類有缺：cash/bank=%d foreign=%d ic=%d invest=%d",
			len(accountsData.CashAndBank), len(accountsData.Foreign), len(accountsData.ICCard), len(accountsData.Investment))
	}

	budgetStatus, err := store.BudgetStatus(ctx, today.Format("2006-01"), today.Format(time.DateOnly))
	if err != nil {
		t.Fatal(err)
	}
	if budgetStatus.TotalLimit != settings.Budget.Total {
		t.Errorf("預算上限 %d，要 %d", budgetStatus.TotalLimit, settings.Budget.Total)
	}
}
