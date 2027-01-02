package main

import (
	"fmt"
	"time"

	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type screenRoute int

const (
	routeCategories screenRoute = iota
	routeMain
)

func (a *app) currentRoute() screenRoute {
	if a.state.CategoriesState.CategoriesOpen.Get() && a.state.EntryState.Entry.Get() == nil {
		return routeCategories
	}
	return routeMain
}

func (a *app) view() {
	a.initSignals()
	c := ui.Current()
	a.saveThemesOnChange()
	ui.Effect(func() { applyLook(c, a.shell.look.Get()) })
	ui.Watch(a.state.EntryState.Entry.Get, func(e, _ *screen.Entry) {
		if e == nil {
			a.resetEntryOverlays()
		}
	})
	ui.Watch(a.state.AccountsState.CashCount.Get, func(f, _ *screen.CashCountForm) {
		if f == nil {
			a.accounts.askingDelete.Set(false)
		}
	})
	ui.Watch(a.state.AccountsState.AccountForm.Get, func(f, _ *screen.AccountForm) {
		if f == nil {
			a.resetAccountFormOverlays()
		}
	})
	a.toastHost()
	a.watchDay(c)
	a.watchStats()
	a.watchShownView()
	ui.DynamicOn(a.currentRoute, func(r screenRoute) {
		switch r {
		case routeCategories:
			a.categoriesView()
		default:
			a.mainView()
		}
	})
	a.entryLayer()
}

func (a *app) entryLayer() {
	safe := ui.Current().SafeArea()
	ui.Show(func() bool {
		return a.state.EntryState.Entry.Get() != nil
	}, func() {
		motionAttrs := []s.Attr{ui.Animate(enterExit("slide-in", "slide-out", ui.Transition{Pose: true})), s.Enter(s.TranslatePercent(0, 100)), s.Exit(s.TranslatePercent(0, 100))}
		entryBody := func() {
			ui.DynamicOn(a.state.EntryState.Entry.Get, func(e *screen.Entry) {
				if e != nil {
					a.entryView(e)
				}
			})
		}
		content := entryBody
		if a.entry.grow {
			size := ui.Current().Size().Peek()
			r := a.entry.from
			from := s.ClipInset(s.Inset{Top: r.Y, Right: size.Width - r.X - r.W, Bottom: size.Height - r.Y - r.H, Left: r.X, Radius: cardRadius})
			motionAttrs = []s.Attr{ui.Animate(enterExit("row-into-page", "page-into-row", ui.Transition{ClipInset: true})), s.Enter(from), s.Exit(from)}
			content = func() {
				in := motion("page-content-in")
				fade := ui.NewAnimated(0, ui.Animation{Duration: in.duration, Delay: in.delay, Ease: in.ease(), NonMotion: true})
				fade.Set(1)
				ui.Column().Key("entry-content").Style(s.Width(s.Fill), s.Height(s.Fill), ui.LiveOpacity(fade),
					ui.Animate(enterExit("page-content-in", "page-content-out", ui.Transition{Opacity: true})),
					s.Exit(s.Opacity(0))).Children(entryBody)
			}
		}
		ui.Overlay(func() {
			ui.Column().Key("entry-layer").Style(append([]s.Attr{
				s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
				s.Background(s.Palette.Background),
				s.Padding(func() s.Edges {
					in := safe.Get()
					return s.Pad(in.Top, 0, in.Bottom, 0)
				}),
			}, motionAttrs...)...).Role(ui.RoleDialog).Label("記帳").Modal().Children(content)
		})
	})
}

func (a *app) mainView() {
	safe := ui.Current().SafeArea()
	inset := func() float32 {
		if a.bannerShown() {
			return 0
		}
		return safe.Get().Top
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Children(func() {
		a.syncBanner()
		ui.Box().Key("tab-pages").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Position(s.Relative), s.Overflow(s.Clip),
			s.Margin(func() s.Edges { return s.Pad(-inset(), 0, -safe.Get().Bottom, 0) })).Children(func() {
			a.shell.tabPager = newPager(tabKey(a.state.Tab.Peek()))
			ui.Watch(a.state.Tab.Get, func(tab, _ screen.Tab) {
				if tabKey(tab) != a.shell.tabPager.current.Peek() {
					a.shell.tabPager.jump(tabKey(tab))
				}
			})
			for _, it := range tabs {
				if it.tab == screen.TabEntry {
					continue
				}
				a.shell.tabPager.page(tabKey(it.tab), nil, func() {
					if it.tab == screen.TabHome {
						a.homeView(inset)
						return
					}
					ui.Column().Key("below-status").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0),
						s.Padding(func() s.Edges { return s.Pad(inset(), 0, 0, 0) })).Children(func() {
						switch it.tab {
						case screen.TabStats:
							a.statsView()
						case screen.TabSettings:
							a.settingsView()
						default:
							a.accountsView()
						}
					})
				})
			}
		})
		ui.Overlay(func() {
			a.bottomFade()
			a.tabCapsule()
		})
	})
	a.accountPages()
	a.accountSheets()
	a.statsPages()
	a.budgetPages()
	a.recurringPages()
	a.themePages()
	a.syncPages()
}

