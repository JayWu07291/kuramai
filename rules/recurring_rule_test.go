package rules_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func rent() rules.RecurringRule {
	r := monthly("2026-11-01", 1, 1)
	r.ID, r.Kind, r.SubcategoryID, r.AccountID, r.PaymentMethod, r.Item, r.Amount, r.Currency = "rent", rules.KindExpense, "lunch", "post", rules.MethodRemit, "房租", 100*yen, "TWD"
	return r
}

func recurringSettings(rs ...rules.RecurringRule) rules.Settings {
	s := testSettings()
	s.Categories = []rules.Category{{ID: "food", Kind: rules.KindExpense, Name: "飲食", Icon: "utensils"}}
	for i := range s.Subcategories {
		if s.Subcategories[i].ID == "lunch" {
			s.Subcategories[i].CategoryID, s.Subcategories[i].Name, s.Subcategories[i].Icon, s.Subcategories[i].Swatch = "food", "午餐", "utensils", 1
		}
	}
	s.RecurringRules = rs
	return s
}

func ruleOf(t *testing.T, l rules.Ledger, id string) rules.RecurringRule {
	t.Helper()
	for _, r := range l.Settings().RecurringRules {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("找不到定期交易 %s", id)
	return rules.RecurringRule{}
}

func TestRecurringRuleAcceptsExpenseIncomeAndSameCurrencyTransfer(t *testing.T) {
	t.Parallel()
	income := rent()
	income.Kind, income.SubcategoryID, income.PaymentMethod = rules.KindIncome, "salary", ""
	transfer := rent()
	transfer.Kind, transfer.SubcategoryID, transfer.PaymentMethod, transfer.AccountID, transfer.ToAccountID, transfer.Currency = rules.KindTransfer, "", "", "esun-jpy", "cash-jpy", "JPY"
	for name, r := range map[string]rules.RecurringRule{"支出": rent(), "收入": income, "同幣別轉帳": transfer} {
		t.Run(name, func(t *testing.T) {
			if err := assemble(ledgerOf(t, recurringSettings()), rules.SaveRecurringRule{Rule: r}); err != nil {
				t.Errorf("被擋下：%v", err)
			}
		})
	}
}

func TestRecurringRuleRejectsTheseRules(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		change func(*rules.RecurringRule)
		code   rules.ErrorCode
	}{
		"台幣銀行用電子支付付外幣": {func(r *rules.RecurringRule) { r.PaymentMethod, r.Currency = rules.MethodEPay, "JPY" }, rules.CodeInvalidPaymentMethod},
		"轉帳到投資帳戶": {func(r *rules.RecurringRule) {
			r.Kind, r.SubcategoryID, r.PaymentMethod, r.ToAccountID = rules.KindTransfer, "", "", "broker"
		}, rules.CodeInvalidPaymentAccount},
		"不同幣別轉帳": {func(r *rules.RecurringRule) {
			r.Kind, r.SubcategoryID, r.PaymentMethod, r.ToAccountID = rules.KindTransfer, "", "", "cash-jpy"
		}, rules.CodeCurrencyMismatch},
		"盤點":       {func(r *rules.RecurringRule) { r.Kind = rules.KindCashCount }, rules.CodeInvalidRecurring},
		"間隔是 0":    {func(r *rules.RecurringRule) { r.Interval = 0 }, rules.CodeInvalidRecurring},
		"沒有選日期":    {func(r *rules.RecurringRule) { r.MonthDays = nil }, rules.CodeInvalidRecurring},
		"日期是 32":   {func(r *rules.RecurringRule) { r.MonthDays = []int{32} }, rules.CodeInvalidRecurring},
		"迄日早於開始日":  {func(r *rules.RecurringRule) { r.EndKind, r.EndDate = rules.EndUntil, "2026-10-31" }, rules.CodeInvalidRecurring},
		"次數是 0":    {func(r *rules.RecurringRule) { r.EndKind = rules.EndCount }, rules.CodeInvalidRecurring},
		"開始日格式不對":  {func(r *rules.RecurringRule) { r.StartDate = "2026/11/01" }, rules.CodeInvalidDate},
		"早於帳戶的開帳日": {func(r *rules.RecurringRule) { r.StartDate = "2026-10-31" }, rules.CodeBeforeOpeningDate},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, l := send(t, ledgerOf(t, recurringSettings()), newTx(rules.OpeningTxID("post"), rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "post"}))
			r := rent()
			c.change(&r)
			assertInputError(t, assemble(l, rules.SaveRecurringRule{Rule: r}), c.code, "")
		})
	}
}

