package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/JayWu07291/kuramai/screen"
	ksync "github.com/JayWu07291/kuramai/sync"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	pairPrefix   = "kuramai-pair:v1:"
	keyPrefix    = "kuramai-key:v1:"
	tagHeight    = 28
	statusIcon   = 44
	pasteAreaH   = 112
	alertDot     = 8
	skeletonRows = 4
)

type syncViewUI struct {
	pairing    *ui.Signal[bool]
	resolving  *ui.Signal[bool]
	askUnpair  *ui.Signal[bool]
	askRestore *ui.Signal[bool]
}

func newSyncViewUI() syncViewUI {
	return syncViewUI{pairing: ui.NewSignal(false), resolving: ui.NewSignal(false), askUnpair: ui.NewSignal(false), askRestore: ui.NewSignal(false)}
}

func envLabel(channel string) string {
	if channel == "prod" {
		return "正式"
	}
	return "測試"
}

func (a *app) tag(text func() string, color func(roles) s.Color) {
	a.rounded(ui.Row().Key("tag").Style(s.Height(tagHeight), s.Padding(0, 8), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)), raised, tagRadius).Children(func() {
		ui.Text(text).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.SingleLine(true), s.TextColor(a.color(color)))
	})
}

func danger(r roles) s.Color    { return r.Danger }
func textColor(r roles) s.Color { return r.Text }
func muted(r roles) s.Color     { return r.TextMuted }

func (a *app) syncRow() {
	a.listRow(listItem{key: "sync", title: "同步與備份", icon: cloudIcon, height: singleRow, chevron: true,
		valueFn: a.state.SyncSummary,
		valueColor: a.color(func(r roles) s.Color {
			if a.state.SyncAlert() != screen.AlertNone {
				return r.Danger
			}
			return r.TextMuted
		}),
		labelFn: func() string { return "同步與備份，" + a.state.SyncSummary() },
		open:    a.state.OpenSync})
}

func (a *app) versionRow() {
	ui.Row().Key("version").Style(s.Width(s.Fill), s.Height(singleRow), s.Padding(0, 16), s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Icon(infoIcon).Style(s.FontSize(24), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Text("版本").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(17))
		ui.Text(fmt.Sprintf("%s（build %s）", a.about.version, a.about.build)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		if a.about.channel == "test" {
			a.tag(func() string { return "測試" }, textColor)
		}
	})
}

func (a *app) syncBanner() {
	banner := ui.NewMemo(a.state.SyncBanner)
	ui.Show(func() bool { return banner.Get().Text != "" }, func() {
		ui.Row().Key("sync-banner").Style(s.Width(s.Fill), s.Justify(s.Center), s.Align(s.Center), s.Gap(4), s.Padding(4, pageX)).Role(ui.RoleStatus).Children(func() {
			alert := func() bool { return banner.Get().Alert != screen.AlertNone }
			color := a.color(func(r roles) s.Color {
				if alert() {
					return r.Danger
				}
				return r.TextMuted
			})
			ui.Icon(func() *ui.SVG {
				if alert() {
					return warningIcon
				}
				return cloudOffIcon
			}).Style(s.FontSize(18), s.TextColor(color))
			ui.Text(func() string { return banner.Get().Text }).Style(s.FontSize(13), s.TextColor(color))
			ui.Show(alert, func() {
				ui.Row().Key("banner-action").Style(s.Height(tapTarget), s.Padding(0, 8), s.Align(s.Center), s.Pressed(s.Opacity(0.6))).
					Role(ui.RoleButton).Label(func() string { return banner.Get().Action }).Focusable().OnClick(a.answerBanner).Children(func() {
					ui.Text(func() string { return banner.Get().Action }).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(a.color(accent)))
				})
			})
		})
	})
}

func (a *app) answerBanner() {
	switch a.state.SyncAlert() {
	case screen.AlertAuth:
		a.state.OpenSync()
		a.state.OpenPairing(screen.PairCamera)
	case screen.AlertDiverged:
		a.state.OpenSync()
		a.state.OpenDivergence()
	}
}

