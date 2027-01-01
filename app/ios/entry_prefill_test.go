package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

type entryShown struct {
	subcategory, item, amount, payment, merchant string
}

var freshEntry = entryShown{subcategory: "午餐", item: "午餐", amount: "$0", payment: "現金", merchant: "無"}

func prefillSettings() rules.Settings {
	s := entrySettings()
	s.Merchants = append(s.Merchants, rules.Merchant{ID: "seven", Name: "7-11"}, rules.Merchant{ID: "family", Name: "全家"})
	return s
}

func prefillSpends() []rules.Change {
	var out []rules.Change
	for i, e := range []rules.Expense{
		{MerchantID: "bakery", SubcategoryID: "dinner", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Item: "可頌", Amount: 80_000},
		{MerchantID: "seven", SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Item: "茶葉蛋", Amount: 13_000},
		{SubcategoryID: "lunch", PaymentAccountID: "esun", PaymentMethod: rules.MethodRemit, Item: "牛肉麵", Amount: 160_000},
		{SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Item: "便當", Amount: 100_000},
	} {
		e.Date, e.Currency = "2026-10-05", rules.HomeCurrency
		out = append(out, rules.NewTransaction{TxID: e.Item, CreatedAt: noon().Add(time.Duration(i) * time.Minute), Entry: e})
	}
	return out
}

func prefillApp(t *testing.T) (*app, *appTester) {
	t.Helper()
	base := prefillSettings()
	a, tt := startedApp(t, func(a *app) { a.defaults = &base })
	commitReadingChanges(t, a, prefillSpends()...)
	reloaded(a, tt)
	tap(t, tt, "記一筆")
	settleReads(a, tt)
	hidePad(t, tt)
	wantEntry(t, tt, "剛開的記帳頁", freshEntry)
	return a, tt
}

func shownEntry(t *testing.T, tt *appTester) entryShown {
	t.Helper()
	texts := tt.Texts()
	after := func(labels ...string) string {
		t.Helper()
		for i := range texts {
			if rest := texts[i:]; len(rest) > len(labels) && slices.Equal(rest[:len(labels)], labels) {
				return rest[len(labels)]
			}
		}
		t.Fatalf("沒有 %q：texts %q", labels, texts)
		return ""
	}
	out := entryShown{item: after("品項"), amount: after("金額"), payment: after("付款", "付款"), merchant: after("店家", "店家")}
	for _, name := range []string{"午餐", "晚餐"} {
		if access(t, tt, name).Checked {
			out.subcategory += name
		}
	}
	return out
}

func wantEntry(t *testing.T, tt *appTester, when string, want entryShown) {
	t.Helper()
	tt.Frame()
	if got := shownEntry(t, tt); got != want {
		t.Errorf("%s顯示 %+v，要 %+v", when, got, want)
	}
}

func merchantNotes(tt *appTester) map[string]string {
	texts := tt.Texts()
	notes := map[string]string{}
	for i, label := range texts {
		name, ok := strings.CutPrefix(label, "選 ")
		if !ok {
			continue
		}
		notes[name] = ""
		if i+2 < len(texts) && !strings.HasPrefix(texts[i+2], "選 ") {
			notes[name] = texts[i+2]
		}
	}
	return notes
}

func wantNotes(t *testing.T, tt *appTester, when, bakery, seven string) {
	t.Helper()
	tt.Frame()
	got := merchantNotes(tt)
	for name, want := range map[string]string{"麵包店": bakery, "7-11": seven, "全家": ""} {
		if note, ok := got[name]; !ok || note != want {
			t.Errorf("%s，%s的說明 %q（有這一列：%v），要 %q", when, name, note, ok, want)
		}
	}
}

func chooseMerchant(t *testing.T, a *app, tt *appTester, name string) {
	t.Helper()
	tap(t, tt, "店家", name)
	settleReads(a, tt)
}

func chooseSubcategoryAndPayment(t *testing.T, a *app, tt *appTester) {
	t.Helper()
	tap(t, tt, "午餐", "付款", "玉山", "匯款")
	settleReads(a, tt)
}

func TestTheMerchantPageSaysOnlyWhatIsStillFilled(t *testing.T) {
	a, tt := prefillApp(t)
	tap(t, tt, "店家")
	wantNotes(t, tt, "沒有選過欄位", "帶入：晚餐・玉山・刷卡・可頌", "帶入：午餐・現金・茶葉蛋")
	tap(t, tt, "返回")

	chooseSubcategoryAndPayment(t, a, tt)
	tap(t, tt, "店家")
	wantNotes(t, tt, "選過子類別和付款", "帶入：可頌", "帶入：茶葉蛋")
	tap(t, tt, "返回")

	typeEntryItem(t, tt, "吐司")
	hidePad(t, tt)
	tap(t, tt, "店家")
	wantNotes(t, tt, "全部選過", "保留已選欄位", "保留已選欄位")
	assertCleanReactivity(t, tt.Tester)
}

