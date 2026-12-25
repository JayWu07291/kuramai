package screen_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func settingsFixture() rules.Settings {
	s := pageSettings()
	s.RecurringRules = []rules.RecurringRule{rentRule()}
	return s
}

func updatedSettingsFixture(base rules.Settings) rules.Settings {
	s := base
	s.Subcategories = append([]rules.Subcategory(nil), base.Subcategories...)
	for i := range s.Subcategories {
		if s.Subcategories[i].ID == "lunch" {
			s.Subcategories[i].Name = "早午餐"
		}
	}
	s.Merchants = append([]rules.Merchant(nil), base.Merchants...)
	for i := range s.Merchants {
		if s.Merchants[i].ID == "dintaifung" {
			s.Merchants[i].Name = "鼎泰豐二店"
		}
	}
	s.Tags = append([]rules.Tag(nil), base.Tags...)
	s.Tags = append(s.Tags, rules.Tag{ID: "camp", Name: "露營"})
	moved := rentRule()
	moved.LastGenerated = "2026-11-10"
	moved.GeneratedCount = 12
	s.RecurringRules = []rules.RecurringRule{moved}
	return s
}

func merchantLunchTx() rules.TransactionRow {
	tx := lunchTx
	tx.MerchantID = ptr("dintaifung")
	return tx
}

func homeWithMerchantLunch() view.HomeMonthData {
	return view.HomeMonthData{
		Month: "2026-11",
		Days: []view.DayGroup{
			{Date: today, Transactions: []view.TransactionView{{Row: merchantLunchTx()}}},
		},
	}
}

func cashDetailWithMerchantLunch() view.AccountDetailData {
	return view.AccountDetailData{
		Summary: pageData().CashAndBank[0],
		MonthGroups: []view.AccountMonthGroup{
			{Month: "2026-11", MonthNet: -180_000, Transactions: []view.TransactionView{{Row: merchantLunchTx()}}},
		},
	}
}

func choiceName(t *testing.T, choices []screen.Choice, id string) string {
	t.Helper()
	for _, c := range choices {
		if c.ID == id {
			return c.Name
		}
	}
	t.Fatalf("找不到選項 %q：%v", id, choices)
	return ""
}

func openAllFiveDomains(t *testing.T, a *screen.App) *screen.RecurringForm {
	t.Helper()
	a.SetAccounts(pageData())
	a.OpenAccount("cash")
	a.SetAccountDetail(cashDetailWithMerchantLunch())
	a.SetHomeMonth(homeWithMerchantLunch())
	a.OpenEntry(today)
	a.EditRecurring("rent")
	f := a.RecurringState.RecurringForm.Peek()
	f.ToggleMonthDay(10)
	if f.PastCount() != 1 {
		t.Fatalf("前置條件：加上 10 日後補記 %d 筆，要 1 筆", f.PastCount())
	}
	return f
}