func (a *app) syncPages() {
	ui.Show(a.state.SyncOpen, a.syncPage)
	ui.Show(a.state.DivergenceOpen, a.divergencePage)
	ui.Show(a.state.SnapshotsOpen, a.snapshotsPage)
	ui.Show(func() bool { return a.state.Pairing() == screen.PairCamera }, a.cameraPage)
	ui.Show(func() bool { return a.state.Pairing() == screen.PairPaste }, a.pasteSheet)
	ui.DynamicOn(a.state.Snapshot.Get, func(sh *screen.SnapshotSheet) {
		if sh != nil {
			a.snapshotSheet(sh)
		}
	})
}

func (a *app) syncPage() {
	a.pushPage("sync-page", "同步與備份", a.state.CloseSync, nil, func() {
		ui.DynamicOn(func() bool { return a.state.Sync.Get().Paired }, func(paired bool) {
			if paired {
				a.pairedPage()
				return
			}
			a.unpairedPage()
		})
	})
	a.confirmDialog(a.syncView.askUnpair, "解除雲端同步配對？", "只會清除 Keychain 裡的同步憑證和同步游標。本機帳本完整保留，可以繼續記帳。",
		"取消", "解除配對", func() { a.syncView.askUnpair.Set(false) }, func() {
			a.syncView.askUnpair.Set(false)
			a.unpair()
		})
}

func (a *app) envCard() {
	a.card("env-card", func() {
		ui.Row().Key("env").Style(s.Width(s.Fill), s.Height(singleRow), s.Padding(0, 16), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text("目前環境").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(17))
			a.tag(func() string { return envLabel(a.about.channel) }, textColor)
		})
	})
}

func (a *app) unpairedPage() {
	ui.Column().Key("unpaired").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		themeScroll("unpaired-scroll", func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(16), s.Padding(16, pageX, 0)).Children(func() {
				a.emptyState(emptyPage, cloudIcon, "尚未配對雲端同步", "帳本存在這台 iPhone，本機帳本不受影響。配對後會加密備份到 R2，並和電腦同步。", nil)
				a.envCard()
			})
		})
		ui.Column().Key("pair-actions").Style(s.Width(s.Fill), s.Gap(8), s.Padding(bottomPad(8, 0)), s.NoShrink(true)).Children(func() {
			a.pillOf("掃描 QR code 配對", pillPrimary, false, nil, func() { a.state.OpenPairing(screen.PairCamera) }).Style(s.Width(s.Fill), s.Grow(0), s.Basis(s.Auto))
			a.pillOf("從剪貼簿貼上配對碼", pillPage, false, nil, a.openPaste).Style(s.Width(s.Fill), s.Grow(0), s.Basis(s.Auto))
		})
	})
}

func (a *app) syncBadge() (string, func(roles) s.Color) {
	st := a.state.Sync.Get()
	switch a.state.SyncAlert() {
	case screen.AlertAuth:
		return "憑證已失效", danger
	case screen.AlertDiverged:
		return "版本分歧", danger
	}
	switch {
	case a.state.Syncing():
		return "同步中…", accent
	case !a.state.Online():
		return "離線", muted
	case st.Pending > 0:
		return fmt.Sprintf("%d 筆待上傳", st.Pending), accent
	}
	return "已同步", muted
}

func (a *app) syncDetail() string {
	switch a.state.SyncAlert() {
	case screen.AlertAuth:
		return "憑證已失效，請重新配對。本機照常可以記帳。"
	case screen.AlertDiverged:
		return "雲端和本機的版本分歧，請選一邊。"
	}
	return "最後同步：" + a.state.LastSync()
}

