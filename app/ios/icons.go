package main

import (
	"github.com/egoist/mygo/ui"
	"github.com/kubai087/kubai-icons/packages/mygo/line"
)

func kubaiLine(icon *line.Icon) *ui.SVG {
	return icon.SVG(line.Options{}, false)
}

var uiIcons = map[string]*ui.SVG{}

func registerUIIcon(name string, icon *line.Icon) *ui.SVG {
	svg := kubaiLine(icon)
	uiIcons[name] = svg
	return svg
}

var (
	homeIcon      = registerUIIcon("home", line.Home())
	walletIcon    = registerUIIcon("wallet", line.Wallet())
	settingsIcon  = registerUIIcon("settings", line.Settings())
	refreshIcon   = registerUIIcon("refresh", line.RotateCw())
	previousIcon  = registerUIIcon("previous", line.ChevronLeft())
	nextIcon      = registerUIIcon("next", line.ChevronRight())
	backspaceIcon = registerUIIcon("backspace", line.Delete())
	cardIcon      = registerUIIcon("card", line.CreditCard())
	tagIcon       = registerUIIcon("tag", line.Tag())
	noteIcon      = registerUIIcon("note", line.StickyNote())
	storeIcon     = registerUIIcon("store", line.Store())
	addIcon       = registerUIIcon("add", line.Plus())
	deleteIcon    = registerUIIcon("delete", line.Trash())
	transferIcon  = registerUIIcon("transfer", line.ArrowLeftRight())

	statsIcon    = registerUIIcon("stats", line.ChartPie())
	calendarIcon = registerUIIcon("calendar", line.Calendar())
	searchIcon   = registerUIIcon("search", line.Search())
	streakIcon   = registerUIIcon("streak", line.Flame())
	cloudIcon    = registerUIIcon("cloud", line.Cloud())
	offlineIcon  = cloudIcon
	qrIcon       = registerUIIcon("qr", line.QRCode())
	historyIcon  = registerUIIcon("history", line.History())
	repeatIcon   = registerUIIcon("repeat", line.Repeat())
	paletteIcon  = registerUIIcon("palette", line.Palette())
	checkIcon    = registerUIIcon("check", line.Check())
	closeIcon    = registerUIIcon("close", line.X())
	sortIcon     = registerUIIcon("sort", line.ArrowUpDown())
	copyIcon     = registerUIIcon("copy", line.Copy())
	pasteIcon    = registerUIIcon("paste", line.ClipboardPaste())
	warningIcon  = registerUIIcon("warning", line.CircleAlert())
	stockIcon    = registerUIIcon("stock", line.ChartCandlestick())

	gridIcon      = registerUIIcon("grid", line.LayoutGrid())
	lockIcon      = registerUIIcon("lock", line.Lock())
	downIcon      = registerUIIcon("down", line.ChevronDown())
	pencilIcon    = registerUIIcon("pencil", line.Pencil())
	archiveIcon   = registerUIIcon("archive", line.Archive())
	unarchiveIcon = registerUIIcon("unarchive", line.InboxArrowUp())
	bankIcon      = registerUIIcon("bank", line.Landmark())
	dotsIcon      = registerUIIcon("dots", line.MoreHorizontal())
	listIcon      = registerUIIcon("list", line.List())

	buyIcon      = registerUIIcon("buy", line.ArrowUp())
	sellIcon     = registerUIIcon("sell", line.ArrowDown())
	exchangeIcon = registerUIIcon("exchange", line.Sync())
	flagIcon     = registerUIIcon("flag", line.Flag())
	slidersIcon  = registerUIIcon("sliders", line.Sliders())
	countIcon    = registerUIIcon("count", line.Scale())
	barsIcon     = registerUIIcon("bars", line.ChartColumnIncreasing())
	budgetIcon   = registerUIIcon("budget", line.Target())
	coinIcon     = registerUIIcon("coin", line.Coins())
	infoIcon     = registerUIIcon("info", line.Info())
)

var categoryIcons = map[string]*ui.SVG{
	"utensils":        kubaiLine(line.Utensils()),
	"egg-fried":       kubaiLine(line.FryingPan()),
	"soup":            kubaiLine(line.Soup()),
	"moon":            kubaiLine(line.Moon()),
	"cup-soda":        kubaiLine(line.CupSoda()),
	"coffee":          kubaiLine(line.Coffee()),
	"beer":            kubaiLine(line.Beer()),
	"cookie":          kubaiLine(line.Cookie()),
	"cake":            kubaiLine(line.Cake()),
	"shopping-bag":    kubaiLine(line.ShoppingBag()),
	"shopping-basket": kubaiLine(line.Basket()),
	"shopping-cart":   kubaiLine(line.ShoppingCart()),
	"store":           storeIcon,
	"shirt":           kubaiLine(line.Shirt()),
	"scissors":        kubaiLine(line.Scissors()),
	"sparkles":        kubaiLine(line.Sparkles()),
	"gift":            kubaiLine(line.Gift()),
	"laptop":          kubaiLine(line.Laptop()),
	"sticker":         kubaiLine(line.Sticker()),
	"disc-3":          kubaiLine(line.Disc()),
	"gamepad-2":       kubaiLine(line.Gamepad()),
	"film":            kubaiLine(line.Film()),
	"music":           kubaiLine(line.Music()),
	"tv":              kubaiLine(line.TV()),
	"ticket":          kubaiLine(line.Ticket()),
	"repeat":          repeatIcon,
	"bus":             kubaiLine(line.Bus()),
	"train-front":     kubaiLine(line.Train()),
	"car-taxi-front":  kubaiLine(line.CarTaxiFront()),
	"car":             kubaiLine(line.Car()),
	"bike":            kubaiLine(line.Bicycle()),
	"fuel":            kubaiLine(line.Fuel()),
	"square-parking":  kubaiLine(line.Parking()),
	"plane":           kubaiLine(line.Plane()),
	"house":           homeIcon,
	"building-2":      kubaiLine(line.Building()),
	"hotel":           kubaiLine(line.Hotel()),
	"zap":             kubaiLine(line.Zap()),
	"phone":           kubaiLine(line.Phone()),
	"sprout":          kubaiLine(line.Sprout()),
	"flower":          kubaiLine(line.Flower()),
	"book-open":       kubaiLine(line.BookOpen()),
	"graduation-cap":  kubaiLine(line.GraduationCap()),
	"heart-pulse":     kubaiLine(line.HeartPulse()),
	"heart":           kubaiLine(line.Heart()),
	"stethoscope":     kubaiLine(line.Stethoscope()),
	"pill":            kubaiLine(line.Pill()),
	"smartphone":      kubaiLine(line.Smartphone()),
	"app-window":      kubaiLine(line.AppWindow()),
	"cloud":           cloudIcon,
	"hand-coins":      coinIcon,
	"briefcase":       kubaiLine(line.Briefcase()),
	"award":           kubaiLine(line.Award()),
	"users":           kubaiLine(line.Users()),
	"trending-up":     kubaiLine(line.TrendingUp()),
	"wallet":          walletIcon,
	"landmark":        bankIcon,
	"ellipsis":        dotsIcon,
}

func categoryIcon(code string) *ui.SVG {
	if icon, ok := categoryIcons[code]; ok {
		return icon
	}
	return categoryIcons["ellipsis"]
}