func TestSetSettingsDoesNotRebuildOtherDomains(t *testing.T) {
	a := newApp(screen.Preferences{})
	base := settingsFixture()

	a.SetSettings(base, rules.Uses{}, rules.MerchantTagUses{})
	if got := len(a.CategoriesState.Categories.Peek().Tags); got != 0 {
		t.Errorf("SetSettings 不應重建分類，實際有 %d 個標籤", got)
	}

	f := openAllFiveDomains(t, a)

	updated := updatedSettingsFixture(base)
	subUses := usesOf("dinner", 9)
	mtUses := merchantTagUses(usesOf("bakery", 5), usesOf("camp", 7))
	a.SetSettings(updated, subUses, mtUses)

	if !a.SettingsReady() {
		t.Fatal("SetSettings 應將 settingsReady 設為 true")
	}
	if got := a.LedgerSettings().Tags; len(got) != len(updated.Tags) {
		t.Fatalf("SetSettings 應儲存新的設定標籤，實際 %d 個", len(got))
	}
	if got := len(a.CategoriesState.Categories.Peek().Tags); got != 0 {
		t.Errorf("SetSettings 不應隱式更新 Categories，實際有 %d 個標籤", got)
	}
	if got := a.AccountsState.AccountPage.Peek().Months[0].Rows[0].Title; got != "鼎泰豐・小籠包" {
		t.Errorf("SetSettings 不應隱式重建 AccountPage，Title = %q，要 %q", got, "鼎泰豐・小籠包")
	}
	if got := choiceName(t, a.EntryState.Entry.Peek().Subcategories(), "lunch"); got != "午餐" {
		t.Errorf("SetSettings 不應隱式更新已開啟的 Entry，子類別 = %q，要 %q", got, "午餐")
	}
	if got := a.HomeState.Home.Peek().Days[0].Rows[0].Title; got != "鼎泰豐・小籠包" {
		t.Errorf("SetSettings 不應隱式重建 Home，Title = %q，要 %q", got, "鼎泰豐・小籠包")
	}
	if f.PastCount() != 1 {
		t.Errorf("SetSettings 不應隱式更新 RecurringForm 游標，PastCount = %d，要 1", f.PastCount())
	}

	a.CloseEntry()
	a.OpenEntry(today)
	if got := names(a.EntryState.Entry.Peek().Subcategories())[0]; got != "晚餐" {
		t.Errorf("新開啟的 Entry 應讀到快取的子類別使用次數，首項 = %q，要 %q", got, "晚餐")
	}
	if got := names(a.EntryState.Entry.Peek().Tags())[0]; got != "露營" {
		t.Errorf("新開啟的 Entry 應讀到快取的標籤使用次數，首項 = %q，要 %q", got, "露營")
	}
}

func TestApplySettingsRefreshesAllFiveDomains(t *testing.T) {
	a := newApp(screen.Preferences{})
	base := settingsFixture()

	a.ApplySettings(base, rules.Uses{}, rules.MerchantTagUses{})
	f := openAllFiveDomains(t, a)

	updated := updatedSettingsFixture(base)
	a.ApplySettings(updated, usesOf("dinner", 9), merchantTagUses(usesOf("bakery", 5), usesOf("camp", 7)))

	if got := len(a.CategoriesState.Categories.Peek().Tags); got != len(updated.Tags) {
		t.Errorf("ApplySettings 應重建 Categories，標籤數 = %d，要 %d", got, len(updated.Tags))
	}
	if got := a.AccountsState.AccountPage.Peek().Months[0].Rows[0].Title; got != "鼎泰豐二店・小籠包" {
		t.Errorf("ApplySettings 應重建 AccountPage，Title = %q，要 %q", got, "鼎泰豐二店・小籠包")
	}
	if got := choiceName(t, a.EntryState.Entry.Peek().Subcategories(), "lunch"); got != "早午餐" {
		t.Errorf("ApplySettings 應更新已開啟的 Entry，子類別 = %q，要 %q", got, "早午餐")
	}
	if got := a.HomeState.Home.Peek().Days[0].Rows[0].Title; got != "鼎泰豐二店・小籠包" {
		t.Errorf("ApplySettings 應重建 Home，Title = %q，要 %q", got, "鼎泰豐二店・小籠包")
	}
	if f.PastCount() != 0 || f.PastNote() != "已產生 12 次" {
		t.Errorf("ApplySettings 應更新 RecurringForm 游標，PastCount=%d PastNote=%q", f.PastCount(), f.PastNote())
	}
}

func wantAccountTitle(t *testing.T, a *screen.App, msg, want string) {
	t.Helper()
	if got := a.AccountsState.AccountPage.Peek().Months[0].Rows[0].Title; got != want {
		t.Errorf("%s，Title = %q，要 %q", msg, got, want)
	}
}

func wantHomeTitle(t *testing.T, a *screen.App, msg, want string) {
	t.Helper()
	if got := a.HomeState.Home.Peek().Days[0].Rows[0].Title; got != want {
		t.Errorf("%s，Title = %q，要 %q", msg, got, want)
	}
}