func (a *app) statusCard() {
	alerted := func() bool { return a.state.SyncAlert() != screen.AlertNone }
	a.card("status-card", func() {
		ui.Row().Key("status").Style(s.Width(s.Fill), s.Padding(16), s.Gap(12), s.Align(s.Center), s.Position(s.Relative)).Children(func() {
			a.rounded(ui.Row().Style(s.Width(statusIcon), s.Height(statusIcon), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)), raised, circle).Children(func() {
				ui.Icon(func() *ui.SVG {
					if alerted() {
						return warningIcon
					}
					return cloudIcon
				}).Style(s.FontSize(22), s.TextColor(a.color(func(r roles) s.Color {
					if alerted() {
						return r.Danger
					}
					return r.Accent
				})))
			})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text("Cloudflare R2 加密同步").Style(s.FontSize(17), s.FontWeight(s.Semibold))
				ui.Text(a.syncDetail).Style(s.FontSize(13), s.TextColor(a.color(func(r roles) s.Color {
					if alerted() {
						return r.Danger
					}
					return r.TextMuted
				})))
			})
			a.tag(func() string { text, _ := a.syncBadge(); return text }, func(r roles) s.Color { _, c := a.syncBadge(); return c(r) })
			hairline(16)
		})
		row := func(key, title string, value func() string, line func() float32) {
			ui.Row().Key(key).Style(s.Width(s.Fill), s.Height(singleRow), s.Padding(0, 16), s.Align(s.Center), s.Gap(12), s.Position(s.Relative)).Children(func() {
				ui.Text(title).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(17))
				ui.Text(value).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				hairlineOf(line)
			})
		}
		always := func() float32 { return 16 }
		never := func() float32 { return 0 }
		ui.Row().Key("env").Style(s.Width(s.Fill), s.Height(singleRow), s.Padding(0, 16), s.Align(s.Center), s.Gap(12), s.Position(s.Relative)).Children(func() {
			ui.Text("目前環境").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(17))
			a.tag(func() string { return envLabel(a.about.channel) }, textColor)
			hairline(16)
		})
		row("seq", "已同步序號", a.state.SyncedSeq, always)
		pending := func() bool { return a.state.Sync.Get().Pending > 0 }
		row("key", "加密金鑰", a.state.SyncKey, func() float32 {
			if pending() {
				return 16
			}
			return 0
		})
		ui.Show(pending, func() {
			row("pending", "待上傳變更", func() string { return fmt.Sprintf("%d 筆", a.state.Sync.Get().Pending) }, never)
		})
	})
}

func (a *app) pairedPage() {
	themeScroll("paired-scroll", func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(16), s.Padding(16, pageX, 0)).Children(func() {
			a.statusCard()
			ui.DynamicOn(a.state.SyncAlert, func(alert screen.SyncAlert) {
				switch alert {
				case screen.AlertAuth:
					a.pillOf("重新配對", pillPrimary, false, nil, func() { a.state.OpenPairing(screen.PairCamera) }).Style(s.Width(s.Fill), s.Grow(0), s.Basis(s.Auto))
				case screen.AlertDiverged:
					a.pillOf("處理版本分歧", pillPrimary, false, nil, a.state.OpenDivergence).Style(s.Width(s.Fill), s.Grow(0), s.Basis(s.Auto))
				default:
					off := func() bool { return !a.state.Online() || a.state.Syncing() }
					spin := spinWhile(a.state.Syncing)
					a.pillOf("立即同步", pillPrimary, false, off, a.manualSync).Style(s.Width(s.Fill), s.Grow(0), s.Basis(s.Auto), s.Gap(8)).Children(func() {
						ui.Icon(refreshIcon).Key("icon").Style(s.FontSize(20), s.Order(-1), s.Rotate(spin), s.TextColor(a.color(func(r roles) s.Color {
							if off() {
								return r.PrimaryDisabledText
							}
							return r.AccentText
						})))
					})
				}
			})
			ui.Column().Key("restore").Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				cardTitle("還原與憑證")
				a.card("restore-card", func() {
					a.listRow(listItem{key: "snapshots", title: "歷史快照還原", detail: "從 R2 還原先前的版本", icon: historyIcon, height: listRow, chevron: true, line: iconLine, open: a.openSnapshots})
					a.listRow(listItem{key: "repair", title: "重新配對", icon: qrIcon, height: singleRow, chevron: true, open: func() { a.state.OpenPairing(screen.PairCamera) }})
				})
			})
			a.pillOf("解除配對", pillPage, true, nil, func() { a.syncView.askUnpair.Set(true) }).Style(s.Width(s.Fill), s.Grow(0), s.Basis(s.Auto))
		})
	})
}

