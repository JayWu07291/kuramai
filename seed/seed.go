// Package seed 產生測試環境和本機 D1 的種子資料（#168、#208）。
//
// Worker 沒有規則，所以種子資料由規則套件算出：Build 把幾個月的假資料組成依序排列的送出，每個在記憶體帳本上組裝（rules.Ledger）。
// 分錄、換匯成本、連帶交易、稽核紀錄都是規則套件的結果。重設指令把送出依序送到 `POST /api/commit`：
// 種子資料走真的寫入路徑，Worker 的格式檢查和月彙總（ADR-0010）也跑過 1 次。
//
// 資料全是編的：店家和帳戶名稱都是虛構的，沒有真實姓名（ADR-0003）。
package seed

import (
	"errors"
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

// generator 產生交易內容和 id。rng 的種子固定：同一個今天，產生的資料完全相同。
type generator struct {
	rng       *rand.Rand
	merchants map[string]string // 店家名稱 → id
}

// Request 是 1 個送出的請求本文（api-examples/commit-request.json）：重設指令依序把它們送到 `POST /api/commit`。
type Request struct {
	CommitID      string `json:"commitId"`
	LedgerVersion int    `json:"ledgerVersion"`
	rules.Commit
}

// weekStarts 是每個月各週的第 1 天：22 日到月底算 1 週。
var weekStarts = []int{1, 8, 15, 22}

// Build 產生今天所在的月份和之前 5 個月的種子資料，組成依序排列的送出：第 1 個放設定和開帳，之後每週 1 個（見 weekStarts）。
// 送出寫進剛套用完 migration 的 D1：第 i 個（0 開始）讀到的帳本版本號是 i，全部寫完後帳本版本號等於送出的數目。
// 每個送出在記憶體帳本上組裝，套用後再組裝下一個，和 APP 的同步套件相同。
// today 的日期是最後一天，時間是最後一個送出的時間。defaults 是 0005 migration 的預設值。
func Build(today time.Time, defaults Defaults) ([]Request, error) {
	g := &generator{rng: rand.New(rand.NewPCG(168, 168)), merchants: map[string]string{}}
	first := time.Date(today.Year(), today.Month()-Months+1, 1, 0, 0, 0, 0, time.UTC)
	last := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	s := &sender{
		g:      g,
		ledger: rules.NewLedger(0, rules.Settings{Categories: defaults.Categories, Subcategories: defaults.Subcategories, Tags: defaults.Tags}),
		rates:  marketRates(first, last.AddDate(0, 0, -pendingDays)),
	}
	// 送出的時間：那個送出的最後一天的中午（today 的時區）。最後一個送出是 today。
	at := func(d time.Time) time.Time {
		if !d.Before(last) {
			return today
		}
		return time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, today.Location())
	}

	// 第 1 個送出：付款帳戶、店家和開帳。
	var changes []rules.Change
	for _, a := range []rules.PaymentAccount{cash, bank, digital, jpyBank, jpyCash} {
		changes = append(changes, rules.SavePaymentAccount{Account: a})
	}
	for _, name := range merchantNames {
		id := g.uuid()
		g.merchants[name] = id
		changes = append(changes, rules.SaveMerchant{Merchant: rules.Merchant{ID: id, Name: name}})
	}
	opening := first.Format(time.DateOnly)
	for _, o := range []rules.OpeningBalance{
		{Date: opening, PaymentAccountID: cash.ID, Amount: 3000},
		{Date: opening, PaymentAccountID: bank.ID, Amount: 85000},
		{Date: opening, PaymentAccountID: digital.ID, Amount: 12000},
		// 外幣帳戶的期初餘額：20,000 日圓，台幣成本 4,300，是換匯成本的起點。
		{Date: opening, PaymentAccountID: jpyBank.ID, Amount: 4300, OrigAmount: 20000 * yen},
	} {
		changes = append(changes, rules.NewTransaction{TxID: rules.OpeningTxID(o.PaymentAccountID), Entry: o})
	}
	if err := s.send(changes, at(first)); err != nil {
		return nil, err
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
	// 依交易日排序，同一天照產生的順序：建立時間依這個順序（見下面的送出），換匯成本同一天依建立時間算。
	slices.SortStableFunc(entries, func(a, b dated) int { return a.date.Compare(b.date) })

	// 之後每週 1 個送出：那一週的新交易。每個月第 1 週的送出再加上前一個月的 1 筆修改和 1 筆刪除（記帳後才發現記錯）。
	// 每月 1 個送出在 kuramai-test 要 11–24 ms CPU，超過 Workers Free 的 10 ms，所以單位是週（#208）。
	var previous, current []sentEntry
	for month := range Months {
		monthStart := first.AddDate(0, month, 0)
		previous, current = current, nil
		for w, day := range weekStarts {
			start := monthStart.AddDate(0, 0, day-1)
			if start.After(last) {
				break
			}
			end := monthStart.AddDate(0, 1, -1)
			if w+1 < len(weekStarts) {
				end = monthStart.AddDate(0, 0, weekStarts[w+1]-2)
			}
			changes = nil
			sendAt := at(end)
			// 建立時間是使用者按下儲存的時間：交易日當天 9 點起，同一天照產生的順序每筆晚 1 分鐘。
			// 今天的交易從送出前 1 小時起每筆晚 1 秒：建立時間不晚於送出的時間（today 可能還不到 9 點）。
			// 換匯成本同一天依建立時間算，所以同一天的順序就是產生的順序。
			var day, base time.Time
			step, nth := time.Minute, 0
			for _, e := range entries {
				if e.date.Before(start) || e.date.After(end) {
					continue
				}
				if !e.date.Equal(day) {
					day, nth = e.date, 0
					base, step = time.Date(day.Year(), day.Month(), day.Day(), 9, 0, 0, 0, today.Location()), time.Minute
					if !day.Before(last) {
						base, step = sendAt.Add(-time.Hour), time.Second
					}
				}
				saved := base.Add(time.Duration(nth) * step)
				nth++
				id := g.uuid()
				entry := e.entry(e.date.Format(time.DateOnly))
				current = append(current, sentEntry{id, entry})
				changes = append(changes, rules.NewTransaction{TxID: id, Entry: entry, CreatedAt: saved})
			}
			// 現金盤點：盤點月的下個月第 1 週，盤點盤點月最後一天的錢包；第 2 週補記盤點日之前忘了記的現金支出，
			// 盤點成為連帶交易，差額跟著重算（GLOSSARY「現金盤點」）。
			if month == countMonth+1 {
				countDate := monthStart.AddDate(0, 0, -1).Format(time.DateOnly)
				switch w {
				case 0:
					count, err := s.cashCount(countDate)
					if err != nil {
						return nil, err
					}
					changes = append(changes, count)
				case 1:
					forgot := g.twd("補記：夜市小吃", "late-night", "", cash, rules.MethodCash, 180)
					forgot.Date = monthStart.AddDate(0, -1, 15).Format(time.DateOnly)
					changes = append(changes, rules.NewTransaction{TxID: g.uuid(), Entry: forgot})
				}
			}
			if w == 0 {
				changes = append(changes, corrections(previous)...)
				// 日本旅行的下個月補記一筆出發前就做的兌換：交易日比旅行中的日圓支出早，換匯成本改變，
				// 那些支出的台幣金額跟著重算（連帶交易）。
				if month == tripMonth+1 {
					changes = append(changes, rules.NewTransaction{TxID: g.uuid(), Entry: rules.Transfer{
						Date: first.AddDate(0, tripMonth, 1).Format(time.DateOnly), Item: "補記：出發前換日圓",
						FromAccountID: bank.ID, ToAccountID: jpyBank.ID, Amount: 8800, ToAmount: 40000 * yen,
					}})
				}
			}
			// 封存放在最後一個送出的最後：封存的主類別底下的子類別不能再記新交易，之前記的照常顯示。
			if month == Months-1 && end.Compare(last) >= 0 {
				for _, c := range defaults.Categories {
					if c.ID == archivedCategory {
						c.Archived = true
						changes = append(changes, rules.SaveCategory{Category: c})
					}
				}
			}
			if err := s.send(changes, sendAt); err != nil {
				return nil, err
			}
		}
	}
	return s.sent, nil
}

// sentEntry 是送出過的新交易：之後的送出修改或刪除它。
type sentEntry struct {
	id    string
	entry rules.Entry
}

// corrections 是對前一個月的交易的修改和刪除：第 1 筆午餐的金額改多 20 元並補上備註，第 1 筆飲料刪除。
// 這些交易都只新增過 1 次，排入時看到的版本是 1：連帶交易不改版本（rules.Ledger.Apply）。
func corrections(previous []sentEntry) []rules.Change {
	var out []rules.Change
	var edited, deleted bool
	for _, s := range previous {
		e, ok := s.entry.(rules.Expense)
		if !ok {
			continue
		}
		switch {
		case !edited && e.SubcategoryID == "lunch":
			e.Amount += 20
			e.Note = "加了滷蛋"
			out = append(out, rules.EditTransaction{TxID: s.id, Entry: e, SeenVersion: 1})
			edited = true
		case !deleted && e.SubcategoryID == "drinks":
			out = append(out, rules.DeleteTransaction{TxID: s.id, SeenVersion: 1})
			deleted = true
		}
	}
	return out
}

// countMonth 是做現金盤點的月份（第 2 個月）。盤點在下個月送出，所以它要比最後一個月早。
const countMonth = 1

// cashCount 是盤點現金帳戶在 date 當天結束時的錢包：實際金額是帳上餘額捨去到百元，少的零錢記成未記錄的現金支出。
// 帳上餘額讀記憶體帳本：盤點日之前的交易都已經送出。
func (s *sender) cashCount(date string) (rules.Change, error) {
	book, err := s.ledger.BookBalance(cash.ID, date, "")
	if err != nil {
		return nil, err
	}
	return rules.NewTransaction{TxID: s.g.uuid(), Entry: rules.CashCount{
		Date: date, PaymentAccountID: cash.ID, ActualAmount: max(0, book-book%100),
	}}, nil
}

// maxReads 是一個送出最多補讀幾輪：每輪補上這一輪缺少的全部項目，正常 2 輪內就夠。
const maxReads = 5

// sender 依序組裝送出，每個組裝完就套用到記憶體帳本，和同步套件在 Worker 回 200 後套用相同。
type sender struct {
	g      *generator
	ledger rules.Ledger
	rates  rules.Rates
	sent   []Request
}

// send 把 changes 組成下一個送出。組裝回傳「缺少」的清單時，照清單把讀取放進記憶體帳本，再組裝。
//
// 讀取的內容：記憶體帳本從空的 D1 開始，套用過之前的每一個送出，所以它已經有 D1 中的每一筆交易，
// 照清單讀到的交易都已經在帳本中。放進 0 筆交易，只把那個幣別或帳戶標成完整，結果和放進讀到的交易相同。
//
// 還沒有建立時間的新交易（開帳、現金盤點、補記、修正）是在送出的時候記的：建立時間是 now，依修改的順序每筆晚 1 秒。
func (s *sender) send(changes []rules.Change, now time.Time) error {
	version := len(s.sent)
	l := s.ledger
	added := 0
	for i, c := range changes {
		if n, ok := c.(rules.NewTransaction); ok && n.CreatedAt.IsZero() {
			n.CreatedAt = now.Add(time.Duration(added) * time.Second)
			changes[i] = n
			added++
		}
	}
	rates := s.rates
	for range maxReads {
		commit, err := l.Assemble(rules.AssembleInput{Changes: changes, Now: now, Rates: rates, Actor: "seed"})
		var missing *rules.MissingError
		if errors.As(err, &missing) {
			for _, item := range missing.Items {
				switch item.Kind {
				case rules.MissingCurrency:
					l, err = l.WithCurrency(version, item.ID, nil)
				case rules.MissingAccount:
					l, err = l.WithAccount(version, item.ID, nil)
				case rules.MissingMarketRate:
					// s.rates 是種子資料的全部匯率：最近幾天（pendingDays）的取不到。必要的項目取不到時，組裝失敗。
					rates.Unavailable = append(slices.Clone(rates.Unavailable), rules.RateDay{Currency: item.ID, Date: item.Date})
					err = nil
				default:
					// 目標交易都是之前的送出新增的，一定在帳本中。
					return fmt.Errorf("第 %d 個送出缺少 %s %s", version+1, item.Kind, item.ID)
				}
				if err != nil {
					return err
				}
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("規則套件擋下第 %d 個送出：%w", version+1, err)
		}
		s.sent = append(s.sent, Request{CommitID: s.g.uuid(), LedgerVersion: version, Commit: commit})
		s.ledger = l.Apply(commit, version+1)
		return nil
	}
	return fmt.Errorf("第 %d 個送出補讀 %d 輪後還缺少內容", version+1, maxReads)
}

// marketRates 是 from 到 to（含）每一天的日圓和美元市場匯率（× 10^8 的整數），在固定的值附近小幅變動：
// 日圓 0.2050 起每天加 0.0005，美元 31.80 起每天加 0.05。
func marketRates(from, to time.Time) rules.Rates {
	jpy, usdRates := map[string]int64{}, map[string]int64{}
	for d, i := from, int64(0); !d.After(to); d, i = d.AddDate(0, 0, 1), i+1 {
		day := d.Format(time.DateOnly)
		jpy[day] = 20_500_000 + i%17*50_000
		usdRates[day] = 3_180_000_000 + i%11*5_000_000
	}
	return rules.Rates{Market: map[string]map[string]int64{"JPY": jpy, "USD": usdRates}}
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
