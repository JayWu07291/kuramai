package screen_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func typeKeys(e *screen.Entry, keys string) {
	for _, k := range keys {
		e.Press(screen.CalcKey(string(k)))
	}
}

func TestTheCalculatorWorksInTheOrderOfTheKeys(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	typeKeys(a.EntryState.Entry.Get(), "100+20×3=")
	if got := a.EntryState.Entry.Get().Amount.Display(); got != "360" {
		t.Errorf("顯示 %q，要 360", got)
	}
}

func assertTyped(t *testing.T, typed map[string]string) {
	t.Helper()
	for keys, want := range typed {
		t.Run(keys, func(t *testing.T) {
			a := newEntry(t, screen.Preferences{})
			typeKeys(a.EntryState.Entry.Get(), keys)
			if got := a.EntryState.Entry.Get().Amount.Display(); got != want {
				t.Errorf("按 %s 顯示 %q，要 %q", keys, got, want)
			}
		})
	}
}

func TestATypedNumberHasAtMostNineWholeDigitsAndThreeDecimals(t *testing.T) {
	assertTyped(t, map[string]string{
		"1234567890":   "123,456,789",
		"9+1234567890": "123,456,789",
		"1.23456":      "1.234",
	})
}

func TestATypedNumberHasOneDecimalPoint(t *testing.T) {
	assertTyped(t, map[string]string{"1.2.3": "1.23", ".5": "0.5"})
}

func TestATypedNumberDropsLeadingZeros(t *testing.T) {
	assertTyped(t, map[string]string{"007": "7", "0.05": "0.05"})
}

func TestAnOperatorWhileOneIsWaitingShowsTheResult(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	typeKeys(a.EntryState.Entry.Get(), "100+20+")
	if got := a.EntryState.Entry.Get().Amount.Display(); got != "120" {
		t.Errorf("顯示 %q，要 120", got)
	}
}

func TestTheLaterOfTwoOperatorsInARowIsUsed(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	typeKeys(a.EntryState.Entry.Get(), "100×+")
	if got := a.EntryState.Entry.Get().Amount.Operator(); got != screen.KeyPlus {
		t.Errorf("亮著的運算鍵 %q，要 +", got)
	}
	typeKeys(a.EntryState.Entry.Get(), "20=")
	if got := a.EntryState.Entry.Get().Amount.Display(); got != "120" {
		t.Errorf("顯示 %q，要 120", got)
	}
}

func TestEqualsRightAfterAnOperatorUsesTheNumberTwice(t *testing.T) {
	for keys, want := range map[string]string{"100÷=": "1", "100×=": "10,000", "100+=": "200", "100−=": "0"} {
		t.Run(keys, func(t *testing.T) {
			a := newEntry(t, screen.Preferences{})
			typeKeys(a.EntryState.Entry.Get(), keys)
			if got := a.EntryState.Entry.Get().Amount.Display(); got != want {
				t.Errorf("顯示 %q，要 %q", got, want)
			}
		})
	}
}

func TestAResultKeepsItsExactFractionUntilItIsShownOrSaved(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	typeKeys(a.EntryState.Entry.Get(), "100÷3×")
	if got := a.EntryState.Entry.Get().Amount.Display(); got != "33.333" {
		t.Errorf("100 ÷ 3 顯示 %q，要 33.333", got)
	}
	typeKeys(a.EntryState.Entry.Get(), "3=")
	if got := a.EntryState.Entry.Get().Amount.Display(); got != "100" {
		t.Errorf("再 × 3 = 顯示 %q，要 100", got)
	}
}