func (a *app) openSnapshots() {
	if !a.state.Online() {
		a.platform.Haptic(HapticError)
		a.showError("沒有網路，連上網路後才能看歷史快照")
		return
	}
	a.state.OpenSnapshots()
	a.loadSnapshots()
}

func (a *app) openPaste() {
	text := a.platform.ClipboardRead()
	if !strings.HasPrefix(strings.TrimSpace(text), pairPrefix) {
		text = ""
	}
	a.state.OpenPairing(screen.PairPaste)
	a.state.PairText.Set(strings.TrimSpace(text))
}

func (a *app) cameraPage() {
	a.pushPage("pair-camera", "掃描 QR code", a.state.ClosePairing, nil, func() {
		render, closer, err := a.platform.OpenCameraScanner(a.win, a.scanned)
		if err != nil {
			ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.Justify(s.Center)).Children(func() {
				a.emptyState(emptyPage, warningIcon, "打不開相機", "請到 iPhone 的「設定」允許 Kuramai 使用相機，或改用剪貼簿貼上配對碼。", nil)
			})
		} else {
			ui.OnCleanup(func() { _ = closer.Close() })
			ui.Column().Key("viewfinder").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(8, pageX)).Children(func() {
				ui.Box().Key("preview").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.Radius(cardRadius), s.Overflow(s.Clip)).Children(render)
			})
			ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.Padding(0, pageX), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Text("對準電腦終端機上的 QR code").Style(s.FontSize(15), s.TextAlign(s.Center))
				ui.Text("目前環境："+envLabel(a.about.channel)+"，別的環境的配對碼會被拒絕").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
				ui.Text(a.state.PairError).Style(s.MinHeight(pasteMessage), s.FontSize(13), s.TextColor(s.Palette.Danger), s.TextAlign(s.Center))
			})
		}
		ui.Column().Key("camera-actions").Style(s.Width(s.Fill), s.Padding(bottomPad(8, 0)), s.NoShrink(true)).Children(func() {
			a.pillOf("改用剪貼簿貼上", pillPage, false, nil, a.openPaste).Style(s.Width(s.Fill), s.Grow(0), s.Basis(s.Auto))
		})
	})
}

func (a *app) scanned(text string) {
	if a.syncView.pairing.Peek() {
		return
	}
	code := a.state.ReadPairCode(text, "", a.about.channel)
	if !code.OK {
		a.platform.Haptic(HapticError)
		return
	}
	a.pairWith(code.Creds)
}

func (a *app) pasteSheet() {
	shake := ui.NewAnimated(0, ui.Animation{})
	submit := func() {
		code := a.state.ReadPairCode(a.state.PairText.Peek(), a.platform.ClipboardRead(), a.about.channel)
		if code.ClearClipboard {
			a.platform.ClipboardClear()
		}
		if !code.OK {
			a.platform.Haptic(HapticError)
			refuse(shake)
			return
		}
		a.pairWith(code.Creds)
	}
	ui.Watch(a.state.PairText.Get, func(_, _ string) { a.state.PairError.Set("") })
	a.bottomSheetOf(sheetSpec{title: "從剪貼簿貼上配對碼", close: a.state.ClosePairing, body: func() {
		box := ui.Column().Key("pair-box").Style(s.Width(s.Fill), s.Height(pasteAreaH), s.Padding(12), ui.LivePose(ui.AnimatedPose{X: shake}))
		a.roundedBox(box, raised, func() ringKind {
			if a.state.PairError.Get() != "" {
				return ringDanger
			}
			return ringNone
		}, inputRadius).Children(func() {
			area := ui.TextAreaBase(a.state.PairText).Autocorrect(false).Placeholder(pairPrefix + "…")
			area.Label("配對碼")
			area.Style(s.Width(s.Fill), s.Height(s.Fill), s.FontSize(13), s.Font(monoFont), s.Background(s.Transparent))
		})
		ui.Text(func() string {
			if msg := a.state.PairError.Get(); msg != "" {
				return msg
			}
			return "配對後會清空剪貼簿，配對碼不會留在 iPhone 上。"
		}).Style(s.MinHeight(pasteMessage), s.FontSize(13), s.TextColor(a.color(func(r roles) s.Color {
			if a.state.PairError.Get() != "" {
				return r.Danger
			}
			return r.TextMuted
		})))
	}, footer: func() {
		a.pillOf("配對並清空剪貼簿", pillPrimary, false, a.syncView.pairing.Get, submit).Style(s.Width(s.Fill), s.Grow(0), s.Basis(s.Auto))
	}})
}