func TestExplicitDomainRefreshMethodsAreScoped(t *testing.T) {
	a := newApp(screen.Preferences{})
	base := settingsFixture()

	a.ApplySettings(base, rules.Uses{}, rules.MerchantTagUses{})
	f := openAllFiveDomains(t, a)

	updated := updatedSettingsFixture(base)
	a.SetSettings(updated, rules.Uses{}, rules.MerchantTagUses{})

	a.RefreshCategories()
	if got := len(a.CategoriesState.Categories.Peek().Tags); got != len(updated.Tags) {
		t.Errorf("RefreshCategories 應更新 Categories，標籤數 = %d，要 %d", got, len(updated.Tags))
	}
	wantAccountTitle(t, a, "RefreshCategories 不應重建 AccountPage", "鼎泰豐・小籠包")
	wantHomeTitle(t, a, "RefreshCategories 不應重建 Home", "鼎泰豐・小籠包")

	a.RefreshEntryDefaults()
	if got := choiceName(t, a.EntryState.Entry.Peek().Subcategories(), "lunch"); got != "早午餐" {
		t.Errorf("RefreshEntryDefaults 應更新 Entry，子類別 = %q", got)
	}
	wantAccountTitle(t, a, "RefreshEntryDefaults 不應重建 AccountPage", "鼎泰豐・小籠包")
	wantHomeTitle(t, a, "RefreshEntryDefaults 不應重建 Home", "鼎泰豐・小籠包")

	a.FollowRecurringCursor()
	if f.PastCount() != 0 {
		t.Errorf("FollowRecurringCursor 應更新 RecurringForm 游標，PastCount = %d", f.PastCount())
	}
	wantAccountTitle(t, a, "FollowRecurringCursor 不應重建 AccountPage", "鼎泰豐・小籠包")
	wantHomeTitle(t, a, "FollowRecurringCursor 不應重建 Home", "鼎泰豐・小籠包")

	a.RefreshHome()
	wantHomeTitle(t, a, "RefreshHome 應重建 Home", "鼎泰豐二店・小籠包")
	wantAccountTitle(t, a, "RefreshHome 不應重建 AccountPage", "鼎泰豐・小籠包")
}

func TestSetSettingsBasePreservesUsageAndDoesNotRebuildOtherDomains(t *testing.T) {
	a := newApp(screen.Preferences{})
	base := settingsFixture()
	subUses := usesOf("dinner", 9)
	mtUses := merchantTagUses(usesOf("bakery", 5), usesOf("camp", 7))

	a.ApplySettings(base, subUses, mtUses)
	f := openAllFiveDomains(t, a)

	updated := updatedSettingsFixture(base)
	a.SetSettingsBase(updated)

	if !a.SettingsReady() {
		t.Fatal("SetSettingsBase 應將 settingsReady 設為 true")
	}
	if got := a.LedgerSettings().Tags; len(got) != len(updated.Tags) {
		t.Fatalf("SetSettingsBase 應更新 settingsBase，標籤數 = %d，要 %d", len(got), len(updated.Tags))
	}
	if got := len(a.CategoriesState.Categories.Peek().Tags); got != len(base.Tags) {
		t.Errorf("SetSettingsBase 不應隱式更新 Categories，標籤數 = %d，要 %d", got, len(base.Tags))
	}
	wantAccountTitle(t, a, "SetSettingsBase 不應隱式重建 AccountPage", "鼎泰豐・小籠包")
	wantHomeTitle(t, a, "SetSettingsBase 不應隱式重建 Home", "鼎泰豐・小籠包")
	if got := choiceName(t, a.EntryState.Entry.Peek().Subcategories(), "lunch"); got != "午餐" {
		t.Errorf("SetSettingsBase 不應更新已開啟的 Entry，子類別 = %q，要 %q", got, "午餐")
	}
	if f.PastCount() != 1 {
		t.Errorf("SetSettingsBase 不應隱式更新 RecurringForm 游標，PastCount = %d，要 1", f.PastCount())
	}

	a.CloseEntry()
	a.OpenEntry(today)
	if got := names(a.EntryState.Entry.Peek().Subcategories())[0]; got != "晚餐" {
		t.Errorf("SetSettingsBase 應保留快取的子類別使用次數，首項 = %q，要 %q", got, "晚餐")
	}
	if got := names(a.EntryState.Entry.Peek().Tags())[0]; got != "露營" {
		t.Errorf("SetSettingsBase 應保留快取的標籤使用次數，首項 = %q，要 %q", got, "露營")
	}
}
