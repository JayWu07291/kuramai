package main

import (
	"fmt"

	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type screenRoute int

const (
	routeCategories screenRoute = iota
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
		case routeProbe:
			a.probeView()
		default:
			a.mainView()
		}
	})
	a.entryLayer()
}

func (a *app) entryLayer() {
	safe := ui.Current().SafeArea()
	ui.Show(func() bool {
		a.rev.Get()
		return a.state.Entry != nil
	}, func() {
		from := s.TranslatePercent(0, 100)
		if a.state.Entry.Editing() {
			from = s.TranslatePercent(100, 0)
		}
		ui.Overlay(func() {
			ui.Column().Key("entry-layer").Style(
				s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
				s.Background(s.Palette.Background),
				s.Padding(func() s.Edges {
					in := safe.Get()
					return s.Pad(in.Top, 0, in.Bottom, 0)
				}),
				ui.Animate(enterExit("slide-in", "slide-out", ui.Transition{Pose: true})),
				s.Enter(from), s.Exit(from),
			).Role(ui.RoleDialog).Label("記帳").Modal().Children(a.entryView)
		})
	})
}

func (a *app) mainView() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Children(func() {
		a.offlineBanner()
		ui.Box().Key("tab-pages").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Position(s.Relative), s.Overflow(s.Clip)).Children(func() {
			first := true
			ui.DynamicOn(func() screen.Tab {
				a.rev.Get()
				return a.state.Tab
			}, func(tab screen.Tab) {
				style := append([]s.Attr{s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0)}, slideAcross(a.tabDir, !first)...)
				first = false
				ui.Column().Key(fmt.Sprint("tab-", tab)).Style(style...).Children(func() {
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
			})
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
