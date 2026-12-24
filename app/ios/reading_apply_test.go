package main

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

func readingBaseSettings() rules.Settings {
	base := entrySettings()
	base.RecurringRules = []rules.RecurringRule{{
		ID:             "rent",
		Kind:           rules.KindExpense,
		SubcategoryID:  "lunch",
		AccountID:      "esun",
		PaymentMethod:  rules.MethodRemit,
		Item:           "房租",
		Amount:         15_000_000,
		Currency:       "TWD",
		Freq:           rules.FreqMonthly,
		Interval:       1,
		MonthDays:      []int{5},
		StartDate:      "2026-01-05",
		EndKind:        rules.EndNever,
		LastGenerated:  "2026-11-05",
		GeneratedCount: 11,
	}}
	return base
}

func readingUpdatedSettings(base rules.Settings) rules.Settings {
	updated := base
	updated.PaymentAccounts = slices.Clone(base.PaymentAccounts)
	for i := range updated.PaymentAccounts {
		switch updated.PaymentAccounts[i].ID {
		case "cash":
			updated.PaymentAccounts[i].Name = "皮夾"
			updated.PaymentAccounts[i].SortOrder = 2
		case "esun":
			updated.PaymentAccounts[i].SortOrder = 1
		}
	}
	updated.Subcategories = slices.Clone(base.Subcategories)
	for i := range updated.Subcategories {
		if updated.Subcategories[i].ID == "lunch" {
			updated.Subcategories[i].Name = "早午餐"
			updated.Subcategories[i].Swatch = 4
		}
	}
	updated.Merchants = slices.Clone(base.Merchants)
	for i := range updated.Merchants {
		if updated.Merchants[i].ID == "bakery" {
			updated.Merchants[i].Name = "麵包店二店"
		}
	}
	updated.Tags = append(slices.Clone(base.Tags), rules.Tag{ID: "camp", Name: "露營"})
	moved := base.RecurringRules[0]
	moved.LastGenerated = "2026-11-10"
	moved.GeneratedCount = 12
	updated.RecurringRules = []rules.RecurringRule{moved}
	return updated
}

func readingSampleTx(id, date, item string) rules.TransactionRow {
	lunch := "lunch"
	bakery := "bakery"
	method := rules.MethodCash
	return rules.TransactionRow{
		ID:            id,
		Kind:          rules.KindExpense,
		Date:          date,
		Item:          item,
		SubcategoryID: &lunch,
		MerchantID:    &bakery,
		AccountID:     "cash",
		PaymentMethod: &method,
		OrigCurrency:  "TWD",
		OrigAmount:    180_000,
		AccountDelta:  -180_000,
		SubcatAmount:  180_000,
		CreatedAt:     "2026-11-12T04:00:00Z",
		UpdatedAt:     "2026-11-12T04:00:00Z",
	}
}

func startedReadingApp(t *testing.T) (*app, *appTester, rules.Settings, rules.TransactionRow) {
	t.Helper()
	base := readingBaseSettings()
	a, tt := startedApp(t, func(a *app) {
		a.defaults = &base
	})
	tx := readingSampleTx("tx-1", today, "小籠包")
	add := rules.NewTransaction{
		TxID:      tx.ID,
		CreatedAt: noon(),
		Entry: rules.Expense{
			Date:             tx.Date,
			SubcategoryID:    *tx.SubcategoryID,
			MerchantID:       *tx.MerchantID,
			PaymentAccountID: tx.AccountID,
			PaymentMethod:    *tx.PaymentMethod,
			Item:             tx.Item,
			Amount:           tx.OrigAmount,
			Currency:         tx.OrigCurrency,
		},
	}
	if _, err := a.back.store.Commit(bg, []rules.Change{add}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}
	a.reload()
	jobs(a).drain()
	tt.Frame()
	return a, tt, base, tx
}

