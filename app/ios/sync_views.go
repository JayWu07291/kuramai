package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"strings"

	"github.com/JayWu07291/kuramai/screen"
	ksync "github.com/JayWu07291/kuramai/sync"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	tagHeight    = 28
	pillHeight   = 50
	envTagW      = 52
	sheetTagW    = 88
	seqTagW      = 112
	statusTagW   = 88
	statusIcon   = 44
	pasteAreaH   = 112
	alertDot     = 8
	skeletonRows = 4
)

type listStage int

const (
	listLoading listStage = iota
	listFailed
	listEmpty
	listReady
)

type syncViewUI struct {
	pairing    *ui.Signal[bool]
	resolving  *ui.Signal[bool]
	askUnpair  *ui.Signal[bool]
	askRestore *ui.Signal[bool]
	listGen    int
}

func newSyncViewUI() syncViewUI {
	return syncViewUI{pairing: ui.NewSignal(false), resolving: ui.NewSignal(false), askUnpair: ui.NewSignal(false), askRestore: ui.NewSignal(false)}
}

func (a *app) tag(width float32, text func() string, color func(roles) s.Color) {
	a.rounded(ui.Row().Key("tag").Style(s.Width(width), s.Height(tagHeight), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)), raised, tagRadius).Children(func() {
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
			switch {
			case a.state.SyncAlert() != screen.AlertNone:
				return r.Danger
			case a.state.Syncing() || a.state.SyncState.Sync.Get().Pending > 0:
				return r.Accent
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
		if a.about.channel != "prod" {
			a.tag(envTagW, func() string { return "測試" }, textColor)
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
				return offlineIcon
			}).Style(s.FontSize(18), s.TextColor(color))
			ui.Text(func() string { return banner.Get().Text }).Style(s.FontSize(13), s.TextColor(color))
			ui.Show(alert, func() {
				ui.Row().Key("banner-action").Style(s.Height(tapTarget), s.Padding(0, 8), s.Align(s.Center), s.Pressed(s.Opacity(0.6))).
					Role(ui.RoleButton).Label(func() string { return banner.Get().Action }).Focusable().OnClick(a.answerSyncAlert).Children(func() {
					ui.Text(func() string { return banner.Get().Action }).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(a.color(accent)))
				})
			})
		})
	})
}

type alertAnswer struct {
	label string
	icon  *ui.SVG
	act   func()
}

func (a *app) alertAnswer(alert screen.SyncAlert) alertAnswer {
	label := alert.Text().Button
	switch alert {
	case screen.AlertAuth:
		return alertAnswer{label, qrIcon, func() { a.state.OpenSync(); a.state.OpenPairing(screen.PairCamera) }}
	case screen.AlertDiverged:
		return alertAnswer{label, warningIcon, func() { a.state.OpenSync(); a.state.OpenDivergence() }}
	case screen.AlertUpdate:
		return alertAnswer{a.updateOutlet().buttonTitle, downIcon, a.openUpdateOutlet}
	case screen.AlertUnknown:
		return alertAnswer{label, refreshIcon, a.retrySyncState}
	}
	return alertAnswer{act: func() {}}
}

func (a *app) answerSyncAlert() { a.alertAnswer(a.state.SyncAlert()).act() }

func (a *app) widePill(label string, icon *ui.SVG, kind pillKind, danger bool, off func() bool, act func()) ui.Element {
	el := a.pillOf(label, kind, danger, off, act).Style(s.Width(s.Fill), s.Grow(0), s.Basis(s.Auto), s.Gap(8))
	if off == nil {
		off = func() bool { return false }
	}
	el.Children(func() {
		ui.Icon(icon).Key("icon").Style(s.FontSize(20), s.Order(-1), s.TextColor(a.color(func(r roles) s.Color {
			switch {
			case kind == pillPrimary && off():
				return r.PrimaryDisabledText
			case kind == pillPrimary:
				return r.AccentText
			case danger:
				return r.Danger
			}
			return r.Text
		})))
	})
	return el
}

func (a *app) envRow(line bool) {
	ui.Row().Key("env").Style(s.Width(s.Fill), s.Height(singleRow), s.Padding(0, 16), s.Align(s.Center), s.Gap(12), s.Position(s.Relative)).Children(func() {
		ui.Text("目前環境").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(17))
		a.tag(envTagW, func() string { return screen.EnvName(a.about.channel) }, textColor)
		if line {
			hairline(16)
		}
	})
}

