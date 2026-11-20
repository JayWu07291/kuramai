package main

// iPhone 版面：每個畫面的 MyGO 元件排列。只讀畫面狀態（a.state），操作交給 actions.go。
// 外觀照 DESIGN.md 的開發期規則：MyGO 預設主題，不覆寫值；顏色和尺寸只從 c.Theme() 取；
// 圖示是 Remix Icon 的線條版 SVG。分頁列自己畫：iOS 的 UITabBar 是液態玻璃（DESIGN.md 不要的樣式）。

import (
	_ "embed"

	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

var (
	//go:embed icons/remix/wallet-3-line.svg
	walletSVG []byte
	//go:embed icons/remix/settings-3-line.svg
	settingsSVG []byte
	//go:embed icons/remix/refresh-line.svg
	refreshSVG []byte

	walletIcon   = ui.MustParseSVG(walletSVG)
	settingsIcon = ui.MustParseSVG(settingsSVG)
	refreshIcon  = ui.MustParseSVG(refreshSVG)
)

func (a *app) view(c *ui.Context) {
	if a.state.Phase != screen.PhaseReady {
		a.loginView(c)
		return
	}
	ui.Column(c).Fill().Children(func() {
		switch a.state.Tab {
		case screen.TabSettings:
			a.settingsView(c.Key("settings"))
		default:
			a.accountsView(c.Key("accounts"))
		}
		ui.Divider(c)
		a.tabBar(c)
	})
}

// loginView 是第一次打開、登出後和「需要重新登入」時的畫面。
func (a *app) loginView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Center().Gap(t.Space(3)).Padding(t.Space(4)).Children(func() {
		ui.Text(c, "Kuramai").FontSize(28).Bold()
		if a.state.Phase == screen.PhaseRelogin {
			ui.Text(c, "需要重新登入").FontSize(20).Bold()
			ui.Text(c, "登入已過期。請再用 Safari 登入 1 次。").TextColor(t.TextMuted)
		} else {
			ui.Text(c, "用 Safari 登入 Cloudflare Access，登入後會回到 APP。").TextColor(t.TextMuted)
		}
		if ui.PrimaryButton(c, "用 Safari 登入").Height(44).Disabled(a.state.AuthBusy).Clicked() {
			a.login()
		}
		if a.state.AuthBusy {
			ui.Spinner(c).Label("登入中")
		}
		if a.state.AuthError != "" {
			ui.Text(c, "登入失敗："+a.state.AuthError).TextColor(t.Danger)
		}
	})
}

// accountsView 是帳戶頁：每個付款帳戶和餘額，外幣帳戶加原幣餘額。只能看。
func (a *app) accountsView(c *ui.Context) {
	t := c.Theme()
	p := a.state.Accounts
	if p.NeedsRead() {
		a.readAccounts()
	}
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(t.Space(3), t.Space(4)).Children(func() {
			ui.Text(c, "帳戶").FontSize(28).Bold()
			ui.Spacer(c)
			if p.Loading {
				ui.Spinner(c).Label("讀取中")
			} else if ui.Button(c, "").Label("重新讀取").Children(func() { ui.Icon(c, refreshIcon) }).Clicked() {
				a.readAccounts()
			}
		})
		if p.Error != "" {
			ui.Text(c, "讀取失敗："+p.Error).TextColor(t.Danger).Padding(0, t.Space(4))
		}
		ui.Scroll(c.Key("list")).Fill().Children(func() {
			accountRows(c.Key("active"), p.Content.Active)
			if len(p.Content.Archived) > 0 {
				ui.Text(c, "已封存").FontSize(13).TextColor(t.TextMuted).Padding(t.Space(4), t.Space(4), t.Space(1))
				accountRows(c.Key("archived"), p.Content.Archived)
			}
		})
	})
}

func accountRows(c *ui.Context, rows []screen.AccountRow) {
	t := c.Theme()
	for _, r := range rows {
		k := c.Key(r.ID)
		ui.Row(k).FillWidth().AlignItems(ui.Center).Padding(t.Space(3), t.Space(4)).Gap(t.Space(3)).Children(func() {
			ui.Text(k, r.Name).FontSize(17).Grow(1)
			ui.Column(k).AlignItems(ui.End).Gap(t.Space(0.5)).Children(func() {
				ui.Text(k, r.Balance).FontSize(17)
				if r.Orig != "" {
					ui.Text(k, r.Orig).FontSize(13).TextColor(t.TextMuted)
				}
			})
		})
		ui.Divider(k)
	}
}

// settingsView 是設定頁：APP 的版本、build 號、連的 Worker，和「登出」。
func (a *app) settingsView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Gap(t.Space(3)).Padding(t.Space(3), t.Space(4)).Children(func() {
		ui.Text(c, "設定").FontSize(28).Bold()
		a.about.view(c)
		if ui.Button(c, "登出").Height(44).Disabled(a.state.AuthBusy).Clicked() {
			a.logout()
		}
		if a.state.AuthError != "" {
			ui.Text(c, "登出失敗："+a.state.AuthError).TextColor(t.Danger)
		}
	})
}

// tabBar 是底部的分頁列。選中的分頁用 Accent 色。
func (a *app) tabBar(c *ui.Context) {
	t := c.Theme()
	tab := func(c *ui.Context, which screen.Tab, label string, icon *ui.SVG) {
		color := t.TextMuted
		if a.state.Tab == which {
			color = t.Accent
		}
		ui.Column(c).Grow(1).AlignItems(ui.Center).Gap(t.Space(0.5)).Padding(t.Space(2)).Label(label).
			OnClick(func() { a.state.Tab = which }).Children(func() {
			ui.Icon(c, icon).FontSize(24).TextColor(color)
			ui.Text(c, label).FontSize(11).TextColor(color)
		})
	}
	ui.Row(c).FillWidth().Children(func() {
		tab(c.Key("tab-accounts"), screen.TabAccounts, "帳戶", walletIcon)
		tab(c.Key("tab-settings"), screen.TabSettings, "設定", settingsIcon)
	})
}
