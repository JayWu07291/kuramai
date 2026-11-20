// iPhone APP 的入口（#232）。目前只有 1 頁：APP 的版本、build 號和連的 Worker。
// 還沒有登入，也不讀 Worker。
//
// 「正式」和「測試」用同一份程式碼。差別由建置時的環境變數決定（.github/workflows/ios.yml）：
// mygo.json 的 bundle ID、名稱和 scheme，以及下面 2 個用 MYGO_LDFLAGS 的 -X 寫入的值。
// 程式不得寫死 bundle ID：SideStore 會在後面加上 . 和 team ID。
package main

import (
	"fmt"
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var (
	// buildNumber 是 CI 的 run number，也是 Info.plist 的 CFBundleVersion。本機建置是 dev。
	buildNumber = "dev"
	// workerURL 是這個 APP 連的新 Worker。預設是測試環境，本機建置不會連到正式環境。
	workerURL = "https://kuramai-test.azabu-mai.workers.dev"
)

// about 是設定頁之後要顯示的 APP 資訊。
type about struct{ version, build, worker string }

func (a about) view(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Center().Gap(12).Padding(16, 16, 16, 16).Children(func() {
		ui.Text(c, "Kuramai").FontSize(28).Bold()
		ui.Text(c, fmt.Sprintf("版本 %s（build %s）", a.version, a.build)).FontSize(17)
		ui.Text(c, a.worker).FontSize(13).TextColor(t.TextMuted)
	})
}

func main() {
	a := about{version: mygo.App.Version(), build: buildNumber, worker: workerURL}
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{Title: "Kuramai", Content: ui.View(a.view)})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