func (a *app) codeBox(key, label, placeholder string, text *ui.Signal[string], bad func() bool, shake *ui.Animated) {
	focused := ui.NewSignal(false)
	box := ui.Column().Key(key).Style(s.Width(s.Fill), s.Height(pasteAreaH), s.Padding(12), ui.LivePose(ui.AnimatedPose{X: shake}))
	a.roundedBox(box, raised, func() ringKind {
		switch {
		case bad():
			return ringDanger
		case focused.Get():
			return ringAccent
		}
		return ringNone
	}, inputRadius).Children(func() {
		area := ui.TextAreaBase(text).Autocorrect(false).Placeholder(placeholder)
		area.Label(label)
		area.Style(s.Width(s.Fill), s.Height(s.Fill), s.FontSize(13), s.Font(monoFont), s.Background(s.Transparent))
		area.OnFocus(func(on bool) { focused.Set(on) })
	})
}

func (a *app) syncPages() {
	ui.Show(a.state.SyncOpen, a.syncPage)
	ui.Show(a.state.DivergenceOpen, a.divergencePage)
	ui.Show(a.state.SnapshotsOpen, a.snapshotsPage)
	ui.Show(func() bool { return a.state.Pairing() == screen.PairCamera }, a.cameraPage)
	ui.Show(func() bool { return a.state.Pairing() == screen.PairPaste }, a.pasteSheet)
	ui.DynamicOn(a.state.SyncState.Snapshot.Get, func(sh *screen.SnapshotSheet) {
		if sh != nil {
			a.snapshotSheet(sh)
		}
	})
}

func (a *app) syncPage() {
	a.pushPage("sync-page", "同步與備份", a.state.CloseSync, nil, func() {
		ui.Box().Key("sync-body").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Position(s.Relative)).Children(func() {
			ui.DynamicOn(a.state.SyncUnpaired, func(unpaired bool) {
				ui.Column().Key(fmt.Sprint("unpaired-", unpaired)).Style(append(fillAttrs(), contentSwap()...)...).Children(func() {
					if unpaired {
						a.unpairedPage()
						return
					}
					a.syncedPage()
				})
			})
		})
	})
	a.confirmDialog(a.syncView.askUnpair, "解除雲端同步配對？", "只會清除 Keychain 裡的同步憑證和同步游標。本機帳本完整保留，可以繼續記帳。",
		"取消", "解除配對", func() { a.syncView.askUnpair.Set(false) }, func() {
			a.syncView.askUnpair.Set(false)
			a.unpair()
		})
}

func fillAttrs() []s.Attr {
	return []s.Attr{s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0)}
}

func contentSwap() []s.Attr {
	return []s.Attr{ui.Animate(enterExit("empty-enter", "empty-exit", ui.Transition{Opacity: true, Pose: true, AfterExits: true})),
		s.Enter(s.Opacity(0), s.Y(6)), s.Exit(s.Opacity(0))}
}

func swapSlot[T comparable](key string, value func() T, body func(T)) {
	ui.Box().Key(key).Style(s.Width(s.Fill), s.Height(pillHeight), s.Position(s.Relative), s.NoShrink(true)).Children(func() {
		ui.DynamicOn(value, func(v T) {
			ui.Row().Key(fmt.Sprint(key, "-", v)).Style(append(fillAttrs(),
				ui.Animate(enterExit("selection", "selection", ui.Transition{Opacity: true, AfterExits: true})),
				s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)))...).Children(func() { body(v) })
		})
	})
}

func (a *app) envCard() {
	a.card("env-card", func() { a.envRow(false) })
}