func TestChoosingAMerchantKeepsTheChosenFields(t *testing.T) {
	a, tt := prefillApp(t)
	chooseSubcategoryAndPayment(t, a, tt)
	chosen := entryShown{subcategory: "午餐", item: "午餐", amount: "$0", payment: "玉山・匯款", merchant: "無"}
	wantEntry(t, tt, "選了子類別和付款後", chosen)

	chooseMerchant(t, a, tt, "選 7-11")
	filled := chosen
	filled.item, filled.merchant = "茶葉蛋", "7-11"
	wantEntry(t, tt, "選 7-11 後", filled)

	chooseMerchant(t, a, tt, "選 麵包店")
	filled.item, filled.merchant = "可頌", "麵包店"
	wantEntry(t, tt, "改選麵包店後", filled)

	chooseMerchant(t, a, tt, "不填店家")
	wantEntry(t, tt, "改成不填店家後", chosen)
	assertCleanReactivity(t, tt.Tester)
}

func TestChoosingNoMerchantRestoresWhatTheMerchantFilled(t *testing.T) {
	a, tt := prefillApp(t)
	chooseMerchant(t, a, tt, "選 麵包店")
	wantEntry(t, tt, "選麵包店後", entryShown{subcategory: "晚餐", item: "可頌", amount: "$0", payment: "玉山・刷卡", merchant: "麵包店"})
	chooseMerchant(t, a, tt, "選 全家")
	kept := freshEntry
	kept.merchant = "全家"
	wantEntry(t, tt, "改選沒用過的全家後", kept)
	chooseMerchant(t, a, tt, "選 麵包店")
	chooseMerchant(t, a, tt, "不填店家")
	wantEntry(t, tt, "改成不填店家後", freshEntry)
	assertCleanReactivity(t, tt.Tester)
}

func TestLeavingAFrequentItemRestoresThePaymentAndTheAmount(t *testing.T) {
	for _, tc := range []struct {
		name  string
		leave func(t *testing.T, tt *appTester)
		item  string
	}{
		{"再點一次晶片", func(t *testing.T, tt *appTester) { tap(t, tt, "常用品項：牛肉麵") }, "午餐"},
		{"改打別的品項", func(t *testing.T, tt *appTester) {
			typeEntryItem(t, tt, "湯")
			hidePad(t, tt)
		}, "牛肉麵湯"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := prefillApp(t)
			tap(t, tt, "常用品項：牛肉麵")
			settleReads(a, tt)
			wantEntry(t, tt, "點常用品項後", entryShown{subcategory: "午餐", item: "牛肉麵", amount: "$160", payment: "玉山・匯款", merchant: "無"})

			tc.leave(t, tt)
			settleReads(a, tt)
			want := freshEntry
			want.item = tc.item
			wantEntry(t, tt, tc.name+"後", want)
			assertCleanReactivity(t, tt.Tester)
		})
	}
}

func TestArchivingAnAccountUpdatesTheOpenMerchantPage(t *testing.T) {
	a, tt := prefillApp(t)
	tap(t, tt, "店家")
	wantNotes(t, tt, "封存前", "帶入：晚餐・玉山・刷卡・可頌", "帶入：午餐・現金・茶葉蛋")
	tt.Advance(settleTime)

	row := access(t, tt, "選 麵包店").Bounds
	finger := ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2}
	tt.Press(finger, 0)
	commitReadingChanges(t, a, archivedAccount(t, prefillSettings(), "esun"))
	reloaded(a, tt)
	wantNotes(t, tt, "封存玉山後", "帶入：晚餐・可頌", "帶入：午餐・現金・茶葉蛋")

	tt.Release(finger)
	tt.Frame()
	settleReads(a, tt)
	if sh := a.entry.sheet.Peek(); sh != sheetNone {
		t.Fatalf("按著麵包店時更新了說明，放開後沒有選到店家：sheet %v", sh)
	}
	wantEntry(t, tt, "選麵包店後", entryShown{subcategory: "晚餐", item: "可頌", amount: "$0", payment: "現金", merchant: "麵包店"})
	assertCleanReactivity(t, tt.Tester)
}