func TestGeneratingTransactionsAdvancesTheRuleCursor(t *testing.T) {
	t.Parallel()
	l := ledgerOf(t, recurringSettings(rent()))
	c, l := send(t, l,
		rules.NewTransaction{TxID: "a", Entry: expense("2026-12-01", "lunch", "post", 100*yen), RecurringID: "rent", ScheduledDate: "2026-12-01"},
		rules.NewTransaction{TxID: "b", Entry: expense("2026-11-01", "lunch", "post", 100*yen), RecurringID: "rent", ScheduledDate: "2026-11-01"},
	)
	if len(c.Rows.RecurringRules) != 1 {
		t.Fatalf("寫入 %d 條定期交易，要 1 條", len(c.Rows.RecurringRules))
	}
	if r := ruleOf(t, l, "rent"); r.LastGenerated != "2026-12-01" || r.GeneratedCount != 2 {
		t.Errorf("游標是 %s／%d，要 2026-12-01／2", r.LastGenerated, r.GeneratedCount)
	}
}

func TestSavingANewRuleAndGeneratingInOneCommitAdvancesTheCursor(t *testing.T) {
	t.Parallel()
	_, l := send(t, ledgerOf(t, recurringSettings()),
		rules.NewTransaction{TxID: "a", Entry: expense("2026-11-01", "lunch", "post", 100*yen), RecurringID: "rent", ScheduledDate: "2026-11-01"},
		rules.SaveRecurringRule{Rule: rent()},
	)
	if r := ruleOf(t, l, "rent"); r.LastGenerated != "2026-11-01" || r.GeneratedCount != 1 {
		t.Errorf("游標是 %s／%d，要 2026-11-01／1", r.LastGenerated, r.GeneratedCount)
	}
}

func TestEditingARuleKeepsTheCursorAndStopState(t *testing.T) {
	t.Parallel()
	old := rent()
	old.LastGenerated, old.GeneratedCount, old.Stopped, old.ResumedFrom = "2026-12-01", 2, true, "2026-11-15"
	edited := rent()
	edited.Amount = 200 * yen
	_, l := send(t, ledgerOf(t, recurringSettings(old)), rules.SaveRecurringRule{Rule: edited})
	r := ruleOf(t, l, "rent")
	if r.Amount != 200*yen || r.LastGenerated != "2026-12-01" || r.GeneratedCount != 2 || !r.Stopped || r.ResumedFrom != "2026-11-15" {
		t.Errorf("修改後是 %+v，要新金額和原游標", r)
	}
}

func TestEditingAGeneratedTransactionKeepsItsRecurringKey(t *testing.T) {
	t.Parallel()
	_, l := send(t, ledgerOf(t, recurringSettings(rent())),
		rules.NewTransaction{TxID: "a", Entry: expense("2026-11-01", "lunch", "post", 100*yen), RecurringID: "rent", ScheduledDate: "2026-11-01"})
	_, l = send(t, l, rules.EditTransaction{TxID: "a", Entry: expense("2026-11-03", "lunch", "post", 150*yen)})
	row := rowOf(t, l, "a")
	if row.RecurringID == nil || *row.RecurringID != "rent" || row.ScheduledDate == nil || *row.ScheduledDate != "2026-11-01" {
		t.Errorf("修改後的定期鍵是 %v／%v，要 rent／2026-11-01", row.RecurringID, row.ScheduledDate)
	}
}

