package screen

import (
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func assertAllSignalsInitialized(t *testing.T, name string, s any) {
	t.Helper()
	sig := reflect.TypeFor[ui.Signal[struct{}]]()
	sigPkg := sig.PkgPath()
	sigName, _, _ := strings.Cut(sig.Name(), "[")
	v := reflect.ValueOf(s)
	typ := v.Type()
	checked := 0
	for i := range v.NumField() {
		f := v.Field(i)
		if f.Kind() == reflect.Pointer && f.Type().Elem().PkgPath() == sigPkg && strings.HasPrefix(f.Type().Elem().Name(), sigName+"[") {
			checked++
			if f.IsNil() {
				t.Errorf("%s.%s 訊號指標不可為 nil", name, typ.Field(i).Name)
			}
		}
	}
	if checked == 0 {
		t.Errorf("%s 找不到任何 *ui.Signal 欄位", name)
	}
}

func TestAppContractsDomainSubStructs(t *testing.T) {
	a := New(true, "2026-11-12", Preferences{}, DefaultThemeStore())
	if a.Tab == nil {
		t.Fatal("App.Tab 訊號指標不可為 nil")
	}
	assertAllSignalsInitialized(t, "HomeState", a.HomeState)
	assertAllSignalsInitialized(t, "EntryState", a.EntryState)
	assertAllSignalsInitialized(t, "AccountsState", a.AccountsState)
	assertAllSignalsInitialized(t, "CategoriesState", a.CategoriesState)
	assertAllSignalsInitialized(t, "StatsState", a.StatsState)
	assertAllSignalsInitialized(t, "BudgetState", a.BudgetState)
	assertAllSignalsInitialized(t, "RecurringState", a.RecurringState)
	assertAllSignalsInitialized(t, "SyncState", a.SyncState)
	assertAllSignalsInitialized(t, "ThemeState", a.ThemeState)

	legacy := []string{
		"Month", "Home", "Calendar", "Search", "SearchOpen", "SearchQuery",
		"Streak", "RingMode", "CalendarOpen", "PickedDay", "streakReceived",
		"Entry", "Preferences", "PreferencesError",
		"Accounts", "AccountForm", "OpeningForm", "CashCount", "SellForm",
		"AccountDetail", "AccountPage", "accountsData", "ratesVer", "accountPageID",
		"CategoriesOpen", "CategoriesKind", "Categories", "CategoryForm",
		"SubcategoryForm", "TagForm", "MerchantForm", "CategoriesChange",
		"Stats", "StatsDrill", "stats",
		"Budget", "BudgetForm", "budget",
		"Recurring", "RecurringForm", "recurringOpen",
		"Sync", "Snapshots", "PairError", "PairText", "Snapshot", "sync",
		"Themes", "ThemeDraft", "themes",
	}
	typ := reflect.TypeFor[App]()
	for _, name := range legacy {
		if _, ok := typ.FieldByName(name); ok {
			t.Errorf("App 不應再保留舊平鋪欄位 %s", name)
		}
	}
}
