package main

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

type heldDBJob struct {
	workDone bool
	work     func(context.Context)
	then     func()
}

type holdDBRunner struct {
	*testRunner
	hold bool
	held []*heldDBJob
}

func (r *holdDBRunner) doDB(work func(ctx context.Context), then func()) {
	if r.hold {
		r.held = append(r.held, &heldDBJob{work: work, then: then})
		return
	}
	r.testRunner.doDB(work, then)
}

func (r *holdDBRunner) runWork(idx int) {
	j := r.held[idx]
	if !j.workDone {
		j.workDone = true
		j.work(bg)
	}
}

func (r *holdDBRunner) release(idx int) {
	j := r.held[idx]
	r.runWork(idx)
	r.held = slices.Delete(r.held, idx, idx+1)
	j.then()
}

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

func commitReadingChanges(t *testing.T, a *app, changes ...rules.Change) {
	t.Helper()
	if _, err := a.back.store.Commit(bg, changes, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}
}

func findAccount(t *testing.T, base rules.Settings, id string) rules.PaymentAccount {
	t.Helper()
	for _, p := range base.PaymentAccounts {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("找不到帳戶 %q", id)
	return rules.PaymentAccount{}
}

func findSubcategory(t *testing.T, base rules.Settings, id string) rules.Subcategory {
	t.Helper()
	for _, s := range base.Subcategories {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("找不到子類別 %q", id)
	return rules.Subcategory{}
}

func findMerchant(t *testing.T, base rules.Settings, id string) rules.Merchant {
	t.Helper()
	for _, m := range base.Merchants {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("找不到店家 %q", id)
	return rules.Merchant{}
}

func startedReadingApp(t *testing.T, initialTx ...rules.Change) (*app, *appTester, rules.Settings) {
	t.Helper()
	base := readingBaseSettings()
	a, tt := startedApp(t, func(a *app) {
		a.defaults = &base
	})
	changes := initialTx
	if len(changes) == 0 {
		changes = []rules.Change{rules.NewTransaction{
			TxID:      "tx-1",
			CreatedAt: noon(),
			Entry: rules.Expense{
				Date:             today,
				SubcategoryID:    "lunch",
				MerchantID:       "bakery",
				PaymentAccountID: "cash",
				PaymentMethod:    rules.MethodCash,
				Item:             "小籠包",
				Amount:           180_000,
				Currency:         "TWD",
			},
		}}
	}
	commitReadingChanges(t, a, changes...)
	a.reload()
	jobs(a).drain()
	tt.Frame()
	return a, tt, base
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
		a, tt, base := startedReadingApp(t)
		wantTexts(t, tt, "2026 年 11 月", "麵包店・小籠包")

		bakery := findMerchant(t, base, "bakery")
		bakery.Name = "麵包店二店"
		commitReadingChanges(t, a,
			rules.SaveMerchant{Merchant: bakery},
			rules.EditTransaction{
				TxID: "tx-1",
				Entry: rules.Expense{
					Date:             today,
					SubcategoryID:    "lunch",
					MerchantID:       "bakery",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "湯包",
					Amount:           180_000,
					Currency:         "TWD",
				},
			},
		)
		a.reload()
		jobs(a).drain()
		tt.Frame()

		wantTexts(t, tt, "2026 年 11 月", "麵包店二店・湯包")
		noTexts(t, tt, "麵包店・小籠包")
	})

	t.Run("AccountPageAndAccounts", func(t *testing.T) {
		a, tt, base := startedReadingApp(t)
		tap(t, tt, "帳戶", "現金")
		jobs(a).drain()
		tt.Frame()
		wantTexts(t, tt, "現金", "麵包店・小籠包")

		cash := findAccount(t, base, "cash")
		cash.Name = "皮夾"
		cash.SortOrder = 2
		esun := findAccount(t, base, "esun")
		esun.SortOrder = 1
		bakery := findMerchant(t, base, "bakery")
		bakery.Name = "麵包店二店"
		commitReadingChanges(t, a,
			rules.SavePaymentAccount{Account: cash},
			rules.SavePaymentAccount{Account: esun},
			rules.SaveMerchant{Merchant: bakery},
			rules.NewTransaction{
				TxID:      "tx-oct-in",
				CreatedAt: noon(),
				Entry: rules.Income{
					Date:             "2026-10-15",
					SubcategoryID:    "salary",
					PaymentAccountID: "cash",
					Item:             "補款",
					Amount:           930_000,
					Currency:         "TWD",
				},
			},
		)
		a.reload()
		jobs(a).drain()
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
		a, tt, base := startedReadingApp(t)
		tap(t, tt, "記一筆")
		tt.Frame()
		wantTexts(t, tt, "午餐", "晚餐")

		tap(t, tt, "類別和標籤", "標籤")
		tt.Frame()
		wantTexts(t, tt, "旅行")
		noTexts(t, tt, "露營")

		lunch := findSubcategory(t, base, "lunch")
		lunch.Name = "早午餐"
		lunch.Swatch = 4
		bakery := findMerchant(t, base, "bakery")
		bakery.Name = "麵包店二店"
		commitReadingChanges(t, a,
			rules.SaveSubcategory{Subcategory: lunch},
			rules.SaveMerchant{Merchant: bakery},
			rules.SaveTag{Tag: rules.Tag{ID: "camp", Name: "露營"}},
			rules.NewTransaction{
				TxID:      "tx-d1",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             today,
					SubcategoryID:    "dinner",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "晚餐一",
					Amount:           120_000,
					Currency:         "TWD",
					TagIDs:           []string{"camp"},
				},
			},
			rules.NewTransaction{
				TxID:      "tx-d2",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             today,
					SubcategoryID:    "dinner",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "晚餐二",
					Amount:           150_000,
					Currency:         "TWD",
					TagIDs:           []string{"camp"},
				},
			},
		)
		a.reload()
		jobs(a).drain()
		tt.Frame()

		wantTexts(t, tt, "露營", "用過 2 次", "旅行")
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
		a, tt, _ := startedReadingApp(t)
		tap(t, tt, "設定", "定期交易", "房租，每月 5 日，下一筆 12/5", "10 號")
		tt.Frame()
		wantTexts(t, tt, "有排定日已經過了：儲存時補上 1 筆")

		commitReadingChanges(t, a, rules.NewTransaction{
			TxID:          "tx-rent-1110",
			CreatedAt:     noon(),
			RecurringID:   "rent",
			ScheduledDate: "2026-11-10",
			Entry: rules.Expense{
				Date:             "2026-11-10",
				SubcategoryID:    "lunch",
				PaymentAccountID: "esun",
				PaymentMethod:    rules.MethodRemit,
				Item:             "房租",
				Amount:           15_000_000,
				Currency:         "TWD",
			},
		})
		a.reload()
		jobs(a).drain()
		tt.Frame()

		wantTexts(t, tt, "已產生 12 次")
		noTexts(t, tt, "有排定日已經過了：儲存時補上 1 筆")
	})
}

