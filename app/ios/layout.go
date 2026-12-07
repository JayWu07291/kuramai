package main

import (
	_ "embed"
	"fmt"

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
	routeLogin screenRoute = iota
	routeCategories
	routeEntry
	routeConflict
	routeMain
)

func (a *app) currentRoute() screenRoute {
	a.rev.Get()
	if a.state.Phase != screen.PhaseReady {
		return routeLogin
	}
	if a.state.CategoriesOpen {
		return routeCategories
	}
	if a.state.Entry != nil {
		return routeEntry
	}
	if _, ok := a.state.Conflict(); ok {
		return routeConflict
	}
	return routeMain
}

func (a *app) view() {
	a.initSignals()
	ui.DynamicOn(a.currentRoute, func(r screenRoute) {
		switch r {
		case routeLogin:
			a.loginView()
		case routeCategories:
			a.categoriesView()
		case routeEntry:
			a.entryView()
		case routeConflict:
			a.conflictView()
		default:
			a.mainView()
		}
	})
}

func (a *app) mainView() {
	t := ui.Current().Theme()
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
		ui.Show(func() bool {
			a.rev.Get()
			return len(a.state.Failed()) > 0
		}, func() {
			ui.Text(func() string {
				a.rev.Get()
				where := "首頁"
				if a.state.Tab == screen.TabHome {
					where = "列表最上面"
				}
				return fmt.Sprintf("有 %d 筆送出失敗，請看%s。", len(a.state.Failed()), where)
			}).Style(s.TextColor(s.Palette.Danger), s.Padding(t.Space(2), t.Space(4)))
		})
		ui.Show(func() bool {
			a.rev.Get()
			return a.state.UpdateRequired
		}, func() {
			ui.Text("APP 版本太舊，請到 SideStore 更新。").Style(s.TextColor(s.Palette.Danger), s.Padding(t.Space(2), t.Space(4)))
		})
		ui.Divider()
		a.tabBar()
	})
	a.accountSheets()
}

func (a *app) loginView() {
	t := ui.Current().Theme()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(t.Space(3)), s.Padding(t.Space(4))).Children(func() {
		ui.Text("Kuramai").Style(s.FontSize(28), s.FontWeight(s.Bold))
		ui.Show(func() bool {
			a.rev.Get()
			return a.state.Phase == screen.PhaseRelogin
		}, func() {
			ui.Text("需要重新登入").Style(s.FontSize(20), s.FontWeight(s.Bold))
			ui.Text("登入已過期。請再用瀏覽器登入 1 次。").Style(s.TextColor(s.Palette.TextMuted))
		}, func() {
			ui.Text("用瀏覽器登入 Cloudflare Access，登入後會回到 APP。").Style(s.TextColor(s.Palette.TextMuted))
		})
		ui.PrimaryButton("用瀏覽器登入").Style(s.Height(44)).Disabled(func() bool {
			a.rev.Get()
			return a.state.AuthBusy
		}).OnClick(func() {
			a.login()
		})
		ui.Show(func() bool {
			a.rev.Get()
			return a.state.AuthBusy
		}, func() {
			ui.Spinner().Label("登入中")
		})
		ui.Show(func() bool {
			a.rev.Get()
			return a.state.AuthError != ""
		}, func() {
			ui.Text(func() string {
				a.rev.Get()
				return "登入失敗：" + a.state.AuthError
			}).Style(s.TextColor(s.Palette.Danger))
		})
	})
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
	t := ui.Current().Theme()
	ui.Column().Key("settings").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Gap(t.Space(3)), s.Padding(t.Space(3), t.Space(4))).Children(func() {
		ui.Text("設定").Style(s.FontSize(28), s.FontWeight(s.Bold))
		a.about.view()
		ui.Button("清除快取").Style(s.Height(44)).OnClick(func() {
			a.state.CacheCleared(a.sync.ClearCache())
			a.bump()
		})
		ui.Show(func() bool {
			a.rev.Get()
			return a.state.CacheMessage != ""
		}, func() {
			ui.Text(func() string {
				a.rev.Get()
				return a.state.CacheMessage
			}).Style(s.TextColor(s.Palette.TextMuted))
		})
		ui.Show(func() bool {
			a.rev.Get()
			return a.state.CacheError != ""
		}, func() {
			ui.Text(func() string {
				a.rev.Get()
				return "清除快取失敗：" + a.state.CacheError
			}).Style(s.TextColor(s.Palette.Danger))
		})
		ui.Button("登出").Style(s.Height(44)).Disabled(func() bool {
			a.rev.Get()
			return a.state.AuthBusy
		}).OnClick(func() {
			if a.state.AskLogout() {
				a.logout()
				return
			}
			a.bump()
		})
		ui.Show(func() bool {
			a.rev.Get()
			return a.state.AuthError != ""
		}, func() {
			ui.Text(func() string {
				a.rev.Get()
				return "登出失敗：" + a.state.AuthError
			}).Style(s.TextColor(s.Palette.Danger))
		})
	})
	a.logoutDialog()
}

func (a *app) logoutDialog() {
	t := ui.Current().Theme()
	ui.Watch(a.logoutOpen.Get, func(open, prev bool) {
		if prev && !open && a.state.LogoutWarning != "" {
			a.state.CancelLogout()
			a.bump()
		}
	})
	ui.Dialog(a.logoutOpen, func(_ ui.Element) {
		ui.Text(func() string {
			a.rev.Get()
			return a.state.LogoutWarning
		}).Style(s.FontSize(17), s.FontWeight(s.Bold))
		ui.Text("登出時，排隊中的交易會丟棄。").Style(s.TextColor(s.Palette.TextMuted))
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(2))).Children(func() {
			ui.Button("取消登出").Style(s.Height(44), s.Width(s.Fill)).AutoFocus().OnClick(func() {
				a.state.CancelLogout()
				a.bump()
			})
			ui.Button("丟棄這些交易並登出").Style(s.Height(44), s.Width(s.Fill), s.TextColor(s.Palette.Danger)).OnClick(func() {
				if a.state.DropQueueAndLogout() {
					a.logout()
					return
				}
				a.bump()
			})
		})
	})
}

func (a *app) tabBar() {
	t := ui.Current().Theme()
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
