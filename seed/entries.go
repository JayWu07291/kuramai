package seed

import (
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

// 虛構的店家，不用真實的店名或人名（ADR-0003）。
var merchantNames = []string{
	"巷口早餐店", "學餐便當", "老街牛肉麵", "轉角手搖飲", "社區超市", "二手書店", "線上課程平台",
	"影音串流", "雲端硬碟", "街角拉麵屋", "車站紀念品店", "藥局",
}

// 日本旅行：第 4 個月的 9 日到 14 日。出發前換日圓，旅行中台幣的日常開銷暫停。
const (
	tripMonth    = 3
	tripFirstDay = 9
	tripLastDay  = 14
)

// dated 是還沒填交易日的交易內容。
type dated struct {
	date time.Time
	e    rules.Entry
}

// entry 是填上交易日的交易內容。
func (d dated) entry(date string) rules.Entry {
	switch e := d.e.(type) {
	case rules.Expense:
		e.Date = date
		return e
	case rules.Income:
		e.Date = date
		return e
	case rules.Transfer:
		e.Date = date
		return e
	}
	panic("種子資料只產生支出、收入和轉帳")
}

func on(t time.Time, e rules.Entry) dated { return dated{t, e} }

// twd 是台幣支出。merchant 是店家名稱，空字串表示沒有店家。
func (g *generator) twd(item, subcategory, merchant string, account rules.PaymentAccount, method rules.PaymentMethod, amount int64) rules.Expense {
	return rules.Expense{
		Item: item, SubcategoryID: subcategory, MerchantID: g.merchants[merchant],
		PaymentAccountID: account.ID, PaymentMethod: method, Amount: amount, Currency: rules.HomeCurrency,
	}
}

// daily 是一天的日常開銷：早餐、午餐、晚餐、飲料，各有一定的機率。
func (g *generator) daily(d time.Time) []dated {
	var out []dated
	if g.chance(0.4) {
		out = append(out, on(d, g.twd(g.pick([]string{"蛋餅", "鐵板麵", "三明治", "飯糰"}), "breakfast", "巷口早餐店", cash, rules.MethodCash, g.between(45, 85))))
	}
	if g.chance(0.75) {
		if g.chance(0.6) {
			out = append(out, on(d, g.twd(g.pick([]string{"雞腿便當", "排骨便當", "滷肉飯"}), "lunch", "學餐便當", cash, rules.MethodCash, g.between(70, 120))))
		} else {
			out = append(out, on(d, g.twd("牛肉麵", "lunch", "老街牛肉麵", digital, rules.MethodEPay, g.between(150, 220))))
		}
	}
	if g.chance(0.45) {
		account, method := cash, rules.MethodCash
		if g.chance(0.5) {
			account, method = digital, rules.MethodEPay
		}
		out = append(out, on(d, g.twd(g.pick([]string{"水餃", "炒飯", "義大利麵", "火鍋"}), "dinner", "", account, method, g.between(100, 280))))
	}
	if g.chance(0.25) {
		out = append(out, on(d, g.twd(g.pick([]string{"珍珠奶茶", "紅茶拿鐵", "綠茶"}), "drinks", "轉角手搖飲", digital, rules.MethodEPay, g.between(45, 75))))
	}
	return out
}

// monthly 是每個月固定的收入、支出和轉帳。month 是第幾個月（0 開始）。
func (g *generator) monthly(start time.Time, month int) []dated {
	day := func(n int) time.Time { return start.AddDate(0, 0, n-1) }
	out := []dated{
		on(day(1), g.twd("房租", "rent", "", bank, rules.MethodTransfer, 12000)),
		on(day(1), g.twd("通勤月票", "public-transit", "", digital, rules.MethodEPay, 1200)),
		on(day(3), g.twd("影音串流月費", "subscriptions", "影音串流", digital, rules.MethodCard, 390)),
		on(day(5), rules.Income{Item: "薪資", SubcategoryID: "salary", PaymentAccountID: bank.ID, Amount: 48000, Currency: rules.HomeCurrency}),
		on(day(5), rules.Transfer{Item: "轉入數位帳戶", FromAccountID: bank.ID, ToAccountID: digital.ID, Amount: 8000}),
		on(day(6), rules.Transfer{Item: "提款", FromAccountID: bank.ID, ToAccountID: cash.ID, Amount: 5000}),
		// 美元訂閱 2.99 美元（百分之一單位是 299）：台幣帳戶刷外幣，依交易日的市場匯率估算。
		on(day(10), rules.Expense{
			Item: "雲端硬碟月費", SubcategoryID: "cloud-services", MerchantID: g.merchants["雲端硬碟"],
			PaymentAccountID: bank.ID, PaymentMethod: rules.MethodCard, Amount: 299, Currency: "USD",
		}),
		on(day(12), g.twd("日用品", "daily-goods", "社區超市", digital, rules.MethodEPay, g.between(300, 900))),
		on(day(15), g.twd("電話費", "phone-bill", "", bank, rules.MethodCard, 599)),
		on(day(26), g.twd("日用品", "daily-goods", "社區超市", digital, rules.MethodEPay, g.between(300, 900))),
	}
	if month%2 == 0 {
		out = append(out, on(day(20), g.twd("水電瓦斯", "utilities", "", bank, rules.MethodTransfer, g.between(700, 1300))))
	}
	// 前 3 個月還在上課買書，之後封存主類別學習。
	if month < 3 {
		out = append(out, on(day(18), g.twd(g.pick([]string{"小說", "攝影入門", "日語文法"}), "books", "二手書店", cash, rules.MethodCash, g.between(150, 450))))
	}
	if month == 1 {
		out = append(out, on(day(8), g.twd("日語線上課", "courses", "線上課程平台", bank, rules.MethodCard, 2400)))
	}
	if month == 2 {
		out = append(out, on(day(25), rules.Income{Item: "股利", SubcategoryID: "dividend", PaymentAccountID: bank.ID, Amount: 1250, Currency: rules.HomeCurrency}))
	}
	if month == 4 {
		out = append(out, on(day(21), g.twd("感冒藥", "medicine", "藥局", cash, rules.MethodCash, 280)))
	}
	return out
}

// trip 是日本旅行：出發前兌換日圓、從日圓活存提領現金，旅行中用日圓付款，也有一筆用台幣帳戶刷卡（依市場匯率估算）。
func (g *generator) trip(start time.Time) []dated {
	day := func(n int) time.Time { return start.AddDate(0, 0, n-1) }
	jpy := func(item, subcategory, merchant string, account rules.PaymentAccount, method rules.PaymentMethod, amount int64) rules.Expense {
		return rules.Expense{
			Item: item, SubcategoryID: subcategory, MerchantID: g.merchants[merchant],
			PaymentAccountID: account.ID, PaymentMethod: method, Amount: amount * yen, Currency: "JPY",
		}
	}
	return []dated{
		on(day(7), rules.Transfer{Item: "換日圓", FromAccountID: bank.ID, ToAccountID: jpyBank.ID, Amount: 21000, ToAmount: 100000 * yen}),
		on(day(8), rules.Transfer{Item: "提領日圓", FromAccountID: jpyBank.ID, ToAccountID: jpyCash.ID, Amount: 50000 * yen}),
		on(day(9), jpy("機場快線", "train", "", jpyCash, rules.MethodCash, 2500)),
		on(day(9), jpy("拉麵", "dinner", "街角拉麵屋", jpyCash, rules.MethodCash, 1200)),
		on(day(10), jpy("飯糰", "breakfast", "", jpyCash, rules.MethodCash, 450)),
		on(day(10), jpy("美術館門票", "tickets", "", bank, rules.MethodCard, 2000)),
		on(day(10), jpy("迴轉壽司", "lunch", "", jpyCash, rules.MethodCash, 2800)),
		on(day(11), jpy("壓克力立牌", "merch", "車站紀念品店", jpyCash, rules.MethodCash, 4800)),
		on(day(11), jpy("外套", "clothing", "", jpyBank, rules.MethodCard, 8900)),
		on(day(12), jpy("新幹線", "train", "", jpyBank, rules.MethodCard, 14170)),
		on(day(12), jpy("便當", "lunch", "", jpyCash, rules.MethodCash, 1100)),
		on(day(13), jpy("咖哩飯", "dinner", "", jpyCash, rules.MethodCash, 1350)),
		on(day(14), jpy("伴手禮", "snacks", "車站紀念品店", jpyCash, rules.MethodCash, 3200)),
		on(day(14), jpy("機場快線", "train", "", jpyCash, rules.MethodCash, 2500)),
	}
}