func (a *app) divergencePage() {
	view := ui.NewMemo(a.state.Divergence)
	a.pushPage("divergence-page", "版本分歧", a.state.CloseDivergence, nil, func() {
		themeScroll("divergence-scroll", func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(16), s.Padding(16, pageX, 0)).Children(func() {
				ui.Text(func() string {
					if view.Get().First {
						return "這台 iPhone 已經有帳，雲端也有帳本快照。不會自動覆蓋，請選一邊："
					}
					return "雲端有別台裝置上傳的新版本，這台 iPhone 也有還沒上傳的變更。不會自動合併，請選一邊："
				}).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
				side := func(key, title string, seq, detail, note func() string) {
					a.card(key, func() {
						ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(6)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
								ui.Text(title).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(17), s.FontWeight(s.Semibold))
								a.tag(seq, textColor)
							})
							ui.Text(detail).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
							ui.Text(note).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
						})
					})
				}
				side("remote", "雲端最新版本", func() string { return view.Get().Remote }, func() string { return view.Get().RemoteDetail },
					func() string { return "選這邊時，本機舊檔會先備份，再換成雲端的版本。" })
				side("local", "這台 iPhone 的版本", func() string { return view.Get().Local }, func() string { return view.Get().LocalDetail },
					func() string {
						return "選這邊時，本機帳本會上傳成 " + view.Get().Next + "，雲端原本的版本留在歷史快照。"
					})
			})
		})
		ui.Column().Key("divergence-actions").Style(s.Width(s.Fill), s.Gap(8), s.Padding(bottomPad(8, 0)), s.NoShrink(true)).Children(func() {
			busy := a.syncView.resolving.Get
			a.pillOf("改用雲端版本", pillPrimary, false, busy, func() { a.resolve(ksync.ResolveUseRemote) }).Style(s.Width(s.Fill), s.Grow(0), s.Basis(s.Auto))
			a.pillOf("以本機版本強制上傳", pillPage, false, busy, func() { a.resolve(ksync.ResolveForcePushLocal) }).Style(s.Width(s.Fill), s.Grow(0), s.Basis(s.Auto))
		})
	})
}

func (a *app) snapshotsPage() {
	list := a.state.Snapshots
	a.pushPage("snapshots-page", "歷史快照", a.state.CloseSnapshots, nil, func() {
		themeScroll("snapshots-scroll", func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(16), s.Padding(16, pageX, 0)).Children(func() {
				ui.Text("雲端保留最近 30 份和 30 天內的快照。還原前會驗證完整性和資料格式。").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Padding(0, 4))
				ui.DynamicOn(func() int {
					l := list.Get()
					switch {
					case l.Loading:
						return 0
					case l.Error != "":
						return 1
					case len(l.List) == 0:
						return 2
					}
					return 3
				}, func(stage int) {
					switch stage {
					case 0:
						a.snapshotSkeleton()
					case 1:
						ui.DynamicOn(func() string { return list.Get().Error }, func(msg string) {
							a.emptyState(emptyPage, warningIcon, "讀不到歷史快照", msg, &emptyAction{label: "重試", icon: refreshIcon, secondary: true,
								busy: func() bool { return list.Get().Loading }, do: a.loadSnapshots})
						})
					case 2:
						a.emptyState(emptyPage, historyIcon, "雲端還沒有快照", "記帳後會自動上傳第 1 份快照。", nil)
					default:
						a.snapshotList()
					}
				})
			})
		})
	})
}