func TestReadingApplyStaleMonthRefreshesCurrentHome(t *testing.T) {
	a, tt, base := startedReadingApp(t,
		rules.NewTransaction{
			TxID:      "tx-nov",
			CreatedAt: noon(),
			Entry: rules.Expense{
				Date:             today,
				SubcategoryID:    "lunch",
				MerchantID:       "bakery",
				PaymentAccountID: "cash",
				PaymentMethod:    rules.MethodCash,
				Item:             "小籠包",
				Amount:           180_000,
				Currency:         "TWD",
			},
		},
		rules.NewTransaction{
			TxID:      "tx-oct",
			CreatedAt: noon(),
			Entry: rules.Expense{
				Date:             "2026-10-15",
				SubcategoryID:    "lunch",
				MerchantID:       "bakery",
				PaymentAccountID: "cash",
				PaymentMethod:    rules.MethodCash,
				Item:             "十月舊拉麵",
				Amount:           180_000,
				Currency:         "TWD",
			},
		},
	)
	wantTexts(t, tt, "2026 年 11 月", "麵包店・小籠包")

	click(t, tt, "2026 年 11 月，選擇月份")
	click(t, tt, "10 月")
	jobs(a).drain()
	tt.Advance(settleTime)
	tt.Frame()
	wantTexts(t, tt, "2026 年 10 月", "麵包店・十月舊拉麵")

	bakery := findMerchant(t, base, "bakery")
	bakery.Name = "麵包店二店"
	commitReadingChanges(t, a, rules.SaveMerchant{Merchant: bakery})

	hr := &holdDBRunner{testRunner: jobs(a), hold: true}
	a.run = hr
	a.reload()
	hr.runWork(0)

	hr.hold = false
	click(t, tt, "2026 年 10 月，選擇月份")
	click(t, tt, "11 月")
	hr.drain()
	tt.Advance(settleTime)
	tt.Frame()
	wantTexts(t, tt, "2026 年 11 月", "麵包店二店・小籠包")
	noTexts(t, tt, "十月舊拉麵", "麵包店・小籠包")

	hr.release(0)
	tt.Frame()

	wantTexts(t, tt, "2026 年 11 月", "麵包店二店・小籠包")
	noTexts(t, tt, "2026 年 10 月", "十月舊拉麵", "麵包店・小籠包")
}

