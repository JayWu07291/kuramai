package screen

type currencyInfo struct{ Symbol, Name string }

var currencies = map[string]currencyInfo{
	"TWD": {"$", "新台幣"}, "USD": {"US$", "美元"}, "HKD": {"HK$", "港幣"}, "CNY": {"CN¥", "人民幣"}, "JPY": {"¥", "日圓"},
	"SGD": {"SG$", "新加坡幣"}, "EUR": {"€", "歐元"}, "GBP": {"£", "英鎊"}, "THB": {"฿", "泰銖"}, "KRW": {"₩", "韓元"},
}

func CurrencySymbol(currency string) string {
	if c, ok := currencies[currency]; ok {
		return c.Symbol
	}
	return currency + " "
}

func FormatAmount(amount int64, currency string) string {
	return CurrencySymbol(currency) + formatNumber(amount)
}

func CurrencyName(code string) string { return currencies[code].Name }

const convertedHome = "≈ NT$"

func FormatConverted(amount int64, estimate bool) string {
	s := convertedHome + formatNumber(amount)
	if estimate {
		s += "・" + estimateNote
	}
	return s
}

func currencyLabel(code string) string {
	c, ok := currencies[code]
	if !ok {
		return code
	}
	return code + " " + c.Name + " " + c.Symbol
}