func (a *app) snapshotSkeleton() {
	pulse := loadingPulse()
	a.card("snapshot-skeleton", func() {
		for i := range skeletonRows {
			ui.Row().Key(fmt.Sprint("skeleton-", i)).Style(s.Width(s.Fill), s.Height(listRow), s.Padding(0, 16), s.Gap(12), s.Align(s.Center), ui.LiveOpacity(pulse.Get)).Children(func() {
				a.rounded(ui.Row().Style(s.Width(24), s.Height(24)), raised, circle)
				ui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
					a.rounded(ui.Row().Style(s.Width(96), s.Height(14)), raised, tagRadius)
					a.rounded(ui.Row().Style(s.Width(160), s.Height(10)), raised, tagRadius)
				})
			})
		}
	}).Label("載入中")
}

func (a *app) snapshotList() {
	rows := a.state.SnapshotRows
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		cardTitle("R2 加密快照，新的在前")
		a.card("snapshot-card", func() {
			ui.For(rows, func(r screen.SnapshotRow) string { return r.Title }, func(r screen.SnapshotRow) {
				value := ""
				if r.Current {
					value = "目前版本"
				}
				a.listRow(listItem{key: r.Title, title: r.Title, detail: r.Detail, value: value, icon: historyIcon, chevron: true,
					lineFn: lineUnlessLast(rows, func(x screen.SnapshotRow) string { return x.Title }, r.Title, iconLine),
					open:   func() { a.pickSnapshot(r.Seq) }})
			})
		})
	})
}

func (a *app) pickSnapshot(seq uint64) {
	for _, sum := range a.state.Snapshots.Peek().List {
		if sum.Seq == seq {
			a.state.PickSnapshot(sum)
			a.inspectSnapshot(a.state.Snapshot.Peek(), "")
			return
		}
	}
}