func (a *app) unpairedPage() {
	unknown := func() bool { return a.state.SyncAlert() == screen.AlertUnknown }
	ui.Column().Key("unpaired").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Box().Key("unpaired-body").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Position(s.Relative)).Children(func() {
			ui.DynamicOn(unknown, func(unknown bool) {
				ui.Column().Key(fmt.Sprint("unpaired-unknown-", unknown)).Style(append(fillAttrs(), contentSwap()...)...).Children(func() {
					themeScroll("unpaired-scroll", func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(16), s.Padding(16, pageX, 0)).Children(func() {
							a.emptyState(emptyPage, cloudIcon, "尚未配對雲端同步", "帳本存在這台 iPhone，本機帳本不受影響。配對後會加密備份到 R2，並和電腦同步。", nil)
							if unknown {
								a.statusCard()
								return
							}
							a.envCard()
						})
					})
				})
			})
		})
		ui.Column().Key("pair-actions").Style(s.Width(s.Fill), s.Gap(8), s.Padding(bottomPad(8, 0)), s.NoShrink(true)).Children(func() {
			swapSlot("pair-main", unknown, func(unknown bool) {
				if unknown {
					a.answerPill(screen.AlertUnknown)
					return
				}
				a.widePill("掃描 QR code 配對", qrIcon, pillPrimary, false, nil, func() { a.state.OpenPairing(screen.PairCamera) })
			})
			a.widePill("從剪貼簿貼上配對碼", pasteIcon, pillPage, false, nil, a.openPaste)
		})
	})
}

func (a *app) syncBadge() (string, func(roles) s.Color) {
	st := a.state.SyncState.Sync.Get()
	if alert := a.state.SyncAlert(); alert != screen.AlertNone {
		return alert.Text().Badge, danger
	}
	switch {
	case a.state.Syncing():
		return "同步中…", accent
	case !a.state.Online():
		return "離線", textColor
	case st.Pending > 0:
		return fmt.Sprintf("%d 筆待上傳", st.Pending), accent
	case st.PendingUnknown:
		return "待上傳未知", textColor
	}
	return "已同步", textColor
}

func (a *app) syncDetail() string {
	switch alert := a.state.SyncAlert(); alert {
	case screen.AlertNone:
	case screen.AlertUpdate:
		return a.updateOutlet().cloudLedgerHint
	default:
		return alert.Text().Detail
	}
	return "最後同步：" + a.state.LastSync()
}

func (a *app) syncedSeq() string {
	key := a.state.SyncKey()
	if key == "" {
		return a.state.SyncedSeq()
	}
	return a.state.SyncedSeq() + "・金鑰 " + key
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
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text("Cloudflare R2 加密同步").Style(s.FontSize(17), s.FontWeight(s.Semibold))
				ui.Text(a.syncDetail).Style(s.FontSize(13), s.TextColor(a.color(func(r roles) s.Color {
					if alerted() {
						return r.Danger
					}
					return r.TextMuted
				})))
			})
			a.tag(statusTagW, func() string { text, _ := a.syncBadge(); return text }, func(r roles) s.Color { _, c := a.syncBadge(); return c(r) })
			hairline(16)
		})
		row := func(key, title string, value func() string, color func(roles) s.Color, font string, line func() float32) {
			ui.Row().Key(key).Style(s.Width(s.Fill), s.Height(singleRow), s.Padding(0, 16), s.Align(s.Center), s.Gap(12), s.Position(s.Relative)).Children(func() {
				ui.Text(title).Style(s.NoShrink(true), s.FontSize(17))
				attrs := []s.Attr{s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.End), s.FontSize(13), s.SingleLine(true), s.TextColor(a.color(color))}
				if font != "" {
					attrs = append(attrs, s.Font(font))
				}
				ui.Text(value).Style(attrs...)
				hairlineOf(line)
			})
		}
		a.envRow(true)
		pending := func() bool { return a.state.PendingUploads() != "" }
		row("seq", "已同步序號", a.syncedSeq, muted, monoFont, func() float32 {
			if pending() {
				return 16
			}
			return 0
		})
		ui.Show(pending, func() {
			row("pending", "待上傳變更", a.state.PendingUploads, func(r roles) s.Color {
				if st := a.state.SyncState.Sync.Get(); st.Unknown() || st.PendingUnknown {
					return r.TextMuted
				}
				return r.Accent
			}, "", func() float32 { return 0 })
		})
	})
}

func (a *app) syncPill(label string, act func()) {
	spin := spinWhile(a.state.Syncing)
	a.pillOf(label, pillPrimary, false, nil, act).Style(s.Width(s.Fill), s.Grow(0), s.Basis(s.Auto), s.Gap(8)).Children(func() {
		ui.Icon(refreshIcon).Key("icon").Style(s.FontSize(20), s.Order(-1), s.Rotate(spin), s.TextColor(a.color(func(r roles) s.Color { return r.AccentText })))
	})
}

