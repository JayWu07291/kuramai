package main

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

func TestEveryIconCodeHasOneSVG(t *testing.T) {
	for _, code := range rules.Icons {
		if _, ok := categoryIcons[code]; !ok {
			t.Errorf("代碼 %q 沒有 SVG", code)
		}
	}
	if len(categoryIcons) != len(rules.Icons) {
		t.Errorf("有 %d 個 SVG，代碼有 %d 個", len(categoryIcons), len(rules.Icons))
	}
}

func TestTheAreasNavigationAndSyncIconsAreEmbedded(t *testing.T) {
	icons := map[string]*ui.SVG{
		"pie-chart-2-line": statsIcon, "calendar-line": calendarIcon, "search-line": searchIcon, "fire-line": streakIcon,
		"cloud-line": cloudIcon, "cloud-off-line": cloudOffIcon, "qr-code-line": qrIcon, "history-line": historyIcon,
		"repeat-line": repeatIcon, "palette-line": paletteIcon, "check-line": checkIcon, "close-line": closeIcon,
		"more-2-line": moreIcon, "arrow-up-down-line": sortIcon, "file-copy-line": copyIcon, "clipboard-line": pasteIcon,
		"error-warning-line": warningIcon, "stock-line": stockIcon,
		"layout-grid-line": gridIcon, "lock-line": lockIcon, "arrow-down-s-line": downIcon, "pencil-line": pencilIcon,
		"archive-line": archiveIcon, "inbox-unarchive-line": unarchiveIcon, "bank-line": bankIcon, "more-line": dotsIcon,
		"list-unordered": listIcon,
		"arrow-up-line":  buyIcon, "arrow-down-line": sellIcon, "exchange-line": exchangeIcon, "flag-line": flagIcon,
		"equalizer-line": slidersIcon, "scales-3-line": countIcon,
		"bar-chart-2-line": barsIcon, "focus-3-line": budgetIcon, "copper-coin-line": coinIcon, "information-line": infoIcon,
	}
	for name, icon := range icons {
		if icon == nil || remixIcons[name] != icon {
			t.Errorf("%s 沒有載入", name)
		}
	}
	if len(remixIcons) != 14+18+9+6+2+1+1 {
		t.Errorf("remix/ 有 %d 個圖示，要 51 個", len(remixIcons))
	}
}

func TestASubcategoryWithoutAnIconShowsEllipsis(t *testing.T) {
	if categoryIcon("") != categoryIcons["ellipsis"] || categoryIcon("沒有這個") != categoryIcons["ellipsis"] {
		t.Error("沒有圖示的子類別不是 ellipsis")
	}
}