func (a *app) snapshotSheet(sh *screen.SnapshotSheet) {
	facts := sh.Facts
	closeSheet := func() {
		if !a.syncView.askRestore.Peek() {
			a.state.CloseSnapshot()
		}
	}
	a.bottomSheetOf(sheetSpec{title: sh.Title(), close: closeSheet, body: func() {
		a.rounded(ui.Column().Key("facts").Style(s.Width(s.Fill), s.Overflow(s.Clip)), raised, cardRadius).Children(func() {
			for i := range 3 {
				ui.Row().Key(fmt.Sprint("fact-", i)).Style(s.Width(s.Fill), s.Height(singleRow), s.Padding(0, 16), s.Align(s.Center), s.Gap(12), s.Position(s.Relative)).Children(func() {
					ui.Text(func() string { return facts()[i].Name }).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(17))
					ui.Text(func() string { return facts()[i].Value }).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					if i < 2 {
						hairline(16)
					}
				})
			}
		})
		note := func(text func() string, color func(roles) s.Color) {
			ui.Text(text).Style(s.FontSize(13), s.TextColor(a.color(color)))
		}
		ui.DynamicOn(sh.Stage.Get, func(stage screen.SnapshotStage) {
			switch stage {
			case screen.SnapshotLoading:
				note(func() string { return "正在讀取快照的摘要…" }, muted)
			case screen.SnapshotReady:
				note(func() string {
					return "還原前會驗證完整性並備份本機帳本；還原後會上傳成新的序號。"
				}, muted)
				note(sh.Error.Get, danger)
			case screen.SnapshotNeedsKey:
				note(func() string {
					return "這份快照用換鎖前的金鑰 " + sh.KeyID() + " 加密。貼上它的 kuramai-key:v1: 復原金鑰，只用來解開這一份，不會取代現在的金鑰。"
				}, muted)
				box := ui.Column().Key("key-box").Style(s.Width(s.Fill), s.Height(pasteAreaH), s.Padding(12))
				a.roundedBox(box, raised, func() ringKind {
					if sh.Error.Get() != "" {
						return ringDanger
					}
					return ringNone
				}, inputRadius).Children(func() {
					area := ui.TextAreaBase(sh.KeyText).Autocorrect(false).Placeholder(keyPrefix + "…")
					area.Label("復原金鑰")
					area.Style(s.Width(s.Fill), s.Height(s.Fill), s.FontSize(13), s.Font(monoFont), s.Background(s.Transparent))
				})
				ui.Text(sh.Error.Get).Style(s.MinHeight(pasteMessage), s.FontSize(13), s.TextColor(s.Palette.Danger))
			case screen.SnapshotTooNew:
				note(func() string {
					return "這份快照的資料格式比這版 APP 新。為了不寫壞帳本，不能還原。請先到 SideStore 更新 APP。"
				}, danger)
			default:
				note(sh.Error.Get, danger)
			}
		})
	}, footer: func() {
		ui.DynamicOn(sh.Stage.Get, func(stage screen.SnapshotStage) {
			full := []s.Attr{s.Width(s.Fill), s.Grow(0), s.Basis(s.Auto)}
			switch stage {
			case screen.SnapshotReady:
				a.pillOf("還原這份快照", pillPanel, true, sh.Busy.Get, func() { a.syncView.askRestore.Set(true) }).Style(full...)
			case screen.SnapshotNeedsKey:
				a.pillOf("驗證金鑰", pillPrimary, false, sh.Busy.Get, func() {
					if key, ok := sh.KeyToTry(); ok {
						a.inspectSnapshot(sh, key)
						return
					}
					a.platform.Haptic(HapticError)
				}).Style(full...)
			case screen.SnapshotTooNew:
				a.pillOf("前往 SideStore 更新", pillPrimary, false, nil, func() {
					if err := a.platform.OpenSideStore(); err != nil {
						a.showError("打不開 SideStore：" + err.Error())
					}
				}).Style(full...)
			case screen.SnapshotFailed:
				a.pillOf("重試", pillPanel, false, sh.Busy.Get, func() { a.inspectSnapshot(sh, sh.Key()) }).Style(full...)
			}
		})
	}})
	a.confirmDialog(a.syncView.askRestore, "還原"+strings.TrimPrefix(sh.Title(), "快照")+"？", "會先驗證完整性並備份本機帳本，再把這份快照上傳成新的序號。",
		"取消", "還原", func() { a.syncView.askRestore.Set(false) }, func() {
			a.syncView.askRestore.Set(false)
			a.restoreSnapshot(sh)
		})
}

func isNetwork(err error) bool {
	var network net.Error
	return errors.As(err, &network)
}

func (a *app) pairWith(creds ksync.Credentials) {
	if a.syncView.pairing.Peek() {
		return
	}
	a.syncView.pairing.Set(true)
	var err error
	a.runNetTask(&a.syncing, func(ctx context.Context, b *backend) {
		_, err = b.coord.Pair(ctx, creds)
	}, func() {
		a.syncView.pairing.Set(false)
		switch {
		case err == nil:
			a.state.ClosePairing()
			a.platform.Haptic(HapticSuccess)
			a.showToast("已完成配對")
			a.reload()
			a.syncNow()
		case errors.Is(err, ksync.ErrDiverged):
			a.state.ClosePairing()
			a.reload()
			a.state.OpenSync()
			a.state.OpenDivergence()
		case errors.Is(err, ksync.ErrAuthFailed):
			a.platform.Haptic(HapticError)
			a.state.PairError.Set("雲端拒絕這組憑證（403），請在電腦重新產生配對碼")
			a.reloadSync()
		case isNetwork(err):
			a.state.ClosePairing()
			a.showToast("已配對，連上網路後會同步")
			a.reloadSync()
		default:
			a.platform.Haptic(HapticError)
			a.state.PairError.Set("沒有配對成功：" + err.Error())
			a.reloadSync()
		}
	})
}