func readingAccountsAndDetail(updated rules.Settings, tx rules.TransactionRow) (view.AccountsData, view.AccountDetailData) {
	var cash, esun rules.PaymentAccount
	for _, p := range updated.PaymentAccounts {
		switch p.ID {
		case "cash":
			cash = p
		case "esun":
			esun = p
		}
	}
	accounts := view.AccountsData{
		CashAndBank: []view.AccountSummary{
			{Account: esun, Balance: 0},
			{Account: cash, Balance: 750_000},
		},
	}
	detail := view.AccountDetailData{
		Summary: view.AccountSummary{Account: cash, Balance: 750_000},
		MonthGroups: []view.AccountMonthGroup{
			{Month: "2026-11", MonthNet: -180_000, Transactions: []view.TransactionView{{Row: tx}}},
		},
	}
	return accounts, detail
}

func readingFor(month, account string, s rules.Settings, home view.HomeMonthData, accounts view.AccountsData, detail *view.AccountDetailData) reading {
	return reading{
		readFor:  readFor{month: month, today: today, account: account},
		settings: s,
		home:     home,
		accounts: accounts,
		detail:   detail,
	}
}

func noExactTexts(t *testing.T, tt *appTester, absent ...string) {
	t.Helper()
	texts := tt.Texts()
	for _, w := range absent {
		if slices.Contains(texts, w) {
			t.Errorf("仍有 %q：texts %q", w, texts)
		}
	}
}

func TestReadingApplyRefreshesAllDomains(t *testing.T) {
	t.Run("Home", func(t *testing.T) {
		a, tt, base, tx := startedReadingApp(t)
		wantTexts(t, tt, "2026 年 11 月", "麵包店・小籠包")

		updated := readingUpdatedSettings(base)
		accounts, _ := readingAccountsAndDetail(updated, tx)
		newTx := tx
		newTx.Item = "湯包"
		newHome := monthOf(newTx)
		r := readingFor("2026-11", "", updated, newHome, accounts, nil)
		r.apply(&a.state)
		tt.Frame()

		wantTexts(t, tt, "2026 年 11 月", "麵包店二店・湯包")
		noTexts(t, tt, "麵包店・小籠包")
	})

	t.Run("AccountPageAndAccounts", func(t *testing.T) {
		a, tt, base, tx := startedReadingApp(t)
		tap(t, tt, "帳戶", "現金")
		jobs(a).drain()
		tt.Frame()
		wantTexts(t, tt, "現金", "麵包店・小籠包")

		updated := readingUpdatedSettings(base)
		accounts, detail := readingAccountsAndDetail(updated, tx)
		r := readingFor("2026-11", "cash", updated, monthOf(tx), accounts, &detail)
		r.apply(&a.state)
		tt.Frame()

		wantTexts(t, tt, "皮夾", "$750", "麵包店二店・小籠包")
		noTexts(t, tt, "麵包店・小籠包")

		click(t, tt, "返回")
		tt.Frame()
		wantTexts(t, tt, "玉山", "皮夾", "$750")
		esunBounds := access(t, tt, "玉山，$0").Bounds
		walletBounds := access(t, tt, "皮夾，$750").Bounds
		if esunBounds.Y >= walletBounds.Y {
			t.Errorf("帳戶順序沒有更新：玉山 Y=%v，皮夾 Y=%v", esunBounds.Y, walletBounds.Y)
		}
	})

	t.Run("EntryAndCategories", func(t *testing.T) {
		a, tt, base, tx := startedReadingApp(t)
		tap(t, tt, "記一筆")
		tt.Frame()
		wantTexts(t, tt, "午餐", "晚餐")

		tap(t, tt, "類別和標籤", "標籤")
		tt.Frame()
		wantTexts(t, tt, "旅行")
		noTexts(t, tt, "露營")

		updated := readingUpdatedSettings(base)
		accounts, _ := readingAccountsAndDetail(updated, tx)
		r := readingFor("2026-11", "", updated, monthOf(tx), accounts, nil)
		r.subUses = rules.Uses{Counts: map[string]int{"dinner": 9, "lunch": 1}}
		r.mtUses = rules.MerchantTagUses{Tags: rules.Uses{Counts: map[string]int{"camp": 7}}}
		r.apply(&a.state)
		tt.Frame()

		wantTexts(t, tt, "露營", "用過 7 次", "旅行")
		click(t, tt, "店家")
		tt.Frame()
		wantTexts(t, tt, "麵包店二店")
		noExactTexts(t, tt, "麵包店")

		click(t, tt, "返回")
		tt.Frame()
		wantTexts(t, tt, "早午餐", "晚餐")
		noExactTexts(t, tt, "午餐")

		tap(t, tt, "關閉", "記一筆")
		tt.Frame()
		dinnerBounds := access(t, tt, "晚餐").Bounds
		brunchBounds := access(t, tt, "早午餐").Bounds
		if dinnerBounds.Y > brunchBounds.Y || (dinnerBounds.Y == brunchBounds.Y && dinnerBounds.X >= brunchBounds.X) {
			t.Errorf("重新開啟記帳頁後子類別順序沒有更新：晚餐=%+v，早午餐=%+v", dinnerBounds, brunchBounds)
		}
	})

	t.Run("RecurringForm", func(t *testing.T) {
		a, tt, base, tx := startedReadingApp(t)
		tap(t, tt, "設定", "定期交易", "房租，每月 5 日，下一筆 12/5", "10 號")
		tt.Frame()
		wantTexts(t, tt, "有排定日已經過了：儲存時補上 1 筆")

		updated := readingUpdatedSettings(base)
		accounts, _ := readingAccountsAndDetail(updated, tx)
		r := readingFor("2026-11", "", updated, monthOf(tx), accounts, nil)
		r.apply(&a.state)
		tt.Frame()

		wantTexts(t, tt, "已產生 12 次")
		noTexts(t, tt, "有排定日已經過了：儲存時補上 1 筆")
	})
}

