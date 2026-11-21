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
	buildNumber = "dev"
	workerURL   = "https://kuramai-test.azabu-mai.workers.dev"
	urlScheme   = "kuramai-test"
)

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
	mygo.App.OnOpenURL(func(raw string) {
		if a.win == nil {
			a.early = append(a.early, raw)
			return
		}
		a.win.Update(func() { a.openURL(raw) })
	})
	mygo.App.WhenReady(func() {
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
