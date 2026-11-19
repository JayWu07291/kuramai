// Package seed 產生測試環境和本機 D1 的種子資料（#168）。
//
// Worker 沒有規則，所以種子資料由規則套件算出：Build 把幾個月的假資料組成 1 次送出（在空的記憶體帳本上組裝，rules.Ledger），
// 分錄、換匯成本、稽核紀錄都是規則套件的結果。SQL 再把送出的列寫成 SQL，由重設指令套用到剛建好的 D1。
// 月彙總由 Worker 從分錄加總：重設指令在載入後用 Worker 的同一個語句重建全部月份（ADR-0010）。
//
// 資料全是編的：店家和帳戶名稱都是虛構的，沒有真實姓名（ADR-0003）。
package seed

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

// Months 是種子資料涵蓋的月數：今天所在的月份，和它之前的 5 個月。
const Months = 6

// pendingDays 是還沒有市場匯率的天數：最近這幾天記的外幣支出（台幣帳戶付）是還沒補算的估算金額。
const pendingDays = 3

// 付款帳戶。id 用好讀的字，和 api-examples 的 cash、esun 一樣。
var (
	cash    = rules.PaymentAccount{ID: "cash", Name: "現金", Currency: "TWD", IsCash: true, Icon: "wallet", SortOrder: 1}
	bank    = rules.PaymentAccount{ID: "bank", Name: "薪轉帳戶", Currency: "TWD", Icon: "landmark", SortOrder: 2}
	digital = rules.PaymentAccount{ID: "digital", Name: "數位帳戶", Currency: "TWD", Icon: "smartphone", SortOrder: 3}
	jpyBank = rules.PaymentAccount{ID: "bank-jpy", Name: "日圓活存", Currency: "JPY", Icon: "landmark", SortOrder: 4}
	jpyCash = rules.PaymentAccount{ID: "cash-jpy", Name: "日圓現金", Currency: "JPY", IsCash: true, Icon: "wallet", SortOrder: 5}
)

// archivedCategory 是在種子資料最後封存的主類別：前幾個月的交易記在它底下，之後就不再用。
const archivedCategory = "learning"

// yen 是 1 日圓：外幣金額是百分之一單位。
const yen = 100

// generator 依序產生修改。rng 的種子固定：同一個今天，產生的資料完全相同。
type generator struct {
	rng       *rand.Rand
	changes   []rules.Change
	merchants map[string]string // 店家名稱 → id
}

