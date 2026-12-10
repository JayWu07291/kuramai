package screen_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/screen"
)

func assertFormatted(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("顯示 %q，要 %q", got, want)
	}
}

func TestAnAmountShowsThousandsSeparatorsAndUpToThreeDecimals(t *testing.T) {
	assertFormatted(t, screen.FormatAmount(10_780_374, "TWD"), "$10,780.374")
}

func TestAnAmountDropsTrailingZeros(t *testing.T) {
	assertFormatted(t, screen.FormatAmount(10_210, "USD"), "US$10.21")
	assertFormatted(t, screen.FormatAmount(20_100, "USD"), "US$20.1")
	assertFormatted(t, screen.FormatAmount(100_000, "TWD"), "$100")
}

func TestEveryCurrencyTakesItsSymbolAsAPrefix(t *testing.T) {
	for code, want := range map[string]string{
		"TWD": "$1,100", "USD": "US$1,100", "HKD": "HK$1,100", "CNY": "CN¥1,100", "JPY": "¥1,100",
		"SGD": "SG$1,100", "EUR": "€1,100", "GBP": "£1,100", "THB": "฿1,100", "KRW": "₩1,100",
	} {
		assertFormatted(t, screen.FormatAmount(1_100_000, code), want)
	}
	assertFormatted(t, screen.FormatAmount(5, "JPY"), "¥0.005")
}

func TestANegativeAmountKeepsItsSignAfterTheSymbol(t *testing.T) {
	assertFormatted(t, screen.FormatAmount(-14_500_000, "TWD"), "$-14,500")
}

func TestAConvertedAmountReadsAsAboutNewTaiwanDollars(t *testing.T) {
	assertFormatted(t, screen.FormatConverted(1_450_000, false), "≈ NT$1,450")
	assertFormatted(t, screen.FormatConverted(-10_000_000, true), "≈ NT$-10,000・估算")
}