func TestReadingApplyStaleMonthDoesNotPopulateUnreceivedMonth(t *testing.T) {
	a, tt, _ := startedReadingApp(t, rules.NewTransaction{
		TxID:      "tx-nov",
		CreatedAt: noon(),
		Entry: rules.Expense{
			Date:             today,
			SubcategoryID:    "lunch",
			MerchantID:       "bakery",
			PaymentAccountID: "cash",
			PaymentMethod:    rules.MethodCash,
			Item:             "十一月舊便當",
			Amount:           180_000,
			Currency:         "TWD",
		},
	})
	wantTexts(t, tt, "2026 年 11 月", "麵包店・十一月舊便當")

	hr := &holdDBRunner{testRunner: jobs(a), hold: true}
	a.run = hr
	a.reload()
	hr.runWork(0)

	click(t, tt, "2026 年 11 月，選擇月份")
	click(t, tt, "10 月")
	tt.Advance(settleTime)
	tt.Frame()
	wantTexts(t, tt, "2026 年 10 月", "載入中")

	hr.release(0)
	tt.Frame()

	wantTexts(t, tt, "2026 年 10 月", "載入中")
	noTexts(t, tt, "十一月舊便當", "2026 年 11 月", "小籠包")
}

func TestReadingApplyStaleSameMonthOverviewDoesNotOverwriteNewerMonth(t *testing.T) {
	t.Run("過期同月完整刷新成功不覆蓋新十月資料與預算與店家名稱", func(t *testing.T) {
		a, tt, base := startedReadingApp(t,
			rules.NewTransaction{
				TxID:      "tx-oct-old",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             "2026-10-15",
					SubcategoryID:    "lunch",
					MerchantID:       "bakery",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "舊十月拉麵",
					Amount:           180_000,
					Currency:         "TWD",
				},
			},
			rules.SaveBudget{Budget: rules.Budget{Total: 1_000_000}},
		)

		a.showMonth("2026-10")
		jobs(a).drain()
		tt.Advance(settleTime)
		tt.Frame()
		wantTexts(t, tt, "2026 年 10 月", "麵包店・舊十月拉麵")

		hr := &holdDBRunner{testRunner: jobs(a), hold: true}
		a.run = hr
		a.reload()
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆十月完整刷新，實際 %d", len(hr.held))
		}
		hr.runWork(0)

		bakery := findMerchant(t, base, "bakery")
		bakery.Name = "麵包店新名"
		commitReadingChanges(t, a,
			rules.SaveMerchant{Merchant: bakery},
			rules.NewTransaction{
				TxID:      "tx-oct-new",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             "2026-10-20",
					SubcategoryID:    "lunch",
					MerchantID:       "bakery",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "新十月牛肉麵",
					Amount:           320_000,
					Currency:         "TWD",
				},
			},
			rules.SaveBudget{Budget: rules.Budget{Total: 2_000_000}},
		)

		hr.hold = false
		a.showMonth("2026-09")
		a.showMonth("2026-10")
		hr.drain()
		tt.Advance(settleTime)
		tt.Frame()
		wantTexts(t, tt, "2026 年 10 月", "麵包店新名・新十月牛肉麵")
		noTexts(t, tt, "麵包店・新十月牛肉麵")

		click(t, tt, "月結餘 $-500，點一下切換到預算")
		tt.Frame()
		wantTexts(t, tt, "剩餘預算", "$1,500")

		hr.release(0)
		tt.Frame()

		wantTexts(t, tt, "2026 年 10 月", "麵包店新名・新十月牛肉麵", "剩餘預算", "$1,500")
		noTexts(t, tt, "$820", "麵包店・新十月牛肉麵", "麵包店・舊十月拉麵")
	})

	t.Run("過期十月完整刷新不覆蓋切到十一月後載入的新店家名稱", func(t *testing.T) {
		a, tt, base := startedReadingApp(t,
			rules.NewTransaction{
				TxID:      "tx-nov",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             today,
					SubcategoryID:    "lunch",
					MerchantID:       "bakery",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "十一月小籠包",
					Amount:           180_000,
					Currency:         "TWD",
				},
			},
			rules.NewTransaction{
				TxID:      "tx-oct",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             "2026-10-15",
					SubcategoryID:    "lunch",
					MerchantID:       "bakery",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "十月拉麵",
					Amount:           180_000,
					Currency:         "TWD",
				},
			},
		)

		a.showMonth("2026-10")
		jobs(a).drain()
		tt.Advance(settleTime)
		tt.Frame()
		wantTexts(t, tt, "2026 年 10 月", "麵包店・十月拉麵")

		hr := &holdDBRunner{testRunner: jobs(a), hold: true}
		a.run = hr
		a.reload()
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆十月完整刷新，實際 %d", len(hr.held))
		}
		hr.runWork(0)

		bakery := findMerchant(t, base, "bakery")
		bakery.Name = "麵包店三店"
		commitReadingChanges(t, a, rules.SaveMerchant{Merchant: bakery})

		hr.hold = false
		a.showMonth("2026-11")
		hr.drain()
		tt.Advance(settleTime)
		tt.Frame()
		wantTexts(t, tt, "2026 年 11 月", "麵包店三店・十一月小籠包")
		noTexts(t, tt, "麵包店・十一月小籠包")

		hr.release(0)
		tt.Frame()

		wantTexts(t, tt, "2026 年 11 月", "麵包店三店・十一月小籠包")
		noTexts(t, tt, "麵包店・十一月小籠包", "十月拉麵")
	})

	t.Run("過期同月完整刷新失敗不覆蓋新十月畫面", func(t *testing.T) {
		a, tt, _ := startedReadingApp(t,
			rules.NewTransaction{
				TxID:      "tx-oct-ok",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             "2026-10-15",
					SubcategoryID:    "lunch",
					MerchantID:       "bakery",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "十月正常便當",
					Amount:           150_000,
					Currency:         "TWD",
				},
			},
		)

		a.showMonth("2026-10")
		jobs(a).drain()
		tt.Advance(settleTime)
		tt.Frame()
		wantTexts(t, tt, "2026 年 10 月", "麵包店・十月正常便當")

		a.hooks.overview = func(_ view.OverviewRequest, _ readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			return errorStep[view.OverviewResult](errors.New("過期十月總覽錯誤"), nil)
		}

		hr := &holdDBRunner{testRunner: jobs(a), hold: true}
		a.run = hr
		a.reload()
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆失敗的十月完整刷新，實際 %d", len(hr.held))
		}
		hr.runWork(0)

		hr.hold = false
		a.showMonth("2026-09")
		a.showMonth("2026-10")
		hr.drain()
		tt.Advance(settleTime)
		tt.Frame()
		wantTexts(t, tt, "2026 年 10 月", "麵包店・十月正常便當")
		noTexts(t, tt, "讀不到這個月的帳", "過期十月總覽錯誤")

		hr.release(0)
		tt.Frame()

		wantTexts(t, tt, "2026 年 10 月", "麵包店・十月正常便當")
		noTexts(t, tt, "讀不到這個月的帳", "過期十月總覽錯誤")
	})
}

