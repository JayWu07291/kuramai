package main

import (
	"embed"
	"io/fs"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"
)

var (
	//go:embed icons/category/*.svg
	categorySVGs embed.FS
	//go:embed icons/remix/*.svg
	remixSVGs embed.FS
)

var (
	categoryIcons = parseIcons(categorySVGs, "icons/category/*.svg")
	remixIcons    = parseIcons(remixSVGs, "icons/remix/*.svg")
)

func parseIcons(fsys embed.FS, pattern string) map[string]*ui.SVG {
	files, err := fs.Glob(fsys, pattern)
	if err != nil {
		panic(err)
	}
	icons := map[string]*ui.SVG{}
	for _, f := range files {
		b, err := fsys.ReadFile(f)
		if err != nil {
			panic(err)
		}
		icons[strings.TrimSuffix(path.Base(f), ".svg")] = ui.MustParseSVG(b)
	}
	return icons
}

func remix(name string) *ui.SVG {
	icon, ok := remixIcons[name]
	if !ok {
		panic("沒有 Remix 圖示 " + name)
	}
	return icon
}

func categoryIcon(code string) *ui.SVG {
	if icon, ok := categoryIcons[code]; ok {
		return icon
	}
	return categoryIcons["ellipsis"]
}

var (
	homeIcon      = remix("home-5-line")
	walletIcon    = remix("wallet-3-line")
	settingsIcon  = remix("settings-3-line")
	refreshIcon   = remix("refresh-line")
	previousIcon  = remix("arrow-left-s-line")
	nextIcon      = remix("arrow-right-s-line")
	backspaceIcon = remix("delete-back-2-line")
	cardIcon      = remix("bank-card-line")
	tagIcon       = remix("price-tag-3-line")
	noteIcon      = remix("sticky-note-line")
	storeIcon     = remix("store-2-line")
	addIcon       = remix("add-line")
	deleteIcon    = remix("delete-bin-line")
	transferIcon  = remix("arrow-left-right-line")

	statsIcon    = remix("pie-chart-2-line")
	calendarIcon = remix("calendar-line")
	searchIcon   = remix("search-line")
	streakIcon   = remix("fire-line")
	cloudIcon    = remix("cloud-line")
	cloudOffIcon = remix("cloud-off-line")
	qrIcon       = remix("qr-code-line")
	historyIcon  = remix("history-line")
	repeatIcon   = remix("repeat-line")
	paletteIcon  = remix("palette-line")
	checkIcon    = remix("check-line")
	closeIcon    = remix("close-line")
	moreIcon     = remix("more-2-line")
	sortIcon     = remix("arrow-up-down-line")
	copyIcon     = remix("file-copy-line")
	pasteIcon    = remix("clipboard-line")
	warningIcon  = remix("error-warning-line")
	stockIcon    = remix("stock-line")

	gridIcon      = remix("layout-grid-line")
	lockIcon      = remix("lock-line")
	downIcon      = remix("arrow-down-s-line")
	pencilIcon    = remix("pencil-line")
	archiveIcon   = remix("archive-line")
	unarchiveIcon = remix("inbox-unarchive-line")
	bankIcon      = remix("bank-line")
	dotsIcon      = remix("more-line")
	listIcon      = remix("list-unordered")

	buyIcon      = remix("arrow-up-line")
	sellIcon     = remix("arrow-down-line")
	exchangeIcon = remix("exchange-line")
	flagIcon     = remix("flag-line")
	slidersIcon  = remix("equalizer-line")
	countIcon    = remix("scales-3-line")
	barsIcon     = remix("bar-chart-2-line")
	budgetIcon   = remix("focus-3-line")
	coinIcon     = remix("copper-coin-line")
	infoIcon     = remix("information-line")
)
