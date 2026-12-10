package screen

var currencySymbols = map[string]string{
	"TWD": "$", "USD": "US$", "HKD": "HK$", "CNY": "CN¥", "JPY": "¥",
	"SGD": "SG$", "EUR": "€", "GBP": "£", "THB": "฿", "KRW": "₩",
}

var currencyNames = map[string]string{
	"TWD": "新台幣", "JPY": "日圓", "USD": "美元", "EUR": "歐元", "KRW": "韓元",
	"CNY": "人民幣", "HKD": "港幣", "GBP": "英鎊", "THB": "泰銖", "SGD": "新加坡幣",
}

func CurrencySymbol(currency string) string {
	if s, ok := currencySymbols[currency]; ok {
		return s
	}
	return currency + " "
}

func FormatAmount(amount int64, currency string) string {
	return CurrencySymbol(currency) + formatNumber(amount)
}

const convertedHome = "≈ NT$"

func FormatConverted(amount int64, estimate bool) string {
	s := convertedHome + formatNumber(amount)
	if estimate {
		s += "・" + estimateNote
	}
	return s
}

func currencyLabel(code string) string {
	return currencyNames[code] + " " + CurrencySymbol(code)
}
