package screen_test

import (
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func rentRule() rules.RecurringRule {
	return rules.RecurringRule{
		ID: "rent", Kind: rules.KindExpense, SubcategoryID: "misc", AccountID: "esun", PaymentMethod: rules.MethodRemit,
		Item: "房租", Amount: 15_000_000, Currency: "TWD", Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{5},
		StartDate: "2026-01-05", EndKind: rules.EndNever, LastGenerated: "2026-11-05", GeneratedCount: 11,
	}
}

func recurringApp(t *testing.T, list ...rules.RecurringRule) *screen.App {
	t.Helper()
	a := newApp(screen.Preferences{})
	s := entrySettings()
	s.RecurringRules = list
	useSettings(a, s)
	a.OpenRecurring()
	return a
}

func TestTheRecurringListGroupsRunningRulesByNextDateAndStoppedOnesLast(t *testing.T) {
	salary := rules.RecurringRule{
		ID: "salary", Kind: rules.KindIncome, SubcategoryID: "salary", AccountID: "esun", Amount: 50_000_000, Currency: "TWD",
		Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{25}, StartDate: "2026-11-25", EndKind: rules.EndCount, EndCount: 6,
	}
	lunch := rules.RecurringRule{
		ID: "lunch", Kind: rules.KindExpense, SubcategoryID: "lunch", AccountID: "cash", PaymentMethod: rules.MethodCash,
		Amount: 120_000, Currency: "TWD", Freq: rules.FreqWeekly, Interval: 2, Weekdays: []int{1, 3},
		StartDate: "2026-11-02", EndKind: rules.EndUntil, EndDate: "2027-03-31", Stopped: true,
	}
	save := rules.RecurringRule{
		ID: "save", Kind: rules.KindTransfer, AccountID: "cash", ToAccountID: "esun", Item: "存錢", Amount: 1_000_000, Currency: "TWD",
		Freq: rules.FreqYearly, Interval: 1, YearMonth: 11, YearDay: 20, StartDate: "2026-11-20", EndKind: rules.EndNever,
	}
	a := recurringApp(t, rentRule(), salary, lunch, save)
	groups := a.RecurringGroups()
	if len(groups) != 2 || groups[0].Label != "進行中" || groups[1].Label != "已停止" {
		t.Fatalf("分組 %+v，要「進行中」和「已停止」", groups)
	}
	want := []screen.RecurringRow{
		{ID: "save", Title: "存錢", Detail: "每年 11/20・下一筆 11/20", Transfer: true, Amount: "$1,000"},
		{ID: "salary", Title: "薪資", Detail: "每月 25 日・下一筆 11/25・剩 6 次", Icon: "", Swatch: 1, Amount: "$50,000"},
		{ID: "rent", Title: "房租", Detail: "每月 5 日・下一筆 12/5", Swatch: 1, Amount: "$-15,000"},
	}
	got := groups[0].Rows
	if len(got) != len(want) {
		t.Fatalf("進行中 %+v", got)
	}
	for i := range want {
		if got[i].ID != want[i].ID || got[i].Title != want[i].Title || got[i].Detail != want[i].Detail || got[i].Amount != want[i].Amount || got[i].Transfer != want[i].Transfer {
			t.Errorf("第 %d 列 %+v，要 %+v", i+1, got[i], want[i])
		}
	}
	if r := groups[1].Rows; len(r) != 1 || r[0].Title != "午餐" || r[0].Detail != "已停止・每 2 週的一、三" || !r[0].Stopped || r[0].Amount != "$-120" {
		t.Errorf("已停止 %+v", r)
	}
}

func TestTheRecurringListIsEmptyWithoutRules(t *testing.T) {
	if g := recurringApp(t).RecurringGroups(); len(g) != 0 {
		t.Errorf("沒有定期交易時的分組 %+v", g)
	}
}

func typeRuleAmount(f *screen.RecurringForm, digits string) {
	for _, d := range digits {
		f.Amount.Press(screen.CalcKey(string(d)))
	}
}

func saveRecurring(t *testing.T, a *screen.App) screen.Submission {
	t.Helper()
	sub, ok := a.RecurringSave(noon())
	if !ok {
		t.Fatalf("不能儲存：%+v", a.RecurringState.RecurringForm.Peek().Change.Peek())
	}
	return sub
}

func TestANewRecurringRuleStartsTomorrowMonthlyOnTodaysDayAndSavesOnlyTheRule(t *testing.T) {
	a := recurringApp(t)
	a.NewRecurring()
	f := a.RecurringState.RecurringForm.Get()
	if f.Editing() || f.Title() != "新增定期交易" {
		t.Errorf("頁面名稱 %q", f.Title())
	}
	if f.SubcategoryText() != "早餐" || f.AccountText() != "現金" || f.MerchantText() != "無" || f.ItemText() != "無" || f.AmountText() != "輸入金額" {
		t.Errorf("預設內容：%s／%s／%s／%s／%s", f.SubcategoryText(), f.AccountText(), f.MerchantText(), f.ItemText(), f.AmountText())
	}
	if f.Freq.Get() != rules.FreqMonthly || f.IntervalText() != "每 1 個月" || !f.MonthDayOn(12) || f.Start.Get() != "2026-11-13" || f.EndKind.Get() != rules.EndNever {
		t.Errorf("預設週期 %s／%s／開始 %s／結束 %s", f.Freq.Get(), f.IntervalText(), f.Start.Get(), f.EndKind.Get())
	}
	if f.CanSave() {
		t.Error("沒有金額也能儲存")
	}
	typeRuleAmount(f, "300")
	if f.AmountText() != "$-300" || !f.CanSave() {
		t.Errorf("輸入 300 後 %q（能儲存 %v）", f.AmountText(), f.CanSave())
	}
	if f.NextText() != "2026/12/12 星期六" || f.PastCount() != 0 || f.PastNote() != "" {
		t.Errorf("下一次 %q、補記 %d 筆（%q）", f.NextText(), f.PastCount(), f.PastNote())
	}
	if f.SaveToast() != "已新增「早餐」" {
		t.Errorf("提示 %q", f.SaveToast())
	}
	sub := saveRecurring(t, a)
	if len(sub.Changes) != 1 {
		t.Fatalf("送出 %d 個變更，要只存規則：%+v", len(sub.Changes), sub.Changes)
	}
	r := sub.Changes[0].(rules.SaveRecurringRule).Rule
	if r.ID == "" || r.Kind != rules.KindExpense || r.SubcategoryID != "breakfast" || r.AccountID != "cash" || r.PaymentMethod != rules.MethodCash ||
		r.Amount != 300_000 || r.Currency != "TWD" || r.Freq != rules.FreqMonthly || r.Interval != 1 || len(r.MonthDays) != 1 || r.MonthDays[0] != 12 ||
		r.StartDate != "2026-11-13" || r.EndKind != rules.EndNever {
		t.Errorf("存的規則 %+v", r)
	}
}

func TestAStartDateInThePastSavesTheRuleWithEveryPassedScheduledDateInOneCommit(t *testing.T) {
	a := recurringApp(t)
	a.NewRecurring()
	f := a.RecurringState.RecurringForm.Get()
	f.Item.Set("房租")
	typeRuleAmount(f, "15000")
	f.ToggleMonthDay(12)
	f.ToggleMonthDay(5)
	f.Start.Set("2026-09-01")
	if f.PastCount() != 3 || f.PastNote() != "開始日在過去：儲存時補上 3 筆" || f.SaveToast() != "已記上 3 筆「房租」" {
		t.Fatalf("補記 %d 筆（%q／%q）", f.PastCount(), f.PastNote(), f.SaveToast())
	}
	sub := saveRecurring(t, a)
	if len(sub.Changes) != 4 {
		t.Fatalf("送出 %d 個變更，要規則加 9/5、10/5、11/5 三筆交易", len(sub.Changes))
	}
	rule := sub.Changes[0].(rules.SaveRecurringRule).Rule
	var dates []string
	for _, c := range sub.Changes[1:] {
		tx := c.(rules.NewTransaction)
		if tx.RecurringID != rule.ID || tx.Entry.(rules.Expense).Amount != 15_000_000 {
			t.Errorf("補記的交易 %+v", tx)
		}
		dates = append(dates, tx.ScheduledDate)
	}
	if strings.Join(dates, ",") != "2026-09-05,2026-10-05,2026-11-05" {
		t.Errorf("補記的排定日 %v", dates)
	}
	commit, err := rules.NewLedger(0, entrySettings()).Assemble(rules.AssembleInput{Changes: sub.Changes, Now: noon()})
	if err != nil {
		t.Fatal(err)
	}
	if got := commit.Rows.RecurringRules; len(got) != 1 || got[0].LastGenerated != "2026-11-05" || got[0].GeneratedCount != 3 {
		t.Errorf("存進帳本的規則 %+v，要游標在 11/5、已產生 3 次", got)
	}
}

func TestEditingARuleKeepsItsCursorAndOnlyFillsScheduledDatesAfterLastGenerated(t *testing.T) {
	a := recurringApp(t, rentRule())
	a.EditRecurring("rent")
	f := a.RecurringState.RecurringForm.Get()
	if !f.Editing() || f.Title() != "修改定期交易" || f.AmountText() != "$-15,000" || f.PastNote() != "已產生 11 次" {
		t.Fatalf("修改表單 %q／%q／%q", f.Title(), f.AmountText(), f.PastNote())
	}
	f.ToggleMonthDay(10)
	if f.PastCount() != 1 || f.PastNote() != "有排定日已經過了：儲存時補上 1 筆" || f.SaveToast() != "已記上 1 筆「房租」" {
		t.Errorf("加上 10 日後補記 %d 筆（%q／%q），要只補 11/10", f.PastCount(), f.PastNote(), f.SaveToast())
	}
	f.ToggleMonthDay(10)
	f.Start.Set("2025-01-05")
	if f.PastCount() != 0 || f.SaveToast() != "已儲存「房租」" {
		t.Errorf("開始日改早後補記 %d 筆，要 0 筆（已產生的排定日不重複）", f.PastCount())
	}
	sub := saveRecurring(t, a)
	r := sub.Changes[0].(rules.SaveRecurringRule).Rule
	if r.ID != "rent" || r.LastGenerated != "2026-11-05" || r.GeneratedCount != 11 || r.PaymentMethod != rules.MethodRemit {
		t.Errorf("存的規則 %+v", r)
	}
}

func TestTheCountCannotGoBelowWhatWasAlreadyGenerated(t *testing.T) {
	r := rentRule()
	r.EndKind, r.EndCount = rules.EndCount, 12
	a := recurringApp(t, r)
	a.EditRecurring("rent")
	f := a.RecurringState.RecurringForm.Get()
	f.StepCount(-5)
	if f.CountText() != "12 次" || f.MinCount() != 12 {
		t.Errorf("已產生 11 次時減到 %s，最少 %d 次", f.CountText(), f.MinCount())
	}
}

func TestStoppingAndRestartingSendsTheirOwnChangesAndRestartsTomorrow(t *testing.T) {
	stopped := rentRule()
	stopped.Stopped = true
	a := recurringApp(t, rentRule())
	a.EditRecurring("rent")
	sub, ok := a.RecurringStop()
	if !ok || len(sub.Changes) != 1 || sub.Changes[0] != (rules.StopRecurringRule{ID: "rent"}) {
		t.Fatalf("停止送出 %+v（%v）", sub, ok)
	}
	a.ChangeSent(sub.ID, nil)
	if a.RecurringState.RecurringForm.Peek() != nil {
		t.Error("停止後表單沒有關")
	}
	b := recurringApp(t, stopped)
	b.EditRecurring("rent")
	f := b.RecurringState.RecurringForm.Get()
	if f.CanSave() || f.NextText() != "已停止" || f.HasSchedule() {
		t.Errorf("停止的定期交易能儲存 %v、下一次 %q", f.CanSave(), f.NextText())
	}
	if _, ok := b.RecurringSave(noon()); ok {
		t.Error("停止的定期交易不能直接儲存，要先重新開始")
	}
	sub, ok = b.RecurringResume()
	if !ok || sub.Changes[0] != (rules.ResumeRecurringRule{ID: "rent", ResumedFrom: "2026-11-13"}) {
		t.Errorf("重新開始送出 %+v（%v），要從明天 11/13 起算", sub, ok)
	}
}

func TestTheScheduleShowsAtMostTwelveMonthsWithinThreeYears(t *testing.T) {
	a := recurringApp(t)
	a.NewRecurring()
	f := a.RecurringState.RecurringForm.Get()
	f.Freq.Set(rules.FreqWeekly)
	for d := 1; d <= 7; d++ {
		if !f.WeekdayOn(d) {
			f.ToggleWeekday(d)
		}
	}
	months := f.Schedule()
	if len(months) != 12 || months[0].Title != "2026 年 11 月" || months[0].Count != "18 次" || months[11].Title != "2027 年 10 月" {
		t.Errorf("每天的排定日 %d 個月：%+v", len(months), months[0])
	}
	f.Freq.Set(rules.FreqYearly)
	months = f.Schedule()
	if len(months) != 3 || months[0].Month != "2027-11" || months[2].Month != "2029-11" || months[0].Dates[0] != "2027-11-12" {
		t.Errorf("每年的排定日 %+v，要只看 3 年內的 3 個月", months)
	}
	f.EndKind.Set(rules.EndCount)
	f.StepCount(-11)
	if months = f.Schedule(); len(months) != 1 || f.NextText() != "2027/11/12 星期五" {
		t.Errorf("共 1 次的排定日 %+v、下一次 %q", months, f.NextText())
	}
}

func TestATransferRuleOnlyMovesBetweenAccountsOfTheSameCurrency(t *testing.T) {
	a := recurringApp(t)
	a.NewRecurring()
	f := a.RecurringState.RecurringForm.Get()
	f.SetKind(rules.KindTransfer)
	if f.AccountText() != "現金" || f.ToAccountText() != "玉山" || strings.Join(names(f.ToAccountChoices()), ",") != "玉山" {
		t.Errorf("轉帳 %s → %s，轉入可選 %v", f.AccountText(), f.ToAccountText(), names(f.ToAccountChoices()))
	}
	f.ChooseAccount("cash-jpy")
	if f.ToAccount.Get() != "" || f.ToAccountText() != "選擇帳戶" {
		t.Errorf("日圓帳戶轉出時轉入 %q，要沒有可選的帳戶", f.ToAccountText())
	}
	f.ChooseAccount("esun")
	typeRuleAmount(f, "5000")
	r := saveRecurring(t, a).Changes[0].(rules.SaveRecurringRule).Rule
	if r.Kind != rules.KindTransfer || r.AccountID != "esun" || r.ToAccountID != "cash" || r.SubcategoryID != "" || r.Currency != "TWD" || f.AmountText() != "$5,000" {
		t.Errorf("存的轉帳 %+v", r)
	}
	b := recurringApp(t)
	b.NewRecurring()
	g := b.RecurringState.RecurringForm.Get()
	g.SetKind(rules.KindIncome)
	if g.SubcategoryText() != "薪資" || len(g.SubcategoryGroups()) != 2 || g.SubcategoryGroups()[0].Name != "薪水" {
		t.Errorf("收入的子類別 %q／%+v", g.SubcategoryText(), g.SubcategoryGroups())
	}
}

func TestSwitchingAnEndlessRuleToAnEndDateStartsFromTheEndOfNextYear(t *testing.T) {
	a := recurringApp(t, rentRule())
	a.EditRecurring("rent")
	f := a.RecurringState.RecurringForm.Get()
	f.EndKind.Set(rules.EndUntil)
	if f.EndDate.Get() != "2027-12-31" || f.NextText() != "2026/12/05 星期六" {
		t.Errorf("改成到某天後結束日 %s、下一次 %q", f.EndDate.Get(), f.NextText())
	}
}

func TestEditingKeepsTheRuleCurrencyUntilTheAccountChanges(t *testing.T) {
	r := rentRule()
	r.ID, r.Item, r.PaymentMethod, r.Amount, r.Currency = "cloud", "雲端", rules.MethodCard, 10_000, "USD"
	a := recurringApp(t, r)
	a.EditRecurring("cloud")
	f := a.RecurringState.RecurringForm.Get()
	if f.AmountText() != screen.FormatAmount(-10_000, "USD") {
		t.Errorf("美元訂閱的金額 %q", f.AmountText())
	}
	f.StepInterval(1)
	if got := saveRecurring(t, a).Changes[0].(rules.SaveRecurringRule).Rule; got.Currency != "USD" || got.Amount != 10_000 {
		t.Errorf("只改週期卻存成 %s %d", got.Currency, got.Amount)
	}
	b := recurringApp(t, r)
	b.EditRecurring("cloud")
	g := b.RecurringState.RecurringForm.Get()
	g.ChooseAccount("cash")
	if g.Rule().Currency != "TWD" {
		t.Errorf("改成現金帳戶後幣別 %s", g.Rule().Currency)
	}
}

func TestAnOpenFormFollowsTheCursorOfAnotherDevicesGeneration(t *testing.T) {
	a := recurringApp(t, rentRule())
	a.EditRecurring("rent")
	f := a.RecurringState.RecurringForm.Get()
	f.ToggleMonthDay(10)
	if f.PastCount() != 1 {
		t.Fatalf("加上 10 日後補記 %d 筆", f.PastCount())
	}
	moved := rentRule()
	moved.LastGenerated, moved.GeneratedCount = "2026-11-10", 12
	s := entrySettings()
	s.RecurringRules = []rules.RecurringRule{moved}
	useSettings(a, s)
	if f.PastCount() != 0 || f.PastNote() != "已產生 12 次" {
		t.Errorf("同步帶來 11/10 已產生後補記 %d 筆（%q）", f.PastCount(), f.PastNote())
	}
	if sub := saveRecurring(t, a); len(sub.Changes) != 1 {
		t.Errorf("送出 %d 個變更，11/10 已產生過不能再補", len(sub.Changes))
	}
}

func TestTheScheduleStartsAtTheNextScheduledDateEvenYearsAway(t *testing.T) {
	a := recurringApp(t)
	a.NewRecurring()
	f := a.RecurringState.RecurringForm.Get()
	f.Freq.Set(rules.FreqYearly)
	f.StepInterval(4)
	if months := f.Schedule(); len(months) != 1 || months[0].Month != "2031-11" || f.NextText() != "2031/11/12 星期三" {
		t.Errorf("下一次在 5 年後的排定日 %+v（下一次 %q）", months, f.NextText())
	}
}

func TestAnEndedRuleStillShowsItsEndCondition(t *testing.T) {
	r := rentRule()
	r.EndKind, r.EndCount = rules.EndCount, 11
	g := recurringApp(t, r).RecurringGroups()
	if d := g[0].Rows[0].Detail; d != "每月 5 日・已結束・剩 0 次" {
		t.Errorf("已結束的列 %q", d)
	}
}

func TestAnOpenFormFollowsAStopFromAnotherDevice(t *testing.T) {
	a := recurringApp(t, rentRule())
	a.EditRecurring("rent")
	f := a.RecurringState.RecurringForm.Get()
	f.ToggleMonthDay(10)
	stopped := rentRule()
	stopped.Stopped = true
	s := entrySettings()
	s.RecurringRules = []rules.RecurringRule{stopped}
	useSettings(a, s)
	if !f.Stopped() || f.CanSave() || f.PastCount() != 0 || f.NextText() != "已停止" {
		t.Errorf("別台停止後：停止 %v、能儲存 %v、補記 %d 筆、下一次 %q", f.Stopped(), f.CanSave(), f.PastCount(), f.NextText())
	}
	if _, ok := a.RecurringSave(noon()); ok {
		t.Error("已停止的規則還能存並補記")
	}
}

func TestAFormLeftOpenOvernightCountsWithTheNewDay(t *testing.T) {
	a := recurringApp(t)
	a.NewRecurring()
	f := a.RecurringState.RecurringForm.Get()
	typeRuleAmount(f, "100")
	a.Reopen("2026-12-13")
	if f.PastCount() != 1 || f.NextText() != "2027/01/12 星期二" {
		t.Errorf("隔月打開後補記 %d 筆、下一次 %q，要補 12/12", f.PastCount(), f.NextText())
	}
}

func TestATransferAlwaysUsesTheCurrencyOfItsAccounts(t *testing.T) {
	r := rentRule()
	r.ID, r.PaymentMethod, r.Amount, r.Currency = "cloud", rules.MethodCard, 10_000, "USD"
	a := recurringApp(t, r)
	a.EditRecurring("cloud")
	f := a.RecurringState.RecurringForm.Get()
	f.SetKind(rules.KindTransfer)
	if f.Rule().Currency != "TWD" || f.AmountText() != "$10" {
		t.Errorf("改成轉帳後幣別 %s、金額 %q", f.Rule().Currency, f.AmountText())
	}
}

func TestAnEndDateBeforeTheStartIsMarkedOnTheField(t *testing.T) {
	a := recurringApp(t)
	a.NewRecurring()
	f := a.RecurringState.RecurringForm.Get()
	typeRuleAmount(f, "100")
	f.EndKind.Set(rules.EndUntil)
	f.EndDate.Set("2026-11-01")
	if f.EndProblem() != "結束日不能早於開始日" || f.CanSave() {
		t.Errorf("結束日早於開始日：%q（能儲存 %v）", f.EndProblem(), f.CanSave())
	}
	f.EndKind.Set(rules.EndNever)
	if f.EndProblem() != "" || !f.CanSave() {
		t.Errorf("不結束時還是 %q", f.EndProblem())
	}
}

func TestForeignBackfillsAreLeftForTheRateFillLikeStartupGeneration(t *testing.T) {
	a := recurringApp(t)
	a.NewRecurring()
	f := a.RecurringState.RecurringForm.Get()
	f.ChooseAccount("cash-jpy")
	typeRuleAmount(f, "1000")
	f.Start.Set("2026-10-01")
	sub := saveRecurring(t, a)
	want := []rules.RateDay{{Currency: "JPY", Date: "2026-10-12"}, {Currency: "JPY", Date: "2026-11-12"}}
	if len(sub.Unavailable) != 2 || sub.Unavailable[0] != want[0] || sub.Unavailable[1] != want[1] {
		t.Errorf("補記的外幣交易要先待補算：%+v", sub.Unavailable)
	}
	b := recurringApp(t)
	b.NewRecurring()
	g := b.RecurringState.RecurringForm.Get()
	typeRuleAmount(g, "100")
	g.Start.Set("2026-10-01")
	if sub := saveRecurring(t, b); len(sub.Unavailable) != 0 {
		t.Errorf("台幣補記不用補算：%+v", sub.Unavailable)
	}
}

func TestAnItemLiterallyNamedNoneIsStillAnItem(t *testing.T) {
	a := recurringApp(t)
	a.NewRecurring()
	f := a.RecurringState.RecurringForm.Get()
	if !f.ItemBlank() {
		t.Error("沒有品項時要算空白")
	}
	f.Item.Set("無")
	if f.ItemBlank() || f.ItemText() != "無" {
		t.Errorf("品項叫「無」時算空白 %v", f.ItemBlank())
	}
}

func TestRestartingUsesTheLatestStartDate(t *testing.T) {
	stopped := rentRule()
	stopped.Stopped = true
	a := recurringApp(t, stopped)
	a.EditRecurring("rent")
	moved := stopped
	moved.StartDate = "2026-12-01"
	s := entrySettings()
	s.RecurringRules = []rules.RecurringRule{moved}
	useSettings(a, s)
	if sub, ok := a.RecurringResume(); !ok || sub.Changes[0] != (rules.ResumeRecurringRule{ID: "rent", ResumedFrom: "2026-12-01"}) {
		t.Errorf("別台把開始日改成 12/1 後重新開始 %+v", sub)
	}
}
