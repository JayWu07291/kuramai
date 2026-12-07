package main

import (
	"log"
	"time"

	"github.com/JayWu07291/kuramai/auth"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/JayWu07291/kuramai/syncer"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	buildNumber = "dev"
	workerURL   = "http://localhost:8787"
	urlScheme   = "kuramai-test"
)

type about struct{ version, build, worker string }

func (a about) view() {
	t := ui.Current().Theme()
	ui.Column().Style(s.Gap(t.Space(1))).Children(func() {
		ui.Textf("版本 %s（build %s）", a.version, a.build).Style(s.FontSize(17))
		ui.Text(a.worker).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	})
}

func dirOf(name mygo.PathName) string {
	dir, err := mygo.App.Path(name)
	if err != nil {
		log.Print(err)
		return ""
	}
	return dir
}

func openQueue(dir string) *syncer.Queue {
	q, err := syncer.OpenQueue(dir)
	if err != nil {
		log.Print(err)
		q, _ = syncer.OpenQueue("")
	}
	return q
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
	}
	mygo.App.OnOpenURL(func(raw string) {
		if a.win == nil {
			a.early = append(a.early, raw)
			return
		}
		a.win.Update(func() { a.openURL(raw) })
	})
	mygo.App.WhenReady(func() {
		a.dataDir = dirOf(mygo.PathUserData)
		a.sync = syncer.New(syncer.Config{
			BaseURL:  workerURL,
			HTTP:     login.HTTPClient(),
			CacheDir: dirOf(mygo.PathCache),
			Now:      time.Now,
			Actor:    "iphone",
		})
		a.state = screen.New(login.LoggedIn(), mygo.Network.Status().Online, a.sync.Today(), screen.LoadPreferences(a.dataDir))
		a.queue = openQueue(a.dataDir)
		a.state.UseQueue(a.queue)
		a.state.KeepPreferences(a.savePreferences)
		a.win = mygo.NewWindow(mygo.WindowOptions{Title: "Kuramai", Content: ui.View(a.view)})
		a.win.Update(func() {
			for _, raw := range a.early {
				a.openURL(raw)
			}
			a.early = nil
			a.connected()
		})
		mygo.App.OnActivate(func(bool) {
			a.reopen()
			a.win.Update(a.connected)
		})
		mygo.Network.OnChanged(func(st mygo.NetworkStatus) {
			if a.state.CameOnline(st.Online) {
				a.reopen()
				a.win.Update(a.connected)
			}
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
