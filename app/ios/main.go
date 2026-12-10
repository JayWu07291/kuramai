package main

import (
	"log"

	"github.com/JayWu07291/kuramai/app/ios/iosnative"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	buildNumber = "dev"
	channel     = "test"
)

type about struct{ version, build, channel string }

func (a about) testChannel() bool { return a.channel == "test" }

func (a about) view() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(s.Gap(t.Space(1))).Children(func() {
		ui.Textf("版本 %s（build %s）", a.version, a.build).Style(s.FontSize(17))
		if a.channel != "" {
			ui.Text(a.channel).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		}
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

func main() {
	a := &app{
		about:    about{version: mygo.App.Version(), build: buildNumber, channel: channel},
		rates:    rates.New(rates.Config{}),
		platform: newPlatform(),
		creds:    keychainCreds{secrets: mygo.Secrets},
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
		if a.about.testChannel() {
			a.native, a.nativeErr = iosnative.New()
		}
		a.online = a.platform.Online()
		a.state = screen.New(a.online, a.today(), screen.LoadPreferences(a.dataDir), screen.LoadThemes(a.dataDir))
		a.win = mygo.NewWindow(mygo.WindowOptions{Title: "Kuramai", Content: ui.View(a.view)})
		update := func(fn func()) { a.win.Update(fn) }
		a.run = newLiveRunner(update)
		a.win.Update(func() {
			a.start()
			for _, raw := range a.early {
				a.openURL(raw)
			}
			a.early = nil
			a.bump()
		})
		mygo.App.OnActivate(func(bool) {
			update(a.activate)
		})
		mygo.App.OnDidResignActive(func() {
			update(a.flush)
		})
		a.platform.OnNetworkChanged(func(online bool) {
			update(func() { a.networkChanged(online) })
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