func TestReadingApplyStaleOverviewDoesNotOverwriteNewerFeatureReads(t *testing.T) {
	t.Run("過期同帳戶完整刷新成功不覆蓋切走再切回後的新帳戶明細", func(t *testing.T) {
		a, tt, _ := startedReadingApp(t,
			rules.NewTransaction{
				TxID:      "acc-old-1",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             today,
					SubcategoryID:    "lunch",
					MerchantID:       "bakery",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "舊現金午餐",
					Amount:           100_000,
					Currency:         "TWD",
				},
			},
		)

		click(t, tt, "帳戶")
		tt.Frame()
		a.openAccount("cash")
		jobs(a).drain()
		tt.Frame()
		wantTexts(t, tt, "舊現金午餐", "$-100")

		hr := &holdDBRunner{testRunner: jobs(a), hold: true}
		a.run = hr
		a.reload()
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆帳戶完整刷新，實際 %d", len(hr.held))
		}
		hr.runWork(0)

		commitReadingChanges(t, a, rules.NewTransaction{
			TxID:      "acc-new-2",
			CreatedAt: noon(),
			Entry: rules.Expense{
				Date:             today,
				SubcategoryID:    "lunch",
				MerchantID:       "bakery",
				PaymentAccountID: "cash",
				PaymentMethod:    rules.MethodCash,
				Item:             "新現金晚餐",
				Amount:           250_000,
				Currency:         "TWD",
			},
		})

		hr.hold = false
		a.openAccount("esun")
		a.openAccount("cash")
		hr.drain()
		tt.Frame()
		wantTexts(t, tt, "新現金晚餐", "$-350")

		hr.release(0)
		tt.Frame()

		wantTexts(t, tt, "新現金晚餐", "$-350")
		noTexts(t, tt, "讀不到這個帳戶的交易")
	})

	t.Run("過期同帳戶完整刷新失敗不覆蓋切走再切回後的新帳戶明細", func(t *testing.T) {
		a, tt, _ := startedReadingApp(t,
			rules.NewTransaction{
				TxID:      "acc-err-1",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             today,
					SubcategoryID:    "lunch",
					MerchantID:       "bakery",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "現金早餐",
					Amount:           90_000,
					Currency:         "TWD",
				},
			},
		)

		click(t, tt, "帳戶")
		tt.Frame()
		a.openAccount("cash")
		jobs(a).drain()
		tt.Frame()
		wantTexts(t, tt, "現金早餐", "$-90")

		a.hooks.overview = func(_ view.OverviewRequest, _ readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			return errorStep[view.OverviewResult](errors.New("過期帳戶總覽錯誤"), nil)
		}

		hr := &holdDBRunner{testRunner: jobs(a), hold: true}
		a.run = hr
		a.reload()
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆失敗的帳戶完整刷新，實際 %d", len(hr.held))
		}
		hr.runWork(0)

		hr.hold = false
		a.openAccount("esun")
		a.openAccount("cash")
		hr.drain()
		tt.Frame()
		wantTexts(t, tt, "現金早餐", "$-90")

		hr.release(0)
		tt.Frame()

		wantTexts(t, tt, "現金早餐", "$-90")
		noTexts(t, tt, "讀不到這個帳戶的交易")
	})

	t.Run("過期同關鍵字完整刷新成功不覆蓋切走再切回後的新搜尋結果", func(t *testing.T) {
		a, tt, _ := startedReadingApp(t,
			rules.NewTransaction{
				TxID:      "srch-old-1",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             today,
					SubcategoryID:    "lunch",
					MerchantID:       "bakery",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "牛肉麵",
					Amount:           100_000,
					Currency:         "TWD",
				},
			},
		)

		click(t, tt, "搜尋")
		typeSearch(t, tt, "牛肉麵")
		wantTexts(t, tt, "牛肉麵", "$-100", "1 筆")

		hr := &holdDBRunner{testRunner: jobs(a), hold: true}
		a.run = hr
		a.reload()
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆搜尋完整刷新，實際 %d", len(hr.held))
		}
		hr.runWork(0)

		commitReadingChanges(t, a, rules.NewTransaction{
			TxID:      "srch-new-2",
			CreatedAt: noon(),
			Entry: rules.Expense{
				Date:             today,
				SubcategoryID:    "lunch",
				MerchantID:       "bakery",
				PaymentAccountID: "cash",
				PaymentMethod:    rules.MethodCash,
				Item:             "牛肉麵",
				Amount:           200_000,
				Currency:         "TWD",
			},
		})

		hr.hold = false
		a.search("咖啡")
		a.search("牛肉麵")
		hr.drain()
		tt.Frame()
		wantTexts(t, tt, "牛肉麵", "$-300", "2 筆")

		hr.release(0)
		tt.Frame()

		wantTexts(t, tt, "牛肉麵", "$-300", "2 筆")
		noTexts(t, tt, "1 筆")
	})

	t.Run("過期同關鍵字完整刷新衝突失敗不覆蓋切走再切回後的新搜尋結果", func(t *testing.T) {
		a, tt, _ := startedReadingApp(t,
			rules.NewTransaction{
				TxID:      "srch-err-1",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             today,
					SubcategoryID:    "lunch",
					MerchantID:       "bakery",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "牛肉麵",
					Amount:           100_000,
					Currency:         "TWD",
				},
			},
		)

		click(t, tt, "搜尋")
		typeSearch(t, tt, "牛肉麵")
		wantTexts(t, tt, "牛肉麵", "$-100", "1 筆")

		a.hooks.overview = func(_ view.OverviewRequest, _ readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			return errorStep[view.OverviewResult](view.ErrVersionConflict, nil)
		}

		hr := &holdDBRunner{testRunner: jobs(a), hold: true}
		a.run = hr
		a.reload()
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆衝突失敗的搜尋完整刷新，實際 %d", len(hr.held))
		}
		hr.runWork(0)

		hr.hold = false
		a.search("咖啡")
		a.search("牛肉麵")
		hr.drain()
		tt.Frame()
		wantTexts(t, tt, "牛肉麵", "$-100", "1 筆")

		hr.release(0)
		tt.Frame()

		wantTexts(t, tt, "牛肉麵", "$-100", "1 筆")
		noTexts(t, tt, "搜尋不了")
	})

	t.Run("過期同統計條件完整刷新成功不覆蓋切走再切回後的新統計結果", func(t *testing.T) {
		a, tt, _ := startedReadingApp(t,
			rules.NewTransaction{
				TxID:      "st-old-1",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             today,
					SubcategoryID:    "lunch",
					MerchantID:       "bakery",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "統計午餐",
					Amount:           100_000,
					Currency:         "TWD",
				},
			},
		)

		click(t, tt, "統計")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		wantTexts(t, tt, "總支出", "$100", "飲食")

		hr := &holdDBRunner{testRunner: jobs(a), hold: true}
		a.run = hr
		a.reload()
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆統計完整刷新，實際 %d", len(hr.held))
		}
		hr.runWork(0)

		commitReadingChanges(t, a, rules.NewTransaction{
			TxID:      "st-new-2",
			CreatedAt: noon(),
			Entry: rules.Expense{
				Date:             today,
				SubcategoryID:    "lunch",
				MerchantID:       "bakery",
				PaymentAccountID: "cash",
				PaymentMethod:    rules.MethodCash,
				Item:             "統計晚餐",
				Amount:           250_000,
				Currency:         "TWD",
			},
		})

		hr.hold = false
		click(t, tt, "收入")
		tt.Frame()
		click(t, tt, "支出")
		hr.drain()
		tt.Frame()
		tt.Advance(settleTime)
		wantTexts(t, tt, "總支出", "$350", "飲食")

		hr.release(0)
		tt.Frame()
		tt.Advance(settleTime)

		wantTexts(t, tt, "總支出", "$350", "飲食")
		noExactTexts(t, tt, "$100")
	})

	t.Run("過期同統計條件完整刷新衝突失敗不覆蓋切走再切回後的新統計結果", func(t *testing.T) {
		a, tt, _ := startedReadingApp(t,
			rules.NewTransaction{
				TxID:      "st-err-1",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             today,
					SubcategoryID:    "lunch",
					MerchantID:       "bakery",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "統計便當",
					Amount:           100_000,
					Currency:         "TWD",
				},
			},
		)

		click(t, tt, "統計")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)
		wantTexts(t, tt, "總支出", "$100", "飲食")

		a.hooks.overview = func(_ view.OverviewRequest, _ readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			return errorStep[view.OverviewResult](view.ErrVersionConflict, nil)
		}

		hr := &holdDBRunner{testRunner: jobs(a), hold: true}
		a.run = hr
		a.reload()
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆衝突失敗的統計完整刷新，實際 %d", len(hr.held))
		}
		hr.runWork(0)

		hr.hold = false
		click(t, tt, "收入")
		tt.Frame()
		click(t, tt, "支出")
		hr.drain()
		tt.Frame()
		tt.Advance(settleTime)
		wantTexts(t, tt, "總支出", "$100", "飲食")

		hr.release(0)
		tt.Frame()
		tt.Advance(settleTime)

		wantTexts(t, tt, "總支出", "$100", "飲食")
		noTexts(t, tt, "讀不到統計")
	})

	t.Run("較新完整刷新成功後舊獨立讀取停止重試且非衝突總覽錯誤不取消獨立讀取", func(t *testing.T) {
		a, tt, _ := startedReadingApp(t,
			rules.NewTransaction{
				TxID:      "feat-mix-1",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             today,
					SubcategoryID:    "lunch",
					MerchantID:       "bakery",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "牛肉麵",
					Amount:           120_000,
					Currency:         "TWD",
				},
			},
		)

		click(t, tt, "帳戶")
		tt.Frame()

		hr := &holdDBRunner{testRunner: jobs(a)}
		a.run = hr

		var accSteps int
		a.hooks.account = func(_ view.AccountRequest, real readStep[view.AccountResult]) readStep[view.AccountResult] {
			return scriptedConflict(real, 1, nil, &accSteps, nil)
		}
		hr.hold = true
		a.openAccount("cash")
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆帳戶讀取，實際 %d", len(hr.held))
		}
		hr.runWork(0)
		if accSteps != 1 {
			t.Fatalf("帳戶讀取應先執行 1 步，實際 %d", accSteps)
		}

		hr.hold = false
		a.hooks.overview = func(_ view.OverviewRequest, _ readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			return errorStep[view.OverviewResult](errors.New("普通總覽錯誤"), nil)
		}
		a.reload()
		hr.drain()
		hr.release(0)
		hr.drain()
		tt.Frame()
		if accSteps != 2 {
			t.Fatalf("非衝突總覽錯誤不得取消進行中的獨立帳戶讀取，實際執行 %d 步", accSteps)
		}
		wantTexts(t, tt, "牛肉麵", "$-120")

		a.hooks.overview = nil
		accSteps = 0
		hr.hold = true
		a.reloadAccount("cash")
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆第二次帳戶讀取，實際 %d", len(hr.held))
		}
		hr.runWork(0)
		if accSteps != 1 {
			t.Fatalf("第二次帳戶讀取應先執行 1 步，實際 %d", accSteps)
		}

		hr.hold = false
		a.reload()
		hr.drain()
		hr.release(0)
		hr.drain()
		tt.Frame()
		if accSteps != 1 {
			t.Fatalf("較新完整刷新成功後舊獨立帳戶讀取應停止重試，實際執行 %d 步", accSteps)
		}
		wantTexts(t, tt, "牛肉麵", "$-120")

		click(t, tt, "返回")
		tt.Frame()
		click(t, tt, "首頁")
		tt.Frame()
		click(t, tt, "搜尋")
		tt.Frame()

		var searchSteps int
		a.hooks.search = func(_ view.SearchRequest, real readStep[view.SearchResult]) readStep[view.SearchResult] {
			return scriptedConflict(real, 1, nil, &searchSteps, nil)
		}
		hr.hold = true
		a.search("牛肉麵")
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆搜尋讀取，實際 %d", len(hr.held))
		}
		hr.runWork(0)
		if searchSteps != 1 {
			t.Fatalf("搜尋讀取應先執行 1 步，實際 %d", searchSteps)
		}
		hr.hold = false
		a.reload()
		hr.drain()
		hr.release(0)
		hr.drain()
		tt.Frame()
		if searchSteps != 1 {
			t.Fatalf("較新完整刷新成功後舊獨立搜尋讀取應停止重試，實際執行 %d 步", searchSteps)
		}
		wantTexts(t, tt, "牛肉麵", "$-120", "1 筆")

		click(t, tt, "返回")
		tt.Frame()
		click(t, tt, "統計")
		hr.drain()
		tt.Frame()
		tt.Advance(settleTime)

		var statsSteps int
		a.hooks.stats = func(_ view.StatsRequest, real readStep[view.StatsResult]) readStep[view.StatsResult] {
			return scriptedConflict(real, 1, nil, &statsSteps, nil)
		}
		hr.hold = true
		a.reloadStats()
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆統計讀取，實際 %d", len(hr.held))
		}
		hr.runWork(0)
		if statsSteps != 1 {
			t.Fatalf("統計讀取應先執行 1 步，實際 %d", statsSteps)
		}
		hr.hold = false
		a.reload()
		hr.drain()
		hr.release(0)
		hr.drain()
		tt.Frame()
		tt.Advance(settleTime)
		if statsSteps != 1 {
			t.Fatalf("較新完整刷新成功後舊獨立統計讀取應停止重試，實際執行 %d 步", statsSteps)
		}
		wantTexts(t, tt, "總支出", "$120", "飲食")
	})
}