func TestReadingApplyStaleMonthRefreshesCurrentHome(t *testing.T) {
	a, tt, base, tx := startedReadingApp(t)
	wantTexts(t, tt, "2026 年 11 月", "麵包店・小籠包")

	updated := readingUpdatedSettings(base)
	accounts, _ := readingAccountsAndDetail(updated, tx)
	staleTx := readingSampleTx("tx-oct", "2026-10-15", "十月舊拉麵")
	staleHome := view.HomeMonthData{
		Month: "2026-10",
		Days:  []view.DayGroup{{Date: staleTx.Date, Transactions: []view.TransactionView{{Row: staleTx}}}},
	}
	r := readingFor("2026-10", "", updated, staleHome, accounts, nil)
	r.apply(&a.state)
	tt.Frame()

	wantTexts(t, tt, "2026 年 11 月", "麵包店二店・小籠包")
	noTexts(t, tt, "2026 年 10 月", "十月舊拉麵", "麵包店・小籠包")
}

func TestReadingApplyStaleMonthDoesNotPopulateUnreceivedMonth(t *testing.T) {
	a, tt, base, tx := startedReadingApp(t)
	wantTexts(t, tt, "2026 年 11 月", "麵包店・小籠包")

	click(t, tt, "2026 年 11 月，選擇月份")
	click(t, tt, "10 月")
	tt.Advance(settleTime)
	tt.Frame()
	wantTexts(t, tt, "2026 年 10 月", "載入中")

	accounts, _ := readingAccountsAndDetail(base, tx)
	staleTx := readingSampleTx("tx-nov", today, "十一月舊便當")
	r := readingFor("2026-11", "", base, monthOf(staleTx), accounts, nil)
	r.apply(&a.state)
	tt.Frame()

	wantTexts(t, tt, "2026 年 10 月", "載入中")
	noTexts(t, tt, "十一月舊便當", "2026 年 11 月", "小籠包")
}
