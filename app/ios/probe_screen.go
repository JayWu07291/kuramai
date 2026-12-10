package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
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

func (a *app) bridge() (iosnative.Bridge, error) {
	if a.native == nil {
		return iosnative.New()
	}
	return a.native, nil
}

func (a *app) nativeCheck(fn func(b iosnative.Bridge) probe.Result) func(context.Context) probe.Result {
	return func(context.Context) probe.Result {
		b, err := a.bridge()
		if err != nil {
			return probe.Result{Detail: "iosnative：" + err.Error()}
		}
		return fn(b)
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
		{name: "排除 iCloud 備份", hint: "對資料目錄設定 NSURLIsExcludedFromBackupKey", run: a.nativeCheck(func(b iosnative.Bridge) probe.Result {
			dir := a.dataDir
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return probe.Result{Detail: "建立資料目錄：" + err.Error()}
			}
			path := filepath.Join(dir, "probe-backup.txt")
			if err := os.WriteFile(path, []byte("probe"), 0o600); err != nil {
				return probe.Result{Detail: "寫入測試檔：" + err.Error()}
			}
			defer func() { _ = os.Remove(path) }()
			if err := b.ExcludeFromBackup(path); err != nil {
				return probe.Result{Detail: "ExcludeFromBackup：" + err.Error()}
			}
			return probe.Result{OK: true, Detail: "ExcludeFromBackup 沒有回傳錯誤"}
		})},
		{name: "選色", hint: "UIColorPickerViewController，畫面上不應有透明度滑桿", run: a.nativeCheck(func(b iosnative.Bridge) probe.Result {
			pick, err := b.PickColor(context.Background(), a.win, "#3366CC")
			if err != nil {
				return probe.Result{Detail: "PickColor：" + err.Error()}
			}
			if !pick.Picked {
				return probe.Result{OK: true, Detail: "關閉時沒有選色，回傳初始值 " + pick.Hex}
			}
			return probe.Result{OK: true, Detail: "選到 " + pick.Hex}
		})},
	}
}

func (a *app) probeView() {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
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

func probeResultText(r probe.Result) string {
	if r.OK {
		return "通過：" + r.Detail
	}
	return "失敗：" + r.Detail
}

func probeRow(check probeCheck) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	status := ui.NewSignal("尚未執行")
	running := ui.NewSignal(false)
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	probeSection(check.name, check.hint, func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			ui.Text(status).Style(s.Grow(1), s.Shrink(1), s.FontSize(13), s.TextColor(func() s.Color {
				switch {
				case strings.HasPrefix(status.Get(), "通過"):
					return s.Palette.Success
				case strings.HasPrefix(status.Get(), "失敗"):
					return s.Palette.Danger
				}
				return s.Palette.TextMuted
			}))
			ui.Button("執行").Label("執行 " + check.name).Style(s.Height(44)).Disabled(running.Get).OnClick(func() {
				running.Set(true)
				status.Set("執行中")
				go func() {
					r := check.run(ctx)
					c.Post(func() {
						running.Set(false)
						status.Set(probeResultText(r))
					})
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
	code := ui.NewSignal("尚未掃描")
	probeSection("QR code 掃描", "plugins/camera，對準任一 QR code", func() {
		ui.Text(code).Style(s.FontSize(13))
		ui.Show(scanning.Get, func() {
			c := ui.Current()
			cam, err := camera.New(a.win, camera.Options{OnCode: func(got camera.Code) {
				c.Post(func() { code.Set("通過：讀到 " + got.Text) })
			}})
			if err != nil {
				ui.Text("失敗：camera.New："+err.Error()).Style(s.FontSize(13), s.TextColor(s.Palette.Danger))
				ui.Button("關閉相機").Style(s.Height(44)).OnClick(func() { scanning.Set(false) })
				return
			}
			ui.OnCleanup(cam.Destroy)
			ui.WebView(cam).Style(s.Width(s.Fill), s.Height(280), s.Radius(t.Radius))
			ui.Button("關閉相機").Style(s.Height(44)).OnClick(func() { scanning.Set(false) })
		}, func() {
			ui.Button("開啟相機").Style(s.Height(44)).OnClick(func() { scanning.Set(true) })
		})
	})
}

func (a *app) backgroundProbe() {
	c := ui.Current()
	status := ui.NewSignal("切到背景再回來，這裡會顯示經過的秒數")
	var task io.Closer
	var left time.Time
	offResign := mygo.App.OnDidResignActive(func() {
		b, err := a.bridge()
		if err != nil {
			c.Post(func() { status.Set("失敗：iosnative：" + err.Error()) })
			return
		}
		left = time.Now()
		task = b.BeginBackgroundTask("kuramai-probe")
	})
	offActive := mygo.App.OnActivate(func(bool) {
		if task == nil {
			return
		}
		err := task.Close()
		task = nil
		away := time.Since(left).Round(time.Second)
		c.Post(func() {
			if err != nil {
				status.Set("失敗：結束背景任務：" + err.Error())
				return
			}
			status.Set(fmt.Sprintf("通過：OnDidResignActive 已觸發，BeginBackgroundTask 已開始並在 %s 後結束", away))
		})
	})
	ui.OnCleanup(func() {
		offResign()
		offActive()
		if task != nil {
			_ = task.Close()
		}
	})
	probeSection("背景任務", "OnDidResignActive 搭 BeginBackgroundTask", func() {
		ui.Text(status).Style(s.FontSize(13))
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