func TestConsecutiveQueuedWritesRefreshActiveFeatures(t *testing.T) {
	queueTwoExpenses := func(t *testing.T, a *app, prefix, item1, item2 string) {
		t.Helper()
		var err1, err2 error
		a.write(screen.Submission{
			ID: screen.NewID(),
			Changes: []rules.Change{rules.NewTransaction{
				TxID:      prefix + "-1",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             today,
					SubcategoryID:    "lunch",
					MerchantID:       "bakery",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             item1,
					Amount:           110_000,
					Currency:         "TWD",
				},
			}},
		}, "已儲存", func(err error) { err1 = err })
		a.write(screen.Submission{
			ID: screen.NewID(),
			Changes: []rules.Change{rules.NewTransaction{
				TxID:      prefix + "-2",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             today,
					SubcategoryID:    "lunch",
					MerchantID:       "bakery",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             item2,
					Amount:           90_000,
					Currency:         "TWD",
				},
			}},
		}, "已儲存", func(err error) { err2 = err })
		jobs(a).drain()
		if err1 != nil || err2 != nil {
			t.Fatalf("寫入失敗：err1=%v err2=%v", err1, err2)
		}
	}

	t.Run("帳戶明細頁連續排隊兩筆寫入皆反映最新結果", func(t *testing.T) {
		a, tt, _ := startedReadingApp(t)
		click(t, tt, "帳戶")
		tt.Frame()
		a.openAccount("cash")
		jobs(a).drain()
		tt.Frame()

		queueTwoExpenses(t, a, "acc-seq-w", "第一筆帳戶餐", "第二筆帳戶飲")
		tt.Frame()

		wantTexts(t, tt, "第一筆帳戶餐", "第二筆帳戶飲", "$-380")
		noExactTexts(t, tt, "$-290")
		noTexts(t, tt, "讀不到這個帳戶的交易")
	})

	t.Run("搜尋頁連續排隊兩筆寫入皆反映最新結果", func(t *testing.T) {
		a, tt, _ := startedReadingApp(t)
		click(t, tt, "搜尋")
		typeSearch(t, tt, "牛肉麵")

		queueTwoExpenses(t, a, "srch-seq-w", "牛肉麵", "牛肉麵")
		tt.Frame()

		wantTexts(t, tt, "牛肉麵", "合計 $-200", "2 筆")
		noTexts(t, tt, "1 筆", "搜尋不了")
	})

	t.Run("統計頁連續排隊兩筆寫入皆反映最新結果", func(t *testing.T) {
		a, tt, _ := startedReadingApp(t)
		click(t, tt, "統計")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)

		queueTwoExpenses(t, a, "st-seq-w", "統計第一餐", "統計第二飲")
		tt.Frame()
		tt.Advance(settleTime)

		wantTexts(t, tt, "總支出", "$380", "飲食")
		noExactTexts(t, tt, "$290")
	})
}