func (a *app) manualSync() {
	if a.state.Syncing() || a.backend() == nil {
		return
	}
	a.state.SetSyncing(true)
	a.syncWith(func(err error) {
		a.state.SetSyncing(false)
		switch {
		case err == nil:
			a.showToast("已完成同步")
		case errors.Is(err, ksync.ErrDiverged):
			a.state.OpenDivergence()
		case errors.Is(err, ksync.ErrAuthFailed):
			a.showError("憑證已失效，請重新配對")
		case isNetwork(err):
			a.showError("連不上雲端，請確認網路後再試")
		}
	})
}

func (a *app) resolve(choice ksync.Resolution) {
	if a.syncView.resolving.Peek() {
		return
	}
	a.syncView.resolving.Set(true)
	next := a.state.Divergence().Next
	var err error
	a.runNetTask(&a.syncing, func(ctx context.Context, b *backend) {
		err = b.coord.ResolveDivergence(ctx, choice)
	}, func() {
		a.syncView.resolving.Set(false)
		if err != nil {
			a.platform.Haptic(HapticError)
			a.showError("沒有完成：" + err.Error())
			a.reloadSync()
			return
		}
		a.state.CloseDivergence()
		a.platform.Haptic(HapticSuccess)
		if choice == ksync.ResolveUseRemote {
			a.showToast("已改用雲端版本，本機舊檔已備份")
		} else {
			a.showToast("已把本機版本上傳成 " + next)
		}
		a.reload()
		a.syncNow()
	})
}

func (a *app) loadSnapshots() {
	a.state.SetSnapshots(nil, true, nil)
	var list []ksync.SnapshotSummary
	var err error
	a.runNetTask(&a.syncing, func(ctx context.Context, b *backend) {
		list, err = b.coord.ListSnapshots(ctx)
	}, func() {
		a.state.SetSnapshots(list, false, err)
		if err != nil {
			a.reloadSync()
		}
	})
}

func (a *app) inspectSnapshot(sh *screen.SnapshotSheet, key string) {
	if sh == nil || sh.Busy.Peek() {
		return
	}
	sh.Busy.Set(true)
	var p ksync.SnapshotPreview
	var err error
	a.runNetTask(&a.syncing, func(ctx context.Context, b *backend) {
		p, err = b.coord.InspectSnapshot(ctx, sh.Summary.Seq, key)
	}, func() {
		sh.Busy.Set(false)
		sh.Inspected(key, p, err)
		if errors.Is(err, ksync.ErrAuthFailed) {
			a.reloadSync()
		}
	})
}

func (a *app) restoreSnapshot(sh *screen.SnapshotSheet) {
	if sh.Busy.Peek() {
		return
	}
	sh.Busy.Set(true)
	var err error
	a.stopPush()
	a.runNetTask(&a.syncing, func(ctx context.Context, b *backend) {
		err = b.coord.RestoreSnapshot(ctx, sh.Summary.Seq, sh.Key())
	}, func() {
		sh.Busy.Set(false)
		if err != nil {
			a.platform.Haptic(HapticError)
			sh.Error.Set("沒有還原：" + err.Error())
			a.reloadSync()
			return
		}
		a.state.CloseSnapshots()
		a.platform.Haptic(HapticSuccess)
		a.showToast("已還原" + strings.TrimPrefix(sh.Title(), "快照"))
		a.reload()
	})
}

func (a *app) unpair() {
	a.stopPush()
	var err error
	a.runDBTask(&a.syncing, func(_ context.Context, b *backend) {
		err = b.coord.Unpair()
	}, func() {
		if err != nil {
			a.showError("沒有解除配對：" + err.Error())
		} else {
			a.state.CloseSnapshots()
			a.state.CloseDivergence()
			a.showToast("已解除配對，本機帳本保留著")
		}
		a.reloadSync()
	})
}