func (a *app) answerPill(alert screen.SyncAlert) {
	answer := a.alertAnswer(alert)
	if alert == screen.AlertUnknown {
		a.syncPill(answer.label, answer.act)
		return
	}
	a.widePill(answer.label, answer.icon, pillPrimary, false, nil, answer.act)
}

func (a *app) mainAction() {
	swapSlot("main-action", a.state.SyncAlert, func(alert screen.SyncAlert) {
		if alert != screen.AlertNone {
			a.answerPill(alert)
			return
		}
		swapSlot("sync-now", a.state.Syncing, func(busy bool) {
			label := "立即同步"
			if busy {
				label = "同步中…"
			}
			a.syncPill(label, a.manualSync)
		})
	})
}

func (a *app) syncedPage() {
	themeScroll("synced-scroll", func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(16), s.Padding(16, pageX, 0)).Children(func() {
			ui.Show(func() bool { return !a.state.Online() && a.state.SyncAlert() != screen.AlertUnknown }, func() {
				ui.Row().Key("offline-note").Style(s.Width(s.Fill), s.Justify(s.Center), s.Align(s.Center), s.Gap(4)).Role(ui.RoleStatus).Children(func() {
					ui.Icon(offlineIcon).Style(s.FontSize(18), s.TextColor(s.Palette.TextMuted))
					ui.Text("沒有網路・新記的帳會在連上網路後自動上傳").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				})
			})
			a.statusCard()
			a.mainAction()
			ui.Show(func() bool { return a.state.SyncState.Sync.Get().Paired() }, func() {
				ui.Column().Key("paired-actions").Style(append([]s.Attr{s.Width(s.Fill), s.Gap(16)}, contentSwap()...)...).Children(func() {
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
			ui.Column().Style(s.Width(s.Fill), s.Height(floatOffset), s.NoShrink(true))
		})
	})
}

func (a *app) openSnapshots() {
	if !a.state.Online() {
		a.platform.Haptic(HapticError)
		a.showError("沒有網路，連上網路後才能看歷史快照")
		return
	}
	a.state.SetSnapshots(nil, true, nil)
	a.state.OpenSnapshots()
	a.loadSnapshots()
}

func (a *app) retrySnapshots() {
	a.state.RetrySnapshots()
	a.loadSnapshots()
}

func (a *app) openPaste() {
	text := a.platform.ClipboardRead()
	if screen.IsPairCode(text) {
		a.platform.ClipboardClear()
	} else {
		text = ""
	}
	a.state.OpenPairing(screen.PairPaste)
	a.state.SyncState.PairText.Set(strings.TrimSpace(text))
}

const scanFrame = 220

func (a *app) cameraPage() {
	safe := ui.Current().SafeArea()
	pull := ui.NewSignal(ui.Point{})
	follow := ui.NewAnimated(0, ui.Animation{})
	ui.Watch(pull.Get, func(p, _ ui.Point) { follow.Jump(p.X) })
	ui.Overlay(func() {
		ui.Column().Key("pair-camera").Style(
			s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
			s.Background(s.Palette.Background),
			s.Padding(func() s.Edges { return s.Pad(safe.Get().Top, 0, 0, 0) }),
			ui.LivePose(ui.AnimatedPose{X: follow}),
			ui.Animate(enterExit("slide-in", "slide-out", ui.Transition{Pose: true})),
			s.Enter(s.TranslatePercent(100, 0)), s.Exit(s.TranslatePercent(100, 0)),
		).Role(ui.RoleDialog).Label("掃描 QR code").Modal().OverlayShortcut(0, ui.KeyEscape, a.state.ClosePairing).Children(func() {
			ui.Row().Key("camera-bar").Style(s.Width(s.Fill), s.Height(topBarHeight), s.Align(s.Center), s.Padding(0, 4), s.NoShrink(true)).Children(func() {
				ui.Row().Style(s.Width(pageBarSide), s.Height(tapTarget), s.Align(s.Center)).Children(func() {
					a.bareIcon("關閉", closeIcon, 24, nil, a.state.ClosePairing)
				})
				ui.Text("掃描 QR code").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.Center), s.FontSize(17), s.FontWeight(s.Semibold))
				ui.Row().Style(s.Width(pageBarSide), s.Height(tapTarget))
			})
			ui.Column().Key("viewfinder").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(16, pageX),
				s.Justify(s.Center), s.Align(s.Center), s.Gap(16)).Children(func() {
				render, closer, err := a.platform.OpenCameraScanner(a.win, a.scanned)
				if err != nil {
					a.emptyState(emptyPage, warningIcon, "打不開相機", "請到 iPhone 的「設定」允許 Kuramai 使用相機，或改用剪貼簿貼上配對碼。", nil)
					return
				}
				ui.OnCleanup(func() { _ = closer.Close() })
				a.rounded(ui.Box().Key("preview").Style(s.Width(scanFrame), s.Height(scanFrame), s.Overflow(s.Clip), s.NoShrink(true)), raised, cardRadius).Children(render)
				ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.Text("對準電腦終端機上的 QR code").Style(s.FontSize(15), s.TextAlign(s.Center))
					ui.Text("目前環境："+screen.EnvName(a.about.channel)+"，別的環境的配對碼會被拒絕").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
					ui.Text(a.state.SyncState.PairError).Style(s.MinHeight(pasteMessage), s.FontSize(13), s.TextColor(s.Palette.Danger), s.TextAlign(s.Center))
				})
			})
			ui.Column().Key("camera-actions").Style(s.Width(s.Fill), s.Padding(bottomPad(8, 0)), s.NoShrink(true)).Children(func() {
				a.widePill("改用剪貼簿貼上", pasteIcon, pillPage, false, nil, a.openPaste)
			})
		})
	})
	a.edgeOverlay(pull, a.state.ClosePairing, nil)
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
		code := a.state.ReadPairCode(a.state.SyncState.PairText.Peek(), a.platform.ClipboardRead(), a.about.channel)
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
	ui.Watch(a.state.SyncState.PairText.Get, func(_, _ string) { a.state.SyncState.PairError.Set("") })
	closeSheet := func() {
		if screen.IsPairCode(a.platform.ClipboardRead()) {
			a.platform.ClipboardClear()
		}
		a.state.ClosePairing()
	}
	a.bottomSheetOf(sheetSpec{title: "從剪貼簿貼上配對碼", close: closeSheet, body: func() {
		a.codeBox("pair-box", "配對碼", ksync.PairPrefix+"…", a.state.SyncState.PairText, func() bool { return a.state.SyncState.PairError.Get() != "" }, shake)
		ui.Text(func() string {
			if msg := a.state.SyncState.PairError.Get(); msg != "" {
				return msg
			}
			return "配對後會清空剪貼簿，配對碼不會留在 iPhone 上。"
		}).Style(s.MinHeight(pasteMessage), s.FontSize(13), s.TextColor(a.color(func(r roles) s.Color {
			if a.state.SyncState.PairError.Get() != "" {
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
	title := func() string {
		if view.Get().First {
			return "首次配對版本選擇"
		}
		return "版本分歧"
	}
	a.pushPageOf("divergence-page", title, a.state.CloseDivergence, nil, func() {
		themeScroll("divergence-scroll", func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(16), s.Padding(16, pageX, 0)).Children(func() {
				ui.Text(func() string {
					if view.Get().First {
						return "這台 iPhone 已經有帳，雲端也有帳本快照。不會自動覆蓋，請選一邊："
					}
					return "雲端有別台裝置上傳的新版本，這台 iPhone 也有還沒上傳的變更。不會自動合併，請選一邊："
				}).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
				side := func(key, title string, seq, detail, note func() string, seqColor func(roles) s.Color) {
					a.card(key, func() {
						ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
								ui.Text(title).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(17), s.FontWeight(s.Semibold))
								a.tag(seqTagW, seq, seqColor)
							})
							ui.Text(detail).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
							ui.Text(note).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
						})
					})
				}
				side("remote", "雲端最新版本", func() string { return view.Get().Remote }, func() string { return view.Get().RemoteDetail },
					func() string { return "選這邊時，本機舊檔會先備份，再換成雲端的版本。" }, accent)
				side("local", "這台 iPhone 的版本", func() string { return view.Get().Local }, func() string { return view.Get().LocalDetail },
					func() string {
						return "選這邊時，本機帳本會上傳成 " + view.Get().Next + "，雲端原本的版本留在歷史快照。"
					}, textColor)
				ui.Show(a.state.NeedsUpdate, func() {
					ui.Column().Key("needs-update").Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						ui.Text("雲端版本要用新版 APP 開啟，這台 iPhone 不能改用它。").Style(s.FontSize(13), s.TextColor(s.Palette.Danger))
						a.widePill(a.updateOutlet().buttonTitle, downIcon, pillPage, false, nil, a.openUpdateOutlet)
					})
				})
			})
		})
		ui.Column().Key("divergence-actions").Style(s.Width(s.Fill), s.Gap(8), s.Padding(bottomPad(8, 0)), s.NoShrink(true)).Children(func() {
			busy := a.syncView.resolving.Get
			a.widePill("改用雲端版本", sellIcon, pillPrimary, false, busy, func() { a.resolve(ksync.ResolveUseRemote) })
			a.widePill("以本機版本強制上傳", buyIcon, pillPage, false, busy, func() { a.resolve(ksync.ResolveForcePushLocal) })
		})
	})
}