func TestOverviewConflictExhaustionInvalidatesOlderFeatureReads(t *testing.T) {
	t.Run("帳戶明細總覽衝突耗盡後舊獨立帳戶讀取停止重試且不覆蓋衝突錯誤", func(t *testing.T) {
		a, tt, _ := startedReadingApp(t)
		click(t, tt, "帳戶")
		tt.Frame()

		hr := &holdDBRunner{testRunner: jobs(a)}
		a.run = hr

		var accSteps int
		a.hooks.account = func(_ view.AccountRequest, real readStep[view.AccountResult]) readStep[view.AccountResult] {
			return scriptedConflict(real, 1, nil, &accSteps, nil)
		}
		hr.hold = true
		a.openAccount("cash")
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆帳戶讀取，實際 %d", len(hr.held))
		}
		hr.runWork(0)
		if accSteps != 1 {
			t.Fatalf("帳戶讀取應先執行 1 步，實際 %d", accSteps)
		}

		hr.hold = false
		a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			return scriptedConflict(real, 3, view.ErrVersionConflict, nil, nil)
		}
		a.reload()
		hr.drain()
		tt.Frame()
		wantTexts(t, tt, "讀不到這個帳戶的交易", "帳本正在更新，請稍後重試")

		hr.release(0)
		hr.drain()
		tt.Frame()

		if accSteps != 1 {
			t.Fatalf("總覽衝突耗盡後舊獨立帳戶讀取應停止重試，實際執行 %d 步", accSteps)
		}
		wantTexts(t, tt, "讀不到這個帳戶的交易", "帳本正在更新，請稍後重試")
	})

	t.Run("搜尋總覽衝突耗盡後舊獨立搜尋讀取停止重試且不覆蓋衝突錯誤", func(t *testing.T) {
		a, tt, _ := startedReadingApp(t,
			rules.NewTransaction{
				TxID:      "srch-exhaust-inv",
				CreatedAt: noon(),
				Entry: rules.Expense{
					Date:             today,
					SubcategoryID:    "lunch",
					MerchantID:       "bakery",
					PaymentAccountID: "cash",
					PaymentMethod:    rules.MethodCash,
					Item:             "牛肉麵",
					Amount:           150_000,
					Currency:         "TWD",
				},
			},
		)
		click(t, tt, "搜尋")
		tt.Frame()

		hr := &holdDBRunner{testRunner: jobs(a)}
		a.run = hr

		var searchSteps int
		a.hooks.search = func(_ view.SearchRequest, real readStep[view.SearchResult]) readStep[view.SearchResult] {
			return scriptedConflict(real, 1, nil, &searchSteps, nil)
		}
		hr.hold = true
		a.search("牛肉麵")
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆搜尋讀取，實際 %d", len(hr.held))
		}
		hr.runWork(0)
		if searchSteps != 1 {
			t.Fatalf("搜尋讀取應先執行 1 步，實際 %d", searchSteps)
		}

		hr.hold = false
		a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			return scriptedConflict(real, 3, view.ErrVersionConflict, nil, nil)
		}
		a.reload()
		hr.drain()
		tt.Frame()
		wantTexts(t, tt, "搜尋不了", "帳本正在更新，請稍後重試")

		hr.release(0)
		hr.drain()
		tt.Frame()

		if searchSteps != 1 {
			t.Fatalf("總覽衝突耗盡後舊獨立搜尋讀取應停止重試，實際執行 %d 步", searchSteps)
		}
		wantTexts(t, tt, "搜尋不了", "帳本正在更新，請稍後重試")
	})

	t.Run("統計總覽衝突耗盡後舊獨立統計讀取停止重試且不覆蓋衝突錯誤", func(t *testing.T) {
		a, tt, _ := startedReadingApp(t)
		click(t, tt, "統計")
		jobs(a).drain()
		tt.Frame()
		tt.Advance(settleTime)

		hr := &holdDBRunner{testRunner: jobs(a)}
		a.run = hr

		var statsSteps int
		a.hooks.stats = func(_ view.StatsRequest, real readStep[view.StatsResult]) readStep[view.StatsResult] {
			return scriptedConflict(real, 1, nil, &statsSteps, nil)
		}
		hr.hold = true
		a.reloadStats()
		if len(hr.held) != 1 {
			t.Fatalf("應暫停 1 筆統計讀取，實際 %d", len(hr.held))
		}
		hr.runWork(0)
		if statsSteps != 1 {
			t.Fatalf("統計讀取應先執行 1 步，實際 %d", statsSteps)
		}

		hr.hold = false
		a.hooks.overview = func(_ view.OverviewRequest, real readStep[view.OverviewResult]) readStep[view.OverviewResult] {
			return scriptedConflict(real, 3, view.ErrVersionConflict, nil, nil)
		}
		a.reload()
		hr.drain()
		tt.Frame()
		tt.Advance(settleTime)
		wantTexts(t, tt, "讀不到統計", "帳本正在更新，請稍後重試")

		hr.release(0)
		hr.drain()
		tt.Frame()
		tt.Advance(settleTime)

		if statsSteps != 1 {
			t.Fatalf("總覽衝突耗盡後舊獨立統計讀取應停止重試，實際執行 %d 步", statsSteps)
		}
		wantTexts(t, tt, "讀不到統計", "帳本正在更新，請稍後重試")
	})
}
