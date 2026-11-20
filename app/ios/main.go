// iPhone APP 的入口：登入、帳戶頁（只讀）和設定頁（#233）。
//
// 「正式」和「測試」用同一份程式碼。差別由建置時的環境變數決定（.github/workflows/ios.yml）：
// mygo.json 的 bundle ID、名稱和 scheme，以及下面 3 個用 MYGO_LDFLAGS 的 -X 寫入的值。
// 程式不得寫死 bundle ID：SideStore 會在後面加上 . 和 team ID。
package main

import (
	"fmt"
	"log"

	"github.com/JayWu07291/kuramai/auth"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var (
	// buildNumber 是 CI 的 run number，也是 Info.plist 的 CFBundleVersion。本機建置是 dev。
	buildNumber = "dev"
	// workerURL 是這個 APP 連的新 Worker。預設是測試環境，本機建置不會連到正式環境。
	workerURL = "https://kuramai-test.azabu-mai.workers.dev"
	// urlScheme 是 mygo.json 的 urlSchemes，登入的回呼是 <urlScheme>://oauth/callback（#139）。
	urlScheme = "kuramai-test"
)

// about 是設定頁的 APP 資訊。
type about struct{ version, build, worker string }

func (a about) view(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Gap(t.Space(1)).Children(func() {
		ui.Text(c, fmt.Sprintf("版本 %s（build %s）", a.version, a.build)).FontSize(17)
		ui.Text(c, a.worker).FontSize(13).TextColor(t.TextMuted)
	})
}

func main() {
	login := auth.New(auth.Config{
		Resource:    workerURL,
		RedirectURI: urlScheme + "://oauth/callback",
		ClientName:  "kuramai iPhone",
		Secrets:     mygoSecrets{},
		OpenBrowser: mygo.Shell.OpenExternal,
	})
	a := &app{
		about: about{version: mygo.App.Version(), build: buildNumber, worker: workerURL},
		auth:  login,
		api:   screen.NewWorker(workerURL, login.HTTPClient()),
	}
	// 在 Run 之前註冊，才收得到冷啟動 APP 的網址。
	mygo.App.OnOpenURL(func(raw string) {
		if a.win == nil {
			a.early = append(a.early, raw)
			return
		}
		a.win.Update(func() { a.openURL(raw) })
	})
	mygo.App.WhenReady(func() {
		// Secrets（Keychain）在 APP 準備好後才讀：Run 之前 MyGO 的 backend 還沒建立。
		a.state = screen.New(login.LoggedIn())
		a.win = mygo.NewWindow(mygo.WindowOptions{Title: "Kuramai", Content: ui.View(a.view)})
		a.win.Update(func() {
			for _, raw := range a.early {
				a.openURL(raw)
			}
			a.early = nil
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