func (a *app) snapshotsPage() {
	list := a.state.SyncState.Snapshots
	a.pushPage("snapshots-page", "歷史快照", a.state.CloseSnapshots, nil, func() {
		themeScroll("snapshots-scroll", func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(16), s.Padding(16, pageX, 0)).Children(func() {
				ui.Text("雲端保留最近 30 份和 30 天內的快照。還原前會驗證完整性和資料格式。").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Padding(0, 4))
				ui.DynamicOn(func() listStage {
					l := list.Get()
					switch {
					case l.Error != "":
						return listFailed
					case l.Loading:
						return listLoading
					case len(l.List) == 0:
						return listEmpty
					}
					return listReady
				}, func(stage listStage) {
					switch stage {
					case listLoading:
						a.snapshotSkeleton()
					case listFailed:
						ui.DynamicOn(func() string { return list.Get().Error }, func(msg string) {
							a.emptyState(emptyPage, warningIcon, "讀不到歷史快照", msg, &emptyAction{label: "重試", icon: refreshIcon, secondary: true,
								busy: func() bool { return list.Get().Loading }, do: a.retrySnapshots})
						})
					case listEmpty:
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
				ui.Column().Style(s.Grow(1), s.Gap(8)).Children(func() {
					a.rounded(ui.Row().Style(s.Width(96), s.Height(14)), raised, tagRadius)
					a.rounded(ui.Row().Style(s.Width(160), s.Height(10)), raised, tagRadius)
				})
			})
		}
	}).Label("載入中").Style(ui.Animate(enterExit("empty-enter", "empty-exit", ui.Transition{Opacity: true})), s.Exit(s.Opacity(0)))
}

func (a *app) snapshotList() {
	rows := a.state.SnapshotRows
	last := ui.NewMemo(func() string {
		if all := rows(); len(all) > 0 {
			return all[len(all)-1].Title
		}
		return ""
	})
	ui.Column().Key("snapshot-list").Style(append([]s.Attr{s.Width(s.Fill), s.Gap(8)}, contentSwap()...)...).Children(func() {
		cardTitle("R2 加密快照，新的在前")
		a.card("snapshot-card", func() {
			ui.For(rows, func(r screen.SnapshotRow) string { return r.Title }, func(r screen.SnapshotRow) {
				current := func() string {
					if a.state.SyncState.Sync.Get().State.SyncedSeq == r.Seq {
						return "目前版本"
					}
					return ""
				}
				a.listRow(listItem{key: r.Title, title: r.Title, detail: r.Detail, valueFn: current, icon: historyIcon, chevron: true,
					lineFn: func() float32 {
						if last.Get() == r.Title {
							return 0
						}
						return iconLine
					},
					open: func() { a.pickSnapshot(r.Seq) }})
			})
		})
	})
}

func (a *app) pickSnapshot(seq uint64) {
	for _, sum := range a.state.SyncState.Snapshots.Peek().List {
		if sum.Seq == seq {
			a.state.PickSnapshot(sum)
			a.inspectSnapshot(a.state.SyncState.Snapshot.Peek(), "")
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
	keyShake := ui.NewAnimated(0, ui.Animation{})
	status := func() (string, func(roles) s.Color) {
		switch sh.Stage.Get() {
		case screen.SnapshotReady:
			return "可還原", accent
		case screen.SnapshotNeedsKey:
			return "需舊金鑰", accent
		case screen.SnapshotTooNew:
			return "版本過高", danger
		case screen.SnapshotFailed:
			return "讀不到", danger
		}
		return "讀取中", textColor
	}
	trailing := func() {
		a.tag(sheetTagW, func() string { t, _ := status(); return t }, func(r roles) s.Color { _, c := status(); return c(r) })
	}
	a.bottomSheetOf(sheetSpec{title: sh.Title(), close: closeSheet, trailing: trailing, body: func() {
		a.rounded(ui.Column().Key("facts").Style(s.Width(s.Fill), s.Overflow(s.Clip)), raised, cardRadius).Children(func() {
			for i := range 3 {
				ui.Row().Key(fmt.Sprint("fact-", i)).Style(s.Width(s.Fill), s.Height(singleRow), s.Padding(0, 16), s.Align(s.Center), s.Gap(12), s.Position(s.Relative)).Children(func() {
					ui.Text(func() string { return facts()[i].Name }).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(17))
					ui.Text(func() string { return facts()[i].Value }).Style(s.FontSize(13), s.NoShrink(true))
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
					return "這份快照用換鎖前的金鑰 " + sh.KeyID() + " 加密。貼上它的 " + ksync.RecoveryKeyPrefix + " 復原金鑰，只用來解開這一份，不會取代現在的金鑰。"
				}, muted)
				a.codeBox("key-box", "復原金鑰", ksync.RecoveryKeyPrefix+"…", sh.KeyText, func() bool { return sh.Error.Get() != "" }, keyShake)
				ui.Text(sh.Error.Get).Style(s.MinHeight(pasteMessage), s.FontSize(13), s.TextColor(s.Palette.Danger))
			case screen.SnapshotTooNew:
				note(func() string {
					return a.updateOutlet().snapshotTooNewHint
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
					refuse(keyShake)
				}).Style(full...)
			case screen.SnapshotTooNew:
				a.pillOf(a.updateOutlet().buttonTitle, pillPrimary, false, nil, a.openUpdateOutlet).Style(full...)
			case screen.SnapshotFailed:
				a.pillOf("重試", pillPanel, false, sh.Busy.Get, func() { a.inspectSnapshot(sh, sh.Key()) }).Style(full...)
			}
		})
	}})
	a.confirmDialog(a.syncView.askRestore, "還原"+" "+screen.SeqLabel(sh.Summary.Seq)+"？", "會先驗證完整性並備份本機帳本，再把這份快照上傳成新的序號。",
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
	a.runNetTask(&a.bg.syncing, func(ctx context.Context, b *backend) {
		err = b.upload.confirmAndUnblock(func() error {
			_, err := b.coord.Pair(ctx, creds)
			return err
		})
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
			a.state.SyncState.PairError.Set(screen.SyncErrorText(err) + "，請在電腦重新產生配對碼")
			a.reloadSync()
		case errors.Is(err, ksync.ErrUnsupportedUserVersion):
			a.state.ClosePairing()
			a.state.SetNeedsUpdate(true)
			a.reloadSync()
		case isNetwork(err):
			a.state.ClosePairing()
			a.showToast("已配對，連上網路後會同步")
			a.reloadSync()
		default:
			a.platform.Haptic(HapticError)
			a.state.SyncState.PairError.Set("沒有配對成功：" + screen.SyncErrorText(err))
			a.reloadSync()
		}
	})
}

func (a *app) manualSync() {
	if a.state.Syncing() || a.backend() == nil {
		return
	}
	if !a.state.Online() {
		a.platform.Haptic(HapticError)
		a.showError("沒有網路，連上網路後再同步")
		return
	}
	a.state.SetSyncing(true)
	a.syncAsked(a.state.SyncOpen(), func() { a.showToast("已完成同步") })
}

func (a *app) retrySyncState() {
	if a.state.Syncing() || a.run == nil || a.backend() == nil {
		return
	}
	a.state.SetSyncing(true)
	fromPage := a.state.SyncOpen()
	var r syncReading
	a.runTaskWithSkipHandler(a.run.doDB, &a.bg.syncing, func(ctx context.Context, b *backend) {
		r = b.readSync(ctx, &a.state)
	}, func() {
		a.showSync(r)
		if a.syncUnknown() {
			if a.state.SyncUnpaired() {
				a.syncAsked(fromPage, a.showSyncUnknown)
				return
			}
			a.state.SetSyncing(false)
			a.showSyncUnknown()
			return
		}
		done := "已讀到同步狀態"
		if a.state.Online() && a.state.SyncState.Sync.Peek().Paired() {
			done = "已完成同步"
		}
		a.syncAsked(fromPage, func() { a.showToast(done) })
	}, func() { a.state.SetSyncing(false) })
}

func (a *app) showSyncUnknown() { a.showError("讀不到同步狀態，暫時無法同步") }

func (a *app) syncAsked(fromPage bool, succeeded func()) {
	a.syncWith(func(err error) {
		a.state.SetSyncing(false)
		var upload *uploadError
		switch {
		case err == nil:
			succeeded()
		case errors.As(err, &upload) && upload.reported:
		case errors.Is(err, ksync.ErrDiverged):
			if fromPage && !a.state.SyncOpen() {
				return
			}
			a.state.OpenSync()
			a.state.OpenDivergence()
		case errors.Is(err, ksync.ErrAuthFailed):
			a.showError("憑證已失效，請重新配對")
		case errors.Is(err, ksync.ErrStateUnknown):
			a.showSyncUnknown()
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
	var err error
	var seq uint64
	a.runNetTask(&a.bg.syncing, func(ctx context.Context, b *backend) {
		settle := b.upload.confirmAndUnblock
		if choice == ksync.ResolveForcePushLocal {
			settle = b.upload.forceUpload
		}
		if err = settle(func() error {
			_, err := b.coord.ResolveDivergence(ctx, choice)
			return err
		}); err == nil {
			st, stateErr := b.coord.State()
			if stateErr != nil {
				log.Print(stateErr)
			}
			seq = st.SyncedSeq
		}
	}, func() {
		a.syncView.resolving.Set(false)
		if err != nil {
			a.platform.Haptic(HapticError)
			if errors.Is(err, ksync.ErrUnsupportedUserVersion) {
				a.state.SetNeedsUpdate(true)
			} else {
				a.showError("沒有完成：" + screen.SyncErrorText(err))
			}
			a.reloadSync()
			return
		}
		a.state.CloseDivergence()
		a.platform.Haptic(HapticSuccess)
		switch {
		case choice == ksync.ResolveUseRemote:
			a.showToast("已改用雲端版本，本機舊檔已備份")
		case seq == 0:
			a.showToast("已把本機版本上傳到雲端")
		default:
			a.showToast("已把本機版本上傳成 " + screen.SeqLabel(seq))
		}
		a.reload()
		a.syncNow()
	})
}

func (a *app) loadSnapshots() {
	a.syncView.listGen++
	gen := a.syncView.listGen
	var list []ksync.SnapshotSummary
	var err error
	a.runNetTask(&a.bg.syncing, func(ctx context.Context, b *backend) {
		list, err = b.coord.ListSnapshots(ctx)
	}, func() {
		if gen != a.syncView.listGen || !a.state.SnapshotsOpen() {
			return
		}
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
	a.runNetTask(&a.bg.syncing, func(ctx context.Context, b *backend) {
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
	a.runNetTask(&a.bg.syncing, func(ctx context.Context, b *backend) {
		err = b.upload.confirmAndUnblock(func() error {
			_, err := b.coord.RestoreSnapshot(ctx, sh.Summary.Seq, sh.Key())
			return err
		})
	}, func() {
		sh.Busy.Set(false)
		if err != nil {
			a.platform.Haptic(HapticError)
			sh.Error.Set("沒有還原：" + screen.SyncErrorText(err))
			a.reloadSync()
			a.wrote()
			return
		}
		a.state.CloseSnapshots()
		a.platform.Haptic(HapticSuccess)
		a.showToast("已還原" + " " + screen.SeqLabel(sh.Summary.Seq))
		a.reload()
	})
}

func (a *app) unpair() {
	a.stopPush()
	var err error
	a.runDBTask(&a.bg.syncing, func(_ context.Context, b *backend) {
		err = b.upload.confirmAndUnblock(b.coord.Unpair)
	}, func() {
		if err != nil {
			a.showError("沒有解除配對：" + screen.SyncErrorText(err))
		} else {
			a.state.CloseSnapshots()
			a.state.CloseDivergence()
			a.state.SetNeedsUpdate(false)
			a.showToast("已解除配對，本機帳本保留著")
		}
		a.reloadSync()
	})
}
