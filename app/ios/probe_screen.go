package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/JayWu07291/kuramai/app/ios/iosnative"
	"github.com/JayWu07291/kuramai/app/ios/probe"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/camera"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type probeCheck struct {
	name string
	hint string
	run  func(ctx context.Context) probe.Result
}

func (a *app) openProbe() {
	a.probing = true
	a.bump()
}

func (a *app) closeProbe() {
	a.probing = false
	a.bump()
}

func (a *app) nativeCheck(fn func(ctx context.Context, b iosnative.Bridge) probe.Result) func(context.Context) probe.Result {
	return func(ctx context.Context) probe.Result {
		if a.native == nil {
			return probe.Failure("iosnative", a.nativeErr)
		}
		return fn(ctx, a.native)
	}
}

func (a *app) probeChecks() []probeCheck {
	return []probeCheck{
		{name: "SQLite", hint: "建庫、讀寫、WAL checkpoint、關閉後重開", run: func(ctx context.Context) probe.Result {
			return probe.SQLite(ctx, a.dataDir)
		}},
		{name: "Keychain", hint: "mygo.Secrets 寫入、讀回、刪除", run: func(context.Context) probe.Result {
			return probe.Secrets(mygo.Secrets)
		}},
		{name: "剪貼簿", hint: "寫入、讀回、mygo.Clipboard.Clear()", run: func(context.Context) probe.Result {
			return probe.Clipboard(mygo.Clipboard)
		}},
		{name: "排除 iCloud 備份", hint: "對資料目錄裡的測試檔設定 NSURLIsExcludedFromBackupKey 並讀回", run: a.nativeCheck(func(_ context.Context, b iosnative.Bridge) probe.Result {
			return probe.Backup(b, a.dataDir)
		})},
		{name: "選色", hint: "UIColorPickerViewController", run: a.nativeCheck(func(ctx context.Context, b iosnative.Bridge) probe.Result {
			pick, err := b.PickColor(ctx, a.win, "#3366CC")
			if err != nil {
				return probe.Failure("PickColor", err)
			}
			if !pick.Picked {
				return probe.Ask("沒有選色就關閉，回傳初始值 %s；選色畫面不應有透明度滑桿", pick.Hex)
			}
			return probe.Ask("選到 %s；選色畫面不應有透明度滑桿", pick.Hex)
		})},
	}
}

func (a *app) probeView() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Key("probe").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(1)), s.Padding(t.Space(1), t.Space(2))).Children(func() {
			iconButton("返回", previousIcon).Key("back").OnClick(a.closeProbe)
			ui.Text("原生能力檢查").Style(s.FontSize(28), s.FontWeight(s.Bold))
		})
		ui.Divider()
		ui.ScrollView().Key("body").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(4)), s.Padding(t.Space(3), t.Space(4))).Children(func() {
				for _, check := range a.probeChecks() {
					probeRow(check)
				}
				a.cameraProbe()
				a.backgroundProbe()
				safeAreaProbe()
			})
		})
	})
}

func probeStatus(result *ui.Signal[probe.Result]) {
	text := ui.NewMemo(func() string { return result.Get().Text() })
	ui.Text(text).Style(s.Grow(1), s.Shrink(1), s.FontSize(13), s.TextColor(func() s.Color {
		switch result.Get().Status {
		case probe.Passed:
			return s.Palette.Success
		case probe.Failed:
			return s.Palette.Danger
		}
		return s.Palette.TextMuted
	}))
}

func probeRow(check probeCheck) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	result := ui.NewSignal(probe.Result{Detail: "尚未執行"})
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	probeSection(check.name, check.hint, func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			probeStatus(result)
			running := func() bool { return result.Get().Status == probe.Running }
			ui.Button("執行").Label("執行 " + check.name).Style(s.Height(44)).Disabled(running).OnClick(func() {
				result.Set(probe.Result{Status: probe.Running})
				go func() {
					r := check.run(ctx)
					c.Post(func() { result.Set(r) })
				}()
			})
		})
	})
}

func probeSection(name, hint string, body func()) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Key(name).Style(s.Width(s.Fill), s.Gap(t.Space(1))).Children(func() {
		ui.Text(name).Style(s.FontSize(17), s.FontWeight(s.Bold))
		ui.Text(hint).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		body()
	})
}

func (a *app) cameraProbe() {
	t := ui.Untrack(ui.Current().Theme)
	scanning := ui.NewSignal(false)
	result := ui.NewSignal(probe.Result{Detail: "尚未掃描"})
	probeSection("QR code 掃描", "plugins/camera，對準任一 QR code", func() {
		probeStatus(result)
		ui.Show(scanning.Get, func() {
			c := ui.Current()
			cam, err := camera.New(a.win, camera.Options{OnCode: func(got camera.Code) {
				c.Post(func() { result.Set(probe.Pass("讀到 %s", got.Text)) })
			}})
			if err != nil {
				c.Post(func() { result.Set(probe.Failure("camera.New", err)) })
			} else {
				ui.OnCleanup(cam.Destroy)
				ui.WebView(cam).Style(s.Width(s.Fill), s.Height(280), s.Radius(t.Radius))
			}
			ui.Button("關閉相機").Style(s.Height(44)).OnClick(func() { scanning.Set(false) })
		}, func() {
			ui.Button("開啟相機").Style(s.Height(44)).OnClick(func() { scanning.Set(true) })
		})
	})
}

func (a *app) backgroundProbe() {
	c := ui.Current()
	result := ui.NewSignal(probe.Result{Detail: "切到背景再回來，這裡會顯示經過的時間"})
	var task io.Closer
	var left time.Time
	end := func() error {
		if task == nil {
			return nil
		}
		err := task.Close()
		task = nil
		return err
	}
	offResign := mygo.App.OnDidResignActive(func() {
		c.Post(func() {
			if a.native == nil {
				result.Set(probe.Failure("iosnative", a.nativeErr))
				return
			}
			if err := end(); err != nil {
				result.Set(probe.Failure("結束上一個背景任務", err))
				return
			}
			left = time.Now()
			task = a.native.BeginBackgroundTask("kuramai-probe")
		})
	})
	offActive := mygo.App.OnActivate(func(bool) {
		c.Post(func() {
			if task == nil {
				return
			}
			away := time.Since(left).Round(time.Second)
			if err := end(); err != nil {
				result.Set(probe.Failure("結束背景任務", err))
				return
			}
			result.Set(probe.Ask("OnDidResignActive 已觸發並開始背景任務，%s 後回到前景時結束；App 應沒有被系統終止", away))
		})
	})
	ui.OnCleanup(func() {
		offResign()
		offActive()
		_ = end()
	})
	probeSection("背景任務", "OnDidResignActive 搭 BeginBackgroundTask", func() {
		probeStatus(result)
	})
}

func safeAreaProbe() {
	safe := ui.Current().SafeArea()
	probeSection("Safe area", "Context.SafeArea，旋轉或叫出鍵盤時應跟著變", func() {
		text := ui.NewMemo(func() string {
			in := safe.Get()
			return fmt.Sprintf("上 %.0f、下 %.0f、左 %.0f、右 %.0f", in.Top, in.Bottom, in.Left, in.Right)
		})
		ui.Text(text).Style(s.FontSize(13))
	})
}