func TestEveryJustShownNumberTakesTheKeysAlike(t *testing.T) {
	shown := map[string]struct {
		show  func(t *testing.T) *screen.App
		value string
	}{
		"剛打開": {func(t *testing.T) *screen.App { return newEntry(t, screen.Preferences{}) }, "0"},
		"「=」的結果": {func(t *testing.T) *screen.App {
			a := newEntry(t, screen.Preferences{})
			typeKeys(a.EntryState.Entry.Get(), "80+80=")
			return a
		}, "160"},
		"常用品項的上次金額": {func(t *testing.T) *screen.App {
			a := lunchEntry(t, screen.Preferences{})
			a.EntryState.Entry.Get().ChooseItem("牛肉麵")
			return a
		}, "160"},
		"AC 以後": {func(t *testing.T) *screen.App {
			a := newEntry(t, screen.Preferences{})
			typeKeys(a.EntryState.Entry.Get(), "75")
			a.EntryState.Entry.Get().Press(screen.KeyClear)
			return a
		}, "0"},
		"除以 0 以後": {func(t *testing.T) *screen.App {
			a := newEntry(t, screen.Preferences{})
			typeKeys(a.EntryState.Entry.Get(), "8÷0=")
			return a
		}, "0"},
	}
	afterBack := map[string]string{"0": "0", "160": "16"}
	afterPlusOne := map[string]string{"0": "1", "160": "161"}
	afterPlusOneUnits := map[string]int64{"0": 1_000, "160": 161_000}
	savedUnits := map[string]int64{"0": 0, "160": 160_000}
	for name, s := range shown {
		t.Run(name, func(t *testing.T) {
			if got := s.show(t).EntryState.Entry.Get().Amount.Display(); got != s.value {
				t.Fatalf("顯示 %q，要 %q", got, s.value)
			}
			a := s.show(t)
			typeKeys(a.EntryState.Entry.Get(), "7")
			if got := a.EntryState.Entry.Get().Amount.Display(); got != "7" {
				t.Errorf("數字鍵後顯示 %q，要 7：數字要取代顯示的數字", got)
			}
			a = s.show(t)
			typeKeys(a.EntryState.Entry.Get(), "+1=")
			if got := a.EntryState.Entry.Get().Amount.Display(); got != afterPlusOne[s.value] {
				t.Errorf("+1= 後顯示 %q，要 %q", got, afterPlusOne[s.value])
			}
			if got := saved(t, a).(rules.Expense).Amount; got != afterPlusOneUnits[s.value] {
				t.Errorf("+1= 後存成 %d，要 %d", got, afterPlusOneUnits[s.value])
			}
			a = s.show(t)
			a.EntryState.Entry.Get().Press(screen.KeyBack)
			if got := a.EntryState.Entry.Get().Amount.Display(); got != afterBack[s.value] {
				t.Errorf("⌫ 後顯示 %q，要 %q", got, afterBack[s.value])
			}
			a = s.show(t)
			a.EntryState.Entry.Get().Press(screen.KeyClear)
			if got := a.EntryState.Entry.Get().Amount.Display(); got != "0" {
				t.Errorf("AC 後顯示 %q，要 0", got)
			}
			a = s.show(t)
			if got := saved(t, a).(rules.Expense).Amount; got != savedUnits[s.value] {
				t.Errorf("OK 存成 %d，要 %d", got, savedUnits[s.value])
			}
		})
	}
}

func TestTheLastAmountOfAFrequentItemIsShownDim(t *testing.T) {
	a := lunchEntry(t, screen.Preferences{})
	a.EntryState.Entry.Get().ChooseItem("牛肉麵")
	if !a.EntryState.Entry.Get().Amount.Dim() {
		t.Error("上次金額沒有淡色")
	}
	typeKeys(a.EntryState.Entry.Get(), "+")
	if a.EntryState.Entry.Get().Amount.Dim() {
		t.Error("按了鍵以後還是淡色")
	}
}

func TestBackspaceAfterAnOperatorKeepsTheOperator(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	typeKeys(a.EntryState.Entry.Get(), "100+")
	a.EntryState.Entry.Get().Press(screen.KeyBack)
	if got := a.EntryState.Entry.Get().Amount.Operator(); got != screen.KeyPlus {
		t.Errorf("亮著的運算鍵 %q，要 +", got)
	}
	if got := a.EntryState.Entry.Get().Amount.Display(); got != "0" {
		t.Errorf("顯示 %q，要 0", got)
	}
}

func TestBackspaceOnASingleDigitNegativeNumberGivesZero(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	typeKeys(a.EntryState.Entry.Get(), "0−5=")
	if got := a.EntryState.Entry.Get().Amount.Display(); got != "-5" {
		t.Fatalf("0 − 5 = 顯示 %q，要 -5", got)
	}
	a.EntryState.Entry.Get().Press(screen.KeyBack)
	if got := a.EntryState.Entry.Get().Amount.Display(); got != "0" {
		t.Errorf("⌫ 後顯示 %q，要 0", got)
	}
}

func TestDividingByZeroSaysSoAndStartsAgainFromZero(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	typeKeys(a.EntryState.Entry.Get(), "8÷0=")
	c := a.EntryState.Entry.Get().Amount
	if c.Problem() != "除數不能為零" || c.Display() != "0" || c.Operator() != "" {
		t.Errorf("錯誤 %q、顯示 %q、亮著的運算鍵 %q，要「除數不能為零」、0、沒有", c.Problem(), c.Display(), c.Operator())
	}
}