const (
	bottomFadeHeight = floatOffset + capsuleHeight
	bottomFadeBlur   = 6
)

func (a *app) bottomFade() {
	fade := &ui.LinearGradient{From: s.Transparent, To: s.RGB(0, 0, 0), Angle: 180}
	ui.Box().Key("bottom-fade").PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0),
		s.Bottom(0), s.Height(bottomFadeHeight)).
		Material(glass.Blur{Radius: bottomFadeBlur, Mask: fade}).Children(func() {
		ui.Row().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
			s.Background(a.color(func(r roles) s.Color { return r.Background.Alpha(0.4) }))).
			Mask(ui.Mask{Image: *fade})
	})
}

func tabKey(t screen.Tab) string { return fmt.Sprint("tab-", int(t)) }

func floatClearanceSpace() {
	ui.Column().Key("float-clearance").Style(s.Width(s.Fill), s.Height(floatClearance), s.NoShrink(true))
}

func iconButton(label string, icon *ui.SVG) ui.Element {
	return ui.Row().Key(label).Style(s.Width(tapTarget), s.Height(tapTarget), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true),
		s.Pressed(s.Opacity(0.5)), s.Disabled(s.Opacity(0.4))).Role(ui.RoleButton).Label(label).Focusable().Children(func() {
		ui.Icon(icon).Style(s.FontSize(24))
	})
}

func (a *app) settingsView() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Key("settings").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		topBar("設定", nil, nil)
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(3)), s.Padding(t.Space(3), pageX)).Children(func() {
			ui.Column().Key("sync-section").Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				cardTitle("同步與備份")
				a.card("sync-card", a.syncRow)
			})
			ui.Column().Key("bookkeeping-section").Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				cardTitle("記帳")
				a.card("bookkeeping-card", func() {
					a.listRow(listItem{key: "recurring", title: "定期交易", icon: repeatIcon, height: singleRow, chevron: true, line: iconLine, open: a.state.OpenRecurring})
					a.listRow(listItem{key: "budget", title: "預算", icon: budgetIcon, height: singleRow, chevron: true, open: a.state.OpenBudget})
				})
			})
			ui.Column().Key("appearance-section").Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				cardTitle("外觀")
				a.card("appearance-card", a.themeRow)
			})
			ui.Column().Key("other-section").Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				cardTitle("其他")
				a.card("other-card", a.versionRow)
			})
		})
	})
}

const dayCheck = time.Minute

func (a *app) watchDay(c *ui.Context) {
	var cancel func()
	var check func()
	check = func() {
		if today := a.today(); today != ui.Untrack(a.state.Today) {
			a.state.Reopen(today)
			a.reload()
		}
		cancel = c.After(dayCheck, check)
	}
	cancel = c.After(dayCheck, check)
	ui.OnCleanup(func() { cancel() })
}
