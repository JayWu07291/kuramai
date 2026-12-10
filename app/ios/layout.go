package main

import (
	_ "embed"

	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	//go:embed icons/remix/home-5-line.svg
	homeSVG []byte
	//go:embed icons/remix/wallet-3-line.svg
	walletSVG []byte
	//go:embed icons/remix/settings-3-line.svg
	settingsSVG []byte
	//go:embed icons/remix/refresh-line.svg
	refreshSVG []byte
	//go:embed icons/remix/arrow-left-s-line.svg
	previousSVG []byte
	//go:embed icons/remix/arrow-right-s-line.svg
	nextSVG []byte
	//go:embed icons/remix/eye-line.svg
	eyeSVG []byte
	//go:embed icons/remix/eye-off-line.svg
	eyeOffSVG []byte
	//go:embed icons/remix/delete-back-2-line.svg
	backspaceSVG []byte
	//go:embed icons/remix/bank-card-line.svg
	cardSVG []byte
	//go:embed icons/remix/price-tag-3-line.svg
	tagSVG []byte
	//go:embed icons/remix/sticky-note-line.svg
	noteSVG []byte
	//go:embed icons/remix/store-2-line.svg
	storeSVG []byte
	//go:embed icons/remix/add-line.svg
	addSVG []byte
	//go:embed icons/remix/delete-bin-line.svg
	deleteSVG []byte
	//go:embed icons/remix/arrow-left-right-line.svg
	transferSVG []byte

	backspaceIcon = ui.MustParseSVG(backspaceSVG)
	cardIcon      = ui.MustParseSVG(cardSVG)
	tagIcon       = ui.MustParseSVG(tagSVG)
	noteIcon      = ui.MustParseSVG(noteSVG)
	storeIcon     = ui.MustParseSVG(storeSVG)
	addIcon       = ui.MustParseSVG(addSVG)
	deleteIcon    = ui.MustParseSVG(deleteSVG)
	transferIcon  = ui.MustParseSVG(transferSVG)

	homeIcon     = ui.MustParseSVG(homeSVG)
	walletIcon   = ui.MustParseSVG(walletSVG)
	settingsIcon = ui.MustParseSVG(settingsSVG)
	refreshIcon  = ui.MustParseSVG(refreshSVG)
	previousIcon = ui.MustParseSVG(previousSVG)
	nextIcon     = ui.MustParseSVG(nextSVG)
	eyeIcon      = ui.MustParseSVG(eyeSVG)
	eyeOffIcon   = ui.MustParseSVG(eyeOffSVG)
)

type screenRoute int

const (
	routeCategories screenRoute = iota
	routeEntry
	routeMain
	routeProbe
)

func (a *app) currentRoute() screenRoute {
	a.rev.Get()
	if a.probing {
		return routeProbe
	}
	if a.state.CategoriesOpen {
		return routeCategories
	}
	if a.state.Entry != nil {
		return routeEntry
	}
	return routeMain
}

func (a *app) view() {
	a.initSignals()
	ui.DynamicOn(a.currentRoute, func(r screenRoute) {
		switch r {
		case routeCategories:
			a.categoriesView()
		case routeEntry:
			a.entryView()
		case routeProbe:
			a.probeView()
		default:
			a.mainView()
		}
	})
}

func (a *app) mainView() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.DynamicOn(func() screen.Tab {
			a.rev.Get()
			return a.state.Tab
		}, func(tab screen.Tab) {
			switch tab {
			case screen.TabSettings:
				a.settingsView()
			case screen.TabAccounts:
				a.accountsView()
			default:
				a.homeView()
			}
		})
		ui.Divider()
		a.tabBar()
	})
	a.accountSheets()
}

func iconButton(label string, icon *ui.SVG) ui.Element {
	return ui.Button("").Label(label).Style(s.MinWidth(44), s.Height(44)).Children(func() { ui.Icon(icon) })
}

func readError(message string, loaded bool) {
	if message == "" {
		return
	}
	t := ui.Current().Theme()
	message = "讀取失敗：" + message + "。"
	if loaded {
		message += "現在顯示上次讀取的內容。"
	}
	ui.Text(message).Style(s.TextColor(s.Palette.Danger), s.Padding(0, t.Space(4), t.Space(2)))
}

func (a *app) settingsView() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Key("settings").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Gap(t.Space(3)), s.Padding(t.Space(3), t.Space(4))).Children(func() {
		ui.Text("設定").Style(s.FontSize(28), s.FontWeight(s.Bold))
		a.about.view()
		if a.about.channel == "test" {
			ui.Button("原生能力檢查").Style(s.Height(44)).OnClick(a.openProbe)
		}
	})
}

func (a *app) tabBar() {
	t := ui.Untrack(ui.Current().Theme)
	tab := func(key string, which screen.Tab, label string, icon *ui.SVG) {
		color := func() s.Color {
			a.rev.Get()
			if a.state.Tab == which {
				return s.Palette.Accent
			}
			return s.Palette.TextMuted
		}
		ui.Column().Key(key).Style(s.Grow(1), s.Align(s.Center), s.Gap(t.Space(0.5)), s.Padding(t.Space(2))).Label(label).
			OnClick(func() {
				a.state.Open(which)
				a.bump()
			}).Children(func() {
			ui.Icon(icon).Style(s.FontSize(24), s.TextColor(color))
			ui.Text(label).Style(s.FontSize(11), s.TextColor(color))
		})
	}
	ui.Row().Style(s.Width(s.Fill)).Children(func() {
		tab("tab-home", screen.TabHome, "首頁", homeIcon)
		tab("tab-accounts", screen.TabAccounts, "帳戶", walletIcon)
		tab("tab-settings", screen.TabSettings, "設定", settingsIcon)
	})
}
