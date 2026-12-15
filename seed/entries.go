package seed

import (
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

var merchantNames = []string{
	"巷口早餐店", "學餐便當", "老街牛肉麵", "轉角手搖飲", "街角咖啡館", "街角超商",
	"日式咖哩屋", "巷口水餃店", "聚餐火鍋店", "社區超市", "生活百貨", "網購平台",
	"電信門市", "連鎖藥局", "社區診所", "二手書店", "線上課程平台", "影音串流",
	"音樂串流", "雲端硬碟", "軟體市集", "健身房", "街角拉麵屋", "東京藥妝店",
	"車站紀念品店", "東京超商",
}

const (
	tripMonth    = Months - 4
	tripFirstDay = 9
	tripLastDay  = 14
)

type dated struct {
	date time.Time
	e    rules.Entry
}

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

func dayOf(start time.Time, n int) time.Time {
	lastDay := start.AddDate(0, 1, -1).Day()
	return start.AddDate(0, 0, min(n, lastDay)-1)
}

func clampDate(d, maxDate time.Time) time.Time {
	if d.After(maxDate) {
		return maxDate
	}
	return d
}

func (g *generator) twd(item, subcategory, merchant string, account rules.PaymentAccount, method rules.PaymentMethod, amount int64, tags ...string) rules.Expense {
	return rules.Expense{
		Item: item, SubcategoryID: subcategory, MerchantID: g.merchants[merchant],
		PaymentAccountID: account.ID, PaymentMethod: method, Amount: amount * milli, Currency: rules.HomeCurrency,
		TagIDs: tags,
	}
}

func withNote(e rules.Expense, note string) rules.Expense {
	e.Note = note
	return e
}

func (g *generator) daily(d time.Time) []dated {
	var out []dated
	if g.chance(0.42) {
		out = append(out, on(d, g.twd(g.pick([]string{"蛋餅", "鐵板麵", "三明治", "飯糰", "蘿蔔糕"}), "breakfast", "巷口早餐店", cash, rules.MethodCash, g.between(45, 90))))
	}
	if g.chance(0.48) {
		out = append(out, on(d, g.twd(g.pick([]string{"捷運", "公車"}), "public-transit", "", icCard, rules.MethodTap, g.between(15, 35))))
	}
	if g.chance(0.78) {
		switch r := g.rng.IntN(10); {
		case r < 5:
			out = append(out, on(d, g.twd(g.pick([]string{"雞腿便當", "排骨便當", "滷肉飯"}), "lunch", "學餐便當", cash, rules.MethodCash, g.between(75, 120))))
		case r < 8:
			out = append(out, on(d, g.twd(g.pick([]string{"牛肉麵", "紅燒牛肉麵", "炸醬麵"}), "lunch", "老街牛肉麵", digital, rules.MethodEPay, g.between(150, 220))))
		default:
			out = append(out, on(d, g.twd(g.pick([]string{"唐揚雞咖哩", "豬排咖哩"}), "lunch", "日式咖哩屋", digital, rules.MethodEPay, g.between(180, 250))))
		}
	}
	if g.chance(0.5) {
		switch r := g.rng.IntN(10); {
		case r < 4:
			out = append(out, on(d, g.twd(g.pick([]string{"高麗菜水餃", "酸辣湯餃", "鍋貼"}), "dinner", "巷口水餃店", cash, rules.MethodCash, g.between(95, 165))))
		case r < 8:
			out = append(out, on(d, g.twd(g.pick([]string{"炒飯", "義大利麵", "滷味", "丼飯"}), "dinner", "", digital, rules.MethodEPay, g.between(120, 260))))
		default:
			out = append(out, on(d, withNote(g.twd(g.pick([]string{"麻辣鍋", "昆布火鍋"}), "dinner", "聚餐火鍋店", bank, rules.MethodCard, g.between(380, 650), socialTag.ID), "和阿明聚餐")))
		}
	}
	if g.chance(0.28) {
		out = append(out, on(d, g.twd(g.pick([]string{"珍珠奶茶", "紅茶拿鐵", "四季青茶", "冬瓜檸檬"}), "drinks", "轉角手搖飲", digital, rules.MethodEPay, g.between(45, 80), "non-essential")))
	}
	if g.chance(0.22) {
		out = append(out, on(d, g.twd(g.pick([]string{"拿鐵", "美式咖啡", "燕麥拿鐵"}), coffeeSub.ID, "街角咖啡館", digital, rules.MethodEPay, g.between(75, 135))))
	}
	if g.chance(0.16) {
		out = append(out, on(d, g.twd(g.pick([]string{"茶葉蛋與豆漿", "洋芋片", "巧克力", "鮮奶吐司"}), "snacks", "街角超商", icCard, rules.MethodTap, g.between(35, 95), "non-essential")))
	}
	if g.chance(0.08) {
		out = append(out, on(d, g.twd(g.pick([]string{"鹽酥雞", "永和豆漿", "滷味宵夜"}), "late-night", "", cash, rules.MethodCash, g.between(85, 170), "non-essential")))
	}
	return out
}

func (g *generator) monthly(start time.Time, month int, last time.Time) []dated {
	day := func(n int) time.Time { return dayOf(start, n) }
	out := []dated{
		on(day(1), withNote(g.twd("房租", "rent", "", bank, rules.MethodRemit, 12000, fixedTag.ID), "匯給房東")),
		on(day(2), rules.Transfer{Item: "悠遊卡加值", FromAccountID: cash.ID, ToAccountID: icCard.ID, Amount: 500 * milli}),
		on(day(5), rules.Income{Item: "薪資", SubcategoryID: "salary", PaymentAccountID: bank.ID, Amount: 52000 * milli, Currency: rules.HomeCurrency}),
		on(day(6), rules.Transfer{Item: "提款", FromAccountID: bank.ID, ToAccountID: cash.ID, Amount: 6000 * milli}),
		on(day(10), rules.Expense{
			Item: "雲端硬碟月費", SubcategoryID: "cloud-services", MerchantID: g.merchants["雲端硬碟"],
			PaymentAccountID: bank.ID, PaymentMethod: rules.MethodCard, Amount: 299 * milli / 100, Currency: "USD",
			TagIDs: []string{fixedTag.ID},
		}),
		on(day(12), g.twd("生鮮日用品", "daily-goods", "社區超市", digital, rules.MethodEPay, g.between(380, 880))),
		on(day(18), rules.Transfer{Item: "悠遊卡加值", FromAccountID: cash.ID, ToAccountID: icCard.ID, Amount: 500 * milli}),
		on(day(26), g.twd("清潔日用品", "daily-goods", "社區超市", digital, rules.MethodEPay, g.between(320, 780))),
	}

	if month == Months-1 {
		out = append(out,
			on(clampDate(day(1), last), g.twd("電話費", "phone-bill", "電信門市", bank, rules.MethodCard, 599, fixedTag.ID)),
			on(clampDate(day(2), last), g.twd("水電瓦斯", "utilities", "", bank, rules.MethodRemit, 980, fixedTag.ID)),
		)
	} else {
		out = append(out, on(day(15), g.twd("電話費", "phone-bill", "電信門市", bank, rules.MethodCard, 599, fixedTag.ID)))
		if month%2 == 0 {
			out = append(out, on(day(20), g.twd("水電瓦斯", "utilities", "", bank, rules.MethodRemit, g.between(750, 1350), fixedTag.ID)))
		}
	}

	if month < closeOldBankMonth {
		out = append(out,
			on(day(11), withNote(g.twd("舊戶轉繳水費", "utilities", "", oldBank, rules.MethodRemit, 320), "舊自動扣款")),
			on(day(19), g.twd("雜貨採買", "daily-goods", "生活百貨", oldBank, rules.MethodCard, g.between(250, 480))),
		)
	}

	if month < archiveSubcategoryMonth {
		out = append(out,
			on(day(14), withNote(g.twd("社團場地費分攤", oldClubSub.ID, "", cash, rules.MethodCash, 350, socialTag.ID), "分帳給小美")),
		)
	}

	if month < 8 {
		out = append(out, on(day(18), g.twd(g.pick([]string{"小說", "攝影入門", "日語文法", "系統設計導讀"}), "books", "二手書店", cash, rules.MethodCash, g.between(180, 460), workTag.ID)))
	}

	if month%2 == 1 && month < Months-1 {
		out = append(out,
			on(day(16), rules.Transfer{Item: "買進指數 ETF", FromAccountID: bank.ID, ToAccountID: broker.ID, Amount: 15000 * milli}),
			on(day(21), withNote(g.twd("計程車返家", "taxi", "", digital, rules.MethodEPay, g.between(180, 320), reimburseTag.ID), "加班叫車")),
		)
	}

	if month%3 == 1 {
		out = append(out,
			on(day(9), g.twd(g.pick([]string{"高鐵來回票", "自強號車票"}), "train", "", bank, rules.MethodCard, g.between(650, 1490))),
			on(day(22), g.twd(g.pick([]string{"遊戲月卡", "限定轉蛋儲值"}), "game-top-up", "軟體市集", digital, rules.MethodCard, g.between(170, 690), "non-essential")),
		)
	}

	if month%3 == 2 {
		div := []int64{1450, 1820, 2150, 1980}[(month/3)%4]
		out = append(out,
			on(day(25), rules.Income{Item: "季配股利", SubcategoryID: "dividend", PaymentAccountID: bank.ID, Amount: div * milli, Currency: rules.HomeCurrency}),
			on(day(24), g.twd(g.pick([]string{"原聲帶 CD", "藍光演唱會碟片"}), "discs", "網購平台", bank, rules.MethodCard, g.between(580, 1280), "non-essential")),
		)
	}

	if month%4 == 0 && month < Months-1 {
		out = append(out,
			on(day(13), g.twd(g.pick([]string{"襯衫", "休閒長褲", "運動鞋"}), "clothing", "生活百貨", bank, rules.MethodCard, g.between(790, 1980))),
			on(day(23), g.twd("看診掛號費", "medical", "社區診所", cash, rules.MethodCash, 250)),
		)
	}

	if month%5 == 2 {
		out = append(out,
			on(day(17), rules.Income{Item: "二手書與周邊出清", SubcategoryID: secondhandSub.ID, PaymentAccountID: digital.ID, Amount: g.between(650, 1850) * milli, Currency: rules.HomeCurrency, Note: "拍賣平台收款"}),
			on(day(19), g.twd("影展與音樂會門票", "tickets", "網購平台", bank, rules.MethodCard, g.between(800, 1600), socialTag.ID)),
		)
	}

	out = append(out, g.milestoneEntries(start, month, last)...)
	return out
}

func (g *generator) milestoneEntries(start time.Time, month int, last time.Time) []dated {
	day := func(n int) time.Time { return dayOf(start, n) }
	var out []dated
	switch month {
	case 1:
		out = append(out,
			on(day(8), g.twd("日語線上課", "courses", "線上課程平台", bank, rules.MethodCard, 2400, workTag.ID)),
			on(day(27), rules.Income{Item: "年終績效獎金", SubcategoryID: "salary", PaymentAccountID: bank.ID, Amount: 28000 * milli, Currency: rules.HomeCurrency, Note: "年度績效"}),
		)
	case 2:
		out = append(out,
			on(day(14), rules.Transfer{Item: "換美元存外幣", FromAccountID: bank.ID, ToAccountID: usdBank.ID, Amount: 16000 * milli, ToAmount: 500 * milli}),
			on(day(26), rules.Expense{
				Item: "設計工具月費", SubcategoryID: "software", MerchantID: g.merchants["軟體市集"],
				PaymentAccountID: bank.ID, PaymentMethod: rules.MethodCard, Amount: 12 * milli, Currency: "EUR",
				TagIDs: []string{workTag.ID}, Note: "歐元官網刷卡",
			}),
		)
	case 3:
		out = append(out,
			on(day(18), rules.Expense{
				Item: "開發工具授權", SubcategoryID: "software", MerchantID: g.merchants["軟體市集"],
				PaymentAccountID: usdBank.ID, PaymentMethod: rules.MethodCard, Amount: 49 * milli, Currency: "USD",
				TagIDs: []string{workTag.ID},
			}),
			on(day(25), rules.Income{Item: "研究獎助金", SubcategoryID: "scholarship", PaymentAccountID: bank.ID, Amount: 8000 * milli, Currency: rules.HomeCurrency}),
		)
	case 4:
		out = append(out,
			on(day(20), rules.Transfer{Item: "賣出部分指數 ETF", FromAccountID: broker.ID, ToAccountID: bank.ID, Amount: 25000 * milli, ToAmount: 31200 * milli, Note: "獲利了結"}),
			on(day(21), g.twd("感冒藥與維他命", "medicine", "連鎖藥局", cash, rules.MethodCash, 360)),
			on(day(24), g.twd("網購外套", "clothing", "網購平台", bank, rules.MethodCard, 1280)),
			on(day(28), withNote(g.twd("網購外套退貨退款", "clothing", "網購平台", bank, rules.MethodCard, -1280), "尺寸不合退貨")),
		)
	case 5:
		out = append(out,
			on(day(12), g.twd("Go 進階實戰課", "courses", "線上課程平台", bank, rules.MethodCard, 1980, workTag.ID)),
			on(day(21), rules.Income{Item: "美元活存利息", SubcategoryID: "other-income-misc", PaymentAccountID: usdBank.ID, Amount: 385 * milli / 100, Currency: "USD"}),
		)
	case 6:
		out = append(out,
			on(day(15), rules.Expense{
				Item: "遊戲季票", SubcategoryID: "game-top-up", MerchantID: g.merchants["軟體市集"],
				PaymentAccountID: usdBank.ID, PaymentMethod: rules.MethodCard, Amount: 1999 * milli / 100, Currency: "USD",
				TagIDs: []string{"non-essential"},
			}),
			on(day(22), withNote(g.twd("證件換發規費", "misc", "", cash, rules.MethodCash, 300), "區公所")),
		)
	case 7:
		out = append(out,
			on(day(19), rules.Income{Item: "統一發票中獎", SubcategoryID: "other-income-misc", PaymentAccountID: digital.ID, Amount: 1000 * milli, Currency: rules.HomeCurrency}),
			on(day(23), g.twd("角色壓克力立牌", "merch", "網購平台", digital, rules.MethodEPay, 680, "non-essential")),
		)
	case 8:
		out = append(out,
			on(day(18), rules.Transfer{Item: "調整持股賣出", FromAccountID: broker.ID, ToAccountID: bank.ID, Amount: 12000 * milli, ToAmount: 11150 * milli, Note: "小額停損換股"}),
			on(day(25), rules.Expense{
				Item: "海外客製鍵帽", SubcategoryID: "electronics", MerchantID: g.merchants["網購平台"],
				PaymentAccountID: usdBank.ID, PaymentMethod: rules.MethodCard, Amount: 65 * milli, Currency: "USD",
				Note: "海外官網直寄",
			}),
		)
	case 9:
		out = append(out,
			on(day(10), rules.Transfer{Item: "逢低換美元", FromAccountID: bank.ID, ToAccountID: usdBank.ID, Amount: 15950 * milli, ToAmount: 500 * milli}),
			on(day(24), g.twd("腸胃藥與貼布", "medicine", "連鎖藥局", cash, rules.MethodCash, 290)),
		)
	case 11:
		out = append(out,
			on(day(14), rules.Income{Item: "日圓活存利息", SubcategoryID: "other-income-misc", PaymentAccountID: jpyBank.ID, Amount: 120 * milli, Currency: "JPY"}),
			on(day(22), rules.Transfer{Item: "賣出高股息 ETF", FromAccountID: broker.ID, ToAccountID: bank.ID, Amount: 30000 * milli, ToAmount: 36500 * milli, Note: "年底部分獲利了結"}),
			on(day(26), g.twd("年度體檢自費項目", "medical", "社區診所", bank, rules.MethodCard, 1200)),
		)
	case 12:
		out = append(out,
			on(day(16), g.twd("鍵盤與滑鼠組", "electronics", "網購平台", bank, rules.MethodCard, 2890, workTag.ID)),
			on(day(21), withNote(g.twd("郵寄包裹運費", "misc", "", cash, rules.MethodCash, 130), "寄給家人")),
		)
	case Months - 1:
		out = append(out,
			on(clampDate(day(2), last), g.twd("冬季防風外套", "clothing", "生活百貨", bank, rules.MethodCard, 3680)),
			on(clampDate(day(3), last), withNote(g.twd("無線機械鍵盤", "electronics", "網購平台", bank, rules.MethodCard, 3200, workTag.ID), "年終優惠")),
			on(clampDate(day(4), last), withNote(g.twd("鍵盤配件退貨退款", "electronics", "網購平台", bank, rules.MethodCard, -450), "多買一條線退貨")),
			on(clampDate(day(5), last), withNote(g.twd("演唱會門票", "tickets", "網購平台", bank, rules.MethodCard, 1800, socialTag.ID, "non-essential"), "和同事一起去")),
			on(clampDate(day(6), last), withNote(g.twd("加班計程車", "taxi", "", digital, rules.MethodEPay, 245, reimburseTag.ID), "公司報帳")),
			on(clampDate(day(7), last), rules.Income{Item: "二手耳機出清", SubcategoryID: secondhandSub.ID, PaymentAccountID: digital.ID, Amount: 1400 * milli, Currency: rules.HomeCurrency}),
		)
	}
	return out
}

func (g *generator) trip(start time.Time) []dated {
	day := func(n int) time.Time { return dayOf(start, n) }
	jpy := func(item, subcategory, merchant string, account rules.PaymentAccount, method rules.PaymentMethod, amount int64, extraTags ...string) rules.Expense {
		tags := append([]string{tripTag.ID}, extraTags...)
		return rules.Expense{
			Item: item, SubcategoryID: subcategory, MerchantID: g.merchants[merchant],
			PaymentAccountID: account.ID, PaymentMethod: method, Amount: amount * milli, Currency: "JPY",
			TagIDs: tags,
		}
	}
	return []dated{
		on(day(6), rules.Transfer{Item: "換日圓", FromAccountID: bank.ID, ToAccountID: jpyBank.ID, Amount: 21000 * milli, ToAmount: 100000 * milli, TagIDs: []string{tripTag.ID}}),
		on(day(7), rules.Transfer{Item: "提領日圓現金", FromAccountID: jpyBank.ID, ToAccountID: jpyCash.ID, Amount: 50000 * milli, TagIDs: []string{tripTag.ID}}),
		on(day(8), rules.Transfer{Item: "Suica 加值", FromAccountID: jpyBank.ID, ToAccountID: suica.ID, Amount: 10000 * milli, TagIDs: []string{tripTag.ID}}),
		on(day(9), jpy("機場快線", "train", "", jpyCash, rules.MethodCash, 2500)),
		on(day(9), jpy("山手線", "public-transit", "", suica, rules.MethodTap, 210)),
		on(day(9), jpy("豚骨拉麵", "dinner", "街角拉麵屋", jpyCash, rules.MethodCash, 1280)),
		on(day(10), jpy("超商飯糰與茶", "breakfast", "東京超商", suica, rules.MethodTap, 480)),
		on(day(10), jpy("美術館門票", "tickets", "", bank, rules.MethodCard, 2000)),
		on(day(10), jpy("迴轉壽司", "lunch", "", jpyCash, rules.MethodCash, 2850)),
		on(day(10), jpy("地鐵一日通勤", "public-transit", "", suica, rules.MethodTap, 540)),
		on(day(11), jpy("限定壓克力立牌", "merch", "車站紀念品店", jpyCash, rules.MethodCash, 4800, "non-essential")),
		on(day(11), jpy("東京藥妝採買", "medicine", "東京藥妝店", jpyBank, rules.MethodCard, 7400)),
		on(day(11), jpy("機能外套", "clothing", "", jpyBank, rules.MethodCard, 8900)),
		on(day(12), jpy("新幹線車票", "train", "", jpyBank, rules.MethodCard, 14170)),
		on(day(12), jpy("車站便當", "lunch", "", jpyCash, rules.MethodCash, 1180)),
		on(day(12), jpy("抹茶點心", "snacks", "東京超商", suica, rules.MethodTap, 620, "non-essential")),
		on(day(13), rules.Expense{
			Item: "居酒屋晚餐", SubcategoryID: "dinner", PaymentAccountID: digital.ID, PaymentMethod: rules.MethodEPay,
			Amount: 3500 * milli, Currency: "JPY", HomeAmount: 735 * milli,
			TagIDs: []string{tripTag.ID, "non-essential", socialTag.ID}, Note: "電子支付掃碼實扣台幣",
		}),
		on(day(13), rules.Income{
			Item: "日本消費退稅", SubcategoryID: "other-income-misc", PaymentAccountID: bank.ID,
			Amount: 4200 * milli, Currency: "JPY", TagIDs: []string{tripTag.ID}, Note: "機場退稅入台幣帳戶",
		}),
		on(day(14), jpy("機場伴手禮", "snacks", "車站紀念品店", jpyCash, rules.MethodCash, 3400)),
		on(day(14), jpy("機場快線", "train", "", jpyCash, rules.MethodCash, 2500)),
		on(day(18), rules.Transfer{Item: "剩餘日圓換回台幣", FromAccountID: jpyBank.ID, ToAccountID: bank.ID, Amount: 15000 * milli, ToAmount: 3120 * milli, TagIDs: []string{tripTag.ID}}),
	}
}

func (g *generator) recentHighlights(last time.Time) []dated {
	twoDaysAgo := last.AddDate(0, 0, -2)
	yesterday := last.AddDate(0, 0, -1)
	return []dated{
		on(twoDaysAgo, rules.Expense{
			Item: "日本精品咖啡豆", SubcategoryID: coffeeSub.ID, MerchantID: g.merchants["網購平台"],
			PaymentAccountID: bank.ID, PaymentMethod: rules.MethodCard,
			Amount: 3600 * milli, Currency: "JPY", Note: "補算市場匯率範例",
		}),
		on(yesterday, rules.Expense{
			Item: "藍牙耳機", SubcategoryID: "electronics", MerchantID: g.merchants["網購平台"],
			PaymentAccountID: bank.ID, PaymentMethod: rules.MethodCard,
			Amount: 5980 * milli, Currency: "JPY", Note: "日亞直寄",
		}),
		on(last, g.twd("火腿蛋餅與紅茶", "breakfast", "巷口早餐店", cash, rules.MethodCash, 65)),
		on(last, g.twd("捷運通勤", "public-transit", "", icCard, rules.MethodTap, 25)),
		on(last, g.twd("紅燒牛肉麵", "lunch", "老街牛肉麵", digital, rules.MethodEPay, 185)),
		on(last, g.twd("燕麥拿鐵", coffeeSub.ID, "街角咖啡館", digital, rules.MethodEPay, 120, "non-essential")),
		on(last, rules.Expense{
			Item: "AI 工具月費", SubcategoryID: "software", MerchantID: g.merchants["軟體市集"],
			PaymentAccountID: bank.ID, PaymentMethod: rules.MethodCard,
			Amount: 20 * milli, Currency: "USD", TagIDs: []string{workTag.ID}, Note: "等待市場匯率補算",
		}),
	}
}