func TestStoppingAndResumingARule(t *testing.T) {
	t.Parallel()
	_, l := send(t, ledgerOf(t, recurringSettings(rent())), rules.StopRecurringRule{ID: "rent"})
	if !ruleOf(t, l, "rent").Stopped {
		t.Fatal("停止後要是 Stopped")
	}
	_, l = send(t, l, rules.ResumeRecurringRule{ID: "rent", ResumedFrom: "2027-01-10"})
	r := ruleOf(t, l, "rent")
	if r.Stopped || r.ResumedFrom != "2027-01-10" {
		t.Errorf("重新開始後是 %+v", r)
	}
	assertDates(t, rules.DueScheduledDates(r, "2027-03-01", nil), "2027-02-01", "2027-03-01")
}

func TestResumingIsRefusedForTheseRules(t *testing.T) {
	t.Parallel()
	stopped := rent()
	stopped.Stopped = true
	archivedSub := recurringSettings(stopped)
	for i := range archivedSub.Subcategories {
		if archivedSub.Subcategories[i].ID == "lunch" {
			archivedSub.Subcategories[i].Archived = true
		}
	}
	archivedCategory := recurringSettings(stopped)
	archivedCategory.Categories[0].Archived = true
	archivedAccount := recurringSettings(stopped)
	for i := range archivedAccount.PaymentAccounts {
		if archivedAccount.PaymentAccounts[i].ID == "post" {
			archivedAccount.PaymentAccounts[i].Archived = true
		}
	}
	counted := stopped
	counted.EndKind, counted.EndCount, counted.GeneratedCount, counted.LastGenerated = rules.EndCount, 2, 2, "2026-12-01"
	ended := stopped
	ended.EndKind, ended.EndDate = rules.EndUntil, "2026-12-31"
	cases := map[string]struct {
		s    rules.Settings
		from string
		code rules.ErrorCode
	}{
		"子類別已封存":  {archivedSub, "2027-01-01", rules.CodeInvalidSubcategory},
		"主類別已封存":  {archivedCategory, "2027-01-01", rules.CodeInvalidSubcategory},
		"付款帳戶已封存": {archivedAccount, "2027-01-01", rules.CodeArchivedAccount},
		"已達次數":    {recurringSettings(counted), "2027-01-01", rules.CodeRecurringEnded},
		"已過迄日":    {recurringSettings(ended), "2027-01-01", rules.CodeRecurringEnded},
		"早於開始日":   {recurringSettings(stopped), "2026-10-01", rules.CodeInvalidRecurring},
		"沒有停止":    {recurringSettings(rent()), "2027-01-01", rules.CodeInvalidRecurring},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := assemble(ledgerOf(t, c.s), rules.ResumeRecurringRule{ID: "rent", ResumedFrom: c.from})
			assertInputError(t, err, c.code, "")
		})
	}
}

func TestArchivingWhatAnActiveRuleUsesIsRefused(t *testing.T) {
	t.Parallel()
	s := recurringSettings(rent())
	account := post
	account.Archived = true
	lunch := s.Subcategories[1]
	lunch.Archived = true
	food := s.Categories[0]
	food.Archived = true
	for name, c := range map[string]rules.Change{
		"付款帳戶": rules.SavePaymentAccount{Account: account},
		"子類別":  rules.SaveSubcategory{Subcategory: lunch},
		"主類別":  rules.SaveCategory{Category: food},
	} {
		t.Run(name, func(t *testing.T) {
			assertInputError(t, assemble(ledgerOf(t, s), c), rules.CodeRecurringInUse, "定期交易「房租」還在產生中，要先停止它")
			stopped := rent()
			stopped.Stopped = true
			if err := assemble(ledgerOf(t, recurringSettings(stopped)), c); err != nil {
				t.Errorf("停止的定期交易仍擋下封存：%v", err)
			}
			done := rent()
			done.EndKind, done.EndCount, done.GeneratedCount = rules.EndCount, 1, 1
			if err := assemble(ledgerOf(t, recurringSettings(done)), c); err != nil {
				t.Errorf("已結束的定期交易仍擋下封存：%v", err)
			}
		})
	}
}