// Build 產生今天所在的月份和之前 5 個月的種子資料，組成 1 次送出。
// today 的日期是最後一天，時間是建立時間和稽核紀錄的時間。defaults 是 0005 migration 的預設值。
func Build(today time.Time, defaults Defaults) (rules.Commit, error) {
	g := &generator{rng: rand.New(rand.NewPCG(168, 168)), merchants: map[string]string{}}
	first := time.Date(today.Year(), today.Month()-Months+1, 1, 0, 0, 0, 0, time.UTC)
	last := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)

	for _, a := range []rules.PaymentAccount{cash, bank, digital, jpyBank, jpyCash} {
		g.changes = append(g.changes, rules.SavePaymentAccount{Account: a})
	}
	for _, name := range merchantNames {
		id := g.uuid()
		g.merchants[name] = id
		g.changes = append(g.changes, rules.SaveMerchant{Merchant: rules.Merchant{ID: id, Name: name}})
	}
	opening := first.Format(time.DateOnly)
	for _, o := range []rules.OpeningBalance{
		{Date: opening, PaymentAccountID: cash.ID, Amount: 3000},
		{Date: opening, PaymentAccountID: bank.ID, Amount: 85000},
		{Date: opening, PaymentAccountID: digital.ID, Amount: 12000},
		// 外幣帳戶的期初餘額：20,000 日圓，台幣成本 4,300，是換匯成本的起點。
		{Date: opening, PaymentAccountID: jpyBank.ID, Amount: 4300, OrigAmount: 20000 * yen},
	} {
		g.changes = append(g.changes, rules.NewTransaction{TxID: rules.OpeningTxID(o.PaymentAccountID), Entry: o})
	}

	var entries []dated
	for month := range Months {
		start := first.AddDate(0, month, 0)
		entries = append(entries, g.monthly(start, month)...)
		for d := start; d.Month() == start.Month() && !d.After(last); d = d.AddDate(0, 0, 1) {
			if month == tripMonth && d.Day() >= tripFirstDay && d.Day() <= tripLastDay {
				continue
			}
			entries = append(entries, g.daily(d)...)
		}
	}
	entries = append(entries, g.trip(first.AddDate(0, tripMonth, 0))...)
	// 還沒有匯率的估算金額：昨天在日本網站刷台幣帳戶的卡。
	yesterday := last.AddDate(0, 0, -1)
	entries = append(entries, dated{yesterday, rules.Expense{
		Item: "藍牙耳機", SubcategoryID: "electronics", PaymentAccountID: bank.ID, PaymentMethod: rules.MethodCard,
		Amount: 5980 * yen, Currency: "JPY", Note: "日本網站",
	}})
	entries = slices.DeleteFunc(entries, func(e dated) bool { return e.date.Before(first) || e.date.After(last) })
	// 依交易日排序，同一天照產生的順序：換匯成本同一天依建立時間（送出中的順序）算。
	slices.SortStableFunc(entries, func(a, b dated) int { return a.date.Compare(b.date) })
	for _, e := range entries {
		g.changes = append(g.changes, rules.NewTransaction{TxID: g.uuid(), Entry: e.entry(e.date.Format(time.DateOnly))})
	}

	// 封存放在最後：封存的主類別底下的子類別不能再記新交易，之前記的照常顯示。
	for _, c := range defaults.Categories {
		if c.ID == archivedCategory {
			c.Archived = true
			g.changes = append(g.changes, rules.SaveCategory{Category: c})
		}
	}

	// 過渡做法（#207）：仍組成 1 次送出，在空的記憶體帳本上組裝。帳本還沒有交易：
	// 每個幣別和每個付款帳戶都放進 0 筆並標成完整。
	l := rules.NewLedger(0, rules.Settings{Categories: defaults.Categories, Subcategories: defaults.Subcategories, Tags: defaults.Tags})
	var err error
	for _, c := range rules.Currencies {
		if c != rules.HomeCurrency {
			if l, err = l.WithCurrency(0, c, nil); err != nil {
				return rules.Commit{}, err
			}
		}
	}
	for _, a := range []rules.PaymentAccount{cash, bank, digital, jpyBank, jpyCash} {
		if l, err = l.WithAccount(0, a.ID, nil); err != nil {
			return rules.Commit{}, err
		}
	}
	commit, err := l.Assemble(rules.AssembleInput{
		Changes: g.changes,
		Now:     today,
		Rates:   marketRates(first, last.AddDate(0, 0, -pendingDays)),
		Actor:   "seed",
	})
	if err != nil {
		return rules.Commit{}, fmt.Errorf("規則套件擋下種子資料：%w", err)
	}
	return commit, nil
}

// marketRates 是 from 到 to（含）每一天的日圓和美元市場匯率，在固定的值附近小幅變動。
func marketRates(from, to time.Time) rules.Rates {
	jpy, usdRates := map[string]float64{}, map[string]float64{}
	for d, i := from, 0; !d.After(to); d, i = d.AddDate(0, 0, 1), i+1 {
		day := d.Format(time.DateOnly)
		jpy[day] = 0.2050 + float64(i%17)*0.0005
		usdRates[day] = 31.80 + float64(i%11)*0.05
	}
	return rules.Rates{Market: map[string]map[string]float64{"JPY": jpy, "USD": usdRates}}
}

// uuid 是 rng 產生的 UUID v4：交易和店家的 id 由 APP 產生，格式和 APP 相同。
func (g *generator) uuid() string {
	a, b := g.rng.Uint64(), g.rng.Uint64()
	a = a&^0xf000 | 0x4000
	b = b&^(0xc<<60) | 0x8<<60
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", a>>32, a>>16&0xffff, a&0xffff, b>>48, b&0xffffffffffff)
}

// between 是 lo 到 hi（含）之間的整數。
func (g *generator) between(lo, hi int64) int64 {
	return lo + g.rng.Int64N(hi-lo+1)
}

func (g *generator) chance(p float64) bool {
	return g.rng.Float64() < p
}

func (g *generator) pick(items []string) string {
	return items[g.rng.IntN(len(items))]
}
