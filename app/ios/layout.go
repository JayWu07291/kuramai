package main

import (
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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
	if a.state.CategoriesOpen && a.state.Entry == nil {
		return routeCategories
	}
	if a.state.Entry != nil {
		return routeEntry
	}
	return routeMain
}

func (a *app) view() {
	a.initSignals()
	c := ui.Current()
	ui.Effect(func() { applyLook(c, a.look.Get()) })
	a.toastHost()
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
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Children(func() {
		a.offlineBanner()
		ui.DynamicOn(func() screen.Tab {
			a.rev.Get()
			return a.state.Tab
		}, func(tab screen.Tab) {
			switch tab {
			case screen.TabStats:
				a.statsView()
			case screen.TabSettings:
				a.settingsView()
			case screen.TabAccounts:
				a.accountsView()
			default:
				a.homeView()
			}
		})
		a.tabCapsule()
	})
	a.accountSheets()
}

func floatClearanceSpace() {
	ui.Column().Key("float-clearance").Style(s.Width(s.Fill), s.Height(floatClearance), s.NoShrink(true))
}

func (a *app) statsView() {
	ui.Column().Key("stats").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		topBar("統計", nil, nil)
		a.emptyState(emptyPage, statsIcon, "統計還沒有內容", "記下的交易都在本機帳本，這一頁之後會整理成圖表。", nil)
	})
}

func iconButton(label string, icon *ui.SVG) ui.Element {
	return ui.Button("").Label(label).Style(s.MinWidth(44), s.Height(44)).Children(func() { ui.Icon(icon) })
}

func (a *app) settingsView() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Key("settings").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		topBar("設定", nil, nil)
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(3)), s.Padding(t.Space(3), pageX)).Children(func() {
			a.about.view()
			if a.about.testChannel() {
				ui.Button("原生能力檢查").Style(s.Height(tapTarget)).OnClick(a.openProbe)
			}
		})
	})
}
