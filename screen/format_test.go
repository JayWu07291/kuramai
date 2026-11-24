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
	assertFormatted(t, screen.FormatAmount(10_780_374, "TWD"), "TWD 10,780.374")
}

func TestAnAmountDropsTrailingZeros(t *testing.T) {
	assertFormatted(t, screen.FormatAmount(10_210, "USD"), "USD 10.21")
	assertFormatted(t, screen.FormatAmount(20_100, "USD"), "USD 20.1")
	assertFormatted(t, screen.FormatAmount(100_000, "TWD"), "TWD 100")
}

func TestEveryCurrencyUsesTheSameFormat(t *testing.T) {
	assertFormatted(t, screen.FormatAmount(49_000_000, "JPY"), "JPY 49,000")
	assertFormatted(t, screen.FormatAmount(33_333, "TWD"), "TWD 33.333")
	assertFormatted(t, screen.FormatAmount(5, "JPY"), "JPY 0.005")
}

func TestANegativeAmountKeepsItsSignAfterTheCurrency(t *testing.T) {
	assertFormatted(t, screen.FormatAmount(-14_500_000, "TWD"), "TWD -14,500")
	assertFormatted(t, screen.FormatSigned(1_500, "TWD"), "TWD +1.5")
}
