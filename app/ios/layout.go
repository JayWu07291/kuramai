package main

import (
	_ "embed"
	"fmt"

	"github.com/JayWu07291/kuramai/screen"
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

func (a *app) view(c *ui.Context) {
	if a.state.Phase != screen.PhaseReady {
		a.loginView(c)
		return
	}
	if a.state.Entry != nil {
		a.entryView(c.Key("entry"))
		return
	}
	a.sheet, a.choosingCurrency, a.typingItem = sheetNone, false, false
	ui.Column(c).Fill().Children(func() {
		switch a.state.Tab {
		case screen.TabSettings:
			a.settingsView(c.Key("settings"))
		case screen.TabAccounts:
			a.accountsView(c.Key("accounts"))
		default:
			a.homeView(c.Key("home"))
		}
		if n := len(a.state.Failed()); n > 0 {
			where := "首頁"
			if a.state.Tab == screen.TabHome {
				where = "列表最上面"
			}
			ui.Text(c, fmt.Sprintf("有 %d 筆沒有存成，請看%s。", n, where)).TextColor(c.Theme().Danger).Padding(c.Theme().Space(2), c.Theme().Space(4))
		}
		ui.Divider(c)
		a.tabBar(c)
	})
}

func (a *app) loginView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Center().Gap(t.Space(3)).Padding(t.Space(4)).Children(func() {
		ui.Text(c, "Kuramai").FontSize(28).Bold()
		if a.state.Phase == screen.PhaseRelogin {
			ui.Text(c, "需要重新登入").FontSize(20).Bold()
			ui.Text(c, "登入已過期。請再用瀏覽器登入 1 次。").TextColor(t.TextMuted)
		} else {
			ui.Text(c, "用瀏覽器登入 Cloudflare Access，登入後會回到 APP。").TextColor(t.TextMuted)
		}
		if ui.PrimaryButton(c, "用瀏覽器登入").Height(44).Disabled(a.state.AuthBusy).Clicked() {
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

func (a *app) accountsView(c *ui.Context) {
	t := c.Theme()
	if a.state.Accounts.NeedsRead() {
		a.readAccounts()
	}
	p := a.state.Accounts
	ui.Column(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(t.Space(3), t.Space(4)).Children(func() {
			ui.Text(c, "帳戶").FontSize(28).Bold()
			ui.Spacer(c)
			if p.Loading {
				ui.Spinner(c).Label("讀取中")
			} else if iconButton(c, "重新讀取", refreshIcon).Clicked() {
				a.rereadAccounts()
			}
		})
		readError(c, p.Error, p.Loaded)
		ui.Scroll(c.Key("list")).Fill().Children(func() {
			accountRows(c.Key("active"), p.Content.Active)
			if len(p.Content.Archived) > 0 {
				ui.Text(c, "已封存").FontSize(13).TextColor(t.TextMuted).Padding(t.Space(4), t.Space(4), t.Space(1))
				accountRows(c.Key("archived"), p.Content.Archived)
			}
		})
	})
}

func iconButton(c *ui.Context, label string, icon *ui.SVG) ui.Element {
	return ui.Button(c, "").Label(label).MinWidth(44).Height(44).Children(func() { ui.Icon(c, icon) })
}

func readError(c *ui.Context, message string, loaded bool) {
	if message == "" {
		return
	}
	t := c.Theme()
	message = "讀取失敗：" + message + "。"
	if loaded {
		message += "現在顯示上次讀取的內容。"
	}
	ui.Text(c, message).TextColor(t.Danger).Padding(0, t.Space(4), t.Space(2))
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

func (a *app) settingsView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Gap(t.Space(3)).Padding(t.Space(3), t.Space(4)).Children(func() {
		ui.Text(c, "設定").FontSize(28).Bold()
		a.about.view(c)
		if ui.Button(c, "清除快取").Height(44).Clicked() {
			a.state.CacheCleared(a.sync.ClearCache())
		}
		if a.state.CacheMessage != "" {
			ui.Text(c, a.state.CacheMessage).TextColor(t.TextMuted)
		}
		if a.state.CacheError != "" {
			ui.Text(c, "清除快取失敗："+a.state.CacheError).TextColor(t.Danger)
		}
		if n := a.state.Unsent(); n > 0 {
			ui.Text(c, fmt.Sprintf("還有 %d 筆沒有存好。在首頁再送或放棄後，才能登出。", n)).TextColor(t.TextMuted)
		}
		if ui.Button(c, "登出").Height(44).Disabled(a.state.AuthBusy || a.state.Unsent() > 0).Clicked() {
			a.logout()
		}
		if a.state.AuthError != "" {
			ui.Text(c, "登出失敗："+a.state.AuthError).TextColor(t.Danger)
		}
	})
}

func (a *app) tabBar(c *ui.Context) {
	t := c.Theme()
	tab := func(c *ui.Context, which screen.Tab, label string, icon *ui.SVG) {
		color := t.TextMuted
		if a.state.Tab == which {
			color = t.Accent
		}
		ui.Column(c).Grow(1).AlignItems(ui.Center).Gap(t.Space(0.5)).Padding(t.Space(2)).Label(label).
			OnClick(func() { a.state.Open(which) }).Children(func() {
			ui.Icon(c, icon).FontSize(24).TextColor(color)
			ui.Text(c, label).FontSize(11).TextColor(color)
		})
	}
	ui.Row(c).FillWidth().Children(func() {
		tab(c.Key("tab-home"), screen.TabHome, "首頁", homeIcon)
		tab(c.Key("tab-accounts"), screen.TabAccounts, "帳戶", walletIcon)
		tab(c.Key("tab-settings"), screen.TabSettings, "設定", settingsIcon)
	})
}