func TestOKWhileAnOperatorWaitsIsEqualsAndDoesNotSave(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	a.EntryState.Entry.Get().ChooseSubcategory(a.EntryState.Entry.Get().Subcategories()[0].ID)
	typeKeys(a.EntryState.Entry.Get(), "8+")
	if got := a.EntryState.Entry.Get().Amount.OKText(); got != "=" {
		t.Errorf("OK 的文字 %q，要 =", got)
	}
	if _, ok := a.EntrySave(noon(), noSave); ok {
		t.Fatal("有運算在等時按 OK 就儲存了")
	}
	if c := a.EntryState.Entry.Get().Amount; c.Display() != "16" || c.OKText() != "OK" || a.EntryState.Entry.Get().Change.Get().Error != "" {
		t.Errorf("顯示 %q、OK 的文字 %q、錯誤 %q，要 16、OK、沒有錯誤", c.Display(), c.OKText(), a.EntryState.Entry.Get().Change.Get().Error)
	}
	if got := saved(t, a).(rules.Expense).Amount; got != 16_000 {
		t.Errorf("再按 OK 存成 %d，要 16000", got)
	}
}

func TestOKOnACashCountWhileAnOperatorWaitsIsEquals(t *testing.T) {
	a := accountsApp(t)
	a.OpenCashCount("cash")
	typeAmount(a.AccountsState.CashCount.Get(), "100+20×3")
	if _, ok := a.CashCountSave(noon()); ok {
		t.Fatal("有運算在等時按 OK 就儲存了盤點")
	}
	if got := a.AccountsState.CashCount.Get().Actual.Display(); got != "360" {
		t.Errorf("盤點顯示 %q，要 360", got)
	}
}

func TestANegativeOpeningBalanceIsTypedAsZeroMinusTheAmount(t *testing.T) {
	a := accountsApp(t)
	a.OpenOpening("esun")
	typeAmount(a.AccountsState.OpeningForm.Get(), "0−500=")
	if got := a.AccountsState.OpeningForm.Get().Amount.Display(); got != "-500" {
		t.Errorf("期初餘額顯示 %q，要 -500", got)
	}
}

func TestOKOnABlankCashCountSavesNothing(t *testing.T) {
	a := accountsApp(t)
	a.OpenCashCount("cash")
	if _, ok := a.CashCountSave(noon()); ok {
		t.Fatal("實際金額空白也存了，會把帳上餘額全部記成未記錄的支出")
	}
	typeAmount(a.AccountsState.CashCount.Get(), "0")
	sub, ok := a.CashCountSave(noon())
	if !ok {
		t.Fatalf("輸入 0 不能儲存：%s", a.AccountsState.CashCount.Get().Change.Get().Error)
	}
	if got := sub.Changes[0].(rules.NewTransaction).Entry.(rules.CashCount).ActualAmount; got != 0 {
		t.Errorf("實際金額 %d，要 0", got)
	}
}

func TestAShortcutAmountKeepsAtMostThreeDecimals(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenShortcut("kuramai://new?amount=1.23456", today)
	useSettings(a, entrySettings())
	if got := a.EntryState.Entry.Get().Amount.Display(); got != "1.235" {
		t.Errorf("顯示 %q，要 1.235", got)
	}
}

func TestBackspaceDropsTrailingZerosAndTheDotAfterTheDecimalPoint(t *testing.T) {
	for keys, want := range map[string]string{
		"0.125": "0.12", "0.105": "0.1", "10.5": "10", "0.5": "0", "0.05": "0", "0−0.5=": "0", "1.0": "1",
	} {
		t.Run(keys, func(t *testing.T) {
			a := newEntry(t, screen.Preferences{})
			typeKeys(a.EntryState.Entry.Get(), keys)
			a.EntryState.Entry.Get().Press(screen.KeyBack)
			if got := a.EntryState.Entry.Get().Amount.Display(); got != want {
				t.Errorf("⌫ 後顯示 %q，要 %q", got, want)
			}
		})
	}
}

func TestAShortcutAmountThatRoundsToZeroLeavesTheLastAmountToFill(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenShortcut("kuramai://new?amount=0.0004", today)
	useSettings(a, entrySettings())
	a.EntryState.Entry.Get().ChooseSubcategory("lunch")
	a.SetItemUsage(screen.ItemsKey{SubcategoryID: "lunch"}, sampleLunchUsage())
	a.EntryState.Entry.Get().ChooseItem("牛肉麵")
	if got := a.EntryState.Entry.Get().Amount.Display(); got != "160" {
		t.Errorf("顯示 %q，要上次金額 160", got)
	}
}
