package main

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/JayWu07291/kuramai/app/ios/iosnative"
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	themeSectionGap   = 32
	themeGridGap      = 12
	themeGridRowExtra = 4
	themeCardFrom     = 0.96
	themeCardPressed  = 0.97
	themeCardW        = 179
	themeCardH        = 112
	themeCardSmallW   = 132
	themeCardSmallH   = 84
	themeCardRing     = 3
	themeCardInset    = 6
	themeCardRadius   = 22
)

func (a *app) saveThemesOnChange() {
	first := true
	ui.Effect(func() {
		th := a.state.ThemeState.Themes.Get()
		if first {
			first = false
			return
		}
		a.saveThemes(th)
	})
}

func (a *app) saveThemes(th screen.ThemeStore) {
	dir := a.dataDir
	var err error
	a.run.doDB(func(context.Context) { err = th.Save(dir) }, func() {
		if err != nil {
			a.showError("主題沒有存起來")
		}
	})
}

func (a *app) themeInUse() screen.Theme {
	c := ui.Current()
	return a.state.ThemeState.Themes.Get().Active(c.Theme().Dark)
}

func (a *app) themeRow() {
	inUse := a.themeInUse
	a.listRow(listItem{key: "theme", title: "主題", icon: paletteIcon, height: singleRow, chevron: true,
		valueFn: func() string { return inUse().Name },
		labelFn: func() string { return "主題，" + inUse().Name },
		open:    a.state.OpenThemes})
}

func themeKey(th screen.Theme) string {
	return th.ID + "\n" + th.Name + "\n" + screen.ExportThemeText(th)
}

func (a *app) themePages() {
	ui.Show(a.state.ThemesOpen, a.themesPage)
	ui.DynamicOn(a.state.ThemePicker, func(mode string) {
		if mode != "" {
			a.themePicker(mode)
		}
	})
	ui.Watch(a.state.ThemeState.ThemeDraft.Get, func(d, _ *screen.ThemeDraft) {
		if d == nil {
			a.themeEdit.discard.Set(false)
			a.themeEdit.remove.Set(false)
			a.themeEdit.paste.Set(false)
		}
	})
	ui.DynamicOn(a.state.ThemeState.ThemeDraft.Get, func(d *screen.ThemeDraft) {
		if d != nil {
			a.themeEditor(d)
		}
	})
}

var appearances = []struct {
	mode  screen.AppearanceMode
	label string
}{{screen.AppearanceSystem, "跟隨系統"}, {screen.AppearanceLight, "淺色"}, {screen.AppearanceDark, "深色"}}

func (a *app) themesPage() {
	a.pushPage("themes-page", "主題", a.state.CloseThemes, nil, func() {
		themeScroll("themes-scroll", func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(32), s.Padding(16, pageX, 0)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					cardTitle("外觀")
					var segs []segment
					for _, ap := range appearances {
						segs = append(segs, segment{key: string(ap.mode), label: ap.label,
							on:   func() bool { return a.state.ThemeState.Themes.Get().Appearance == ap.mode },
							pick: func() { a.state.SetAppearance(ap.mode) }})
					}
					a.segmented("外觀", thirdWidth, segs)
				})
				a.modeRow("淺色模式", false)
				a.modeRow("深色模式", true)
			})
		})
	})
}

func (a *app) modeRow(title string, dark bool) {
	active := func() screen.Theme { return a.state.ThemeState.Themes.Get().Active(dark) }
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		cardTitle(title)
		row := ui.Row().Key(title).Style(s.Width(s.Fill), s.Padding(12, 16, 12, 12), s.Gap(16), s.Align(s.Center), s.Pressed(s.Opacity(0.6))).
			Role(ui.RoleButton).Label(func() string { return title + "：" + active().Name }).Focusable().
			OnClick(func() { a.state.OpenThemePicker(dark) })
		a.rounded(row, surface, cardRadius).Children(func() {
			ui.DynamicOn(func() string { return themeKey(active()) }, func(string) {
				a.themeSample(a.state.ThemeState.Themes.Peek().Active(dark), true, nil)
			})
			ui.Text(func() string { return active().Name }).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(17), s.FontWeight(s.Medium), s.SingleLine(true))
			ui.Icon(nextIcon).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		})
	})
}

const pageEndSpace = 58

func themeScroll(key string, body func()) {
	ui.ScrollView().Scrollbars(false).Key(key).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		body()
		ui.Column().Style(s.Width(s.Fill), s.Height(pageEndSpace), s.NoShrink(true))
	})
}

func (a *app) themeSample(th screen.Theme, small bool, picked func() bool) {
	w, h, sampleText, iconBox, dot := float32(themeCardW), float32(themeCardH), float32(28), float32(28), float32(14)
	if small {
		w, h, sampleText, iconBox, dot = themeCardSmallW, themeCardSmallH, 22, 22, 11
	}
	ring := func() ringKind {
		if picked != nil && picked() {
			return ringAccent
		}
		return ringNone
	}
	c := func(k string) s.Color { return s.Hex(th.Colors[k]) }
	box := ui.Box().Style(s.Width(w), s.Height(h), s.NoShrink(true), s.Padding(themeCardInset))
	a.roundedBox(box, func(roles) s.Color { return s.Transparent }, ring, themeCardRadius, themeCardRing).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(12), s.Justify(s.SpaceBetween), s.Overflow(s.Clip),
			s.Background(c("background")), s.BorderWidth(1), s.BorderColor(c("border")), s.Radius(themeCardRadius-themeCardInset)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text("Aa").Style(s.FontSize(sampleText), s.FontWeight(s.Medium), s.TextColor(c("text")), s.LineHeight(1))
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.Row().Style(s.Width(iconBox), s.Height(iconBox), s.Radius(8), s.Background(c("surface")), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
						ui.Icon(listIcon).Style(s.FontSize(16), s.TextColor(c("text-muted")))
					})
					ui.Row().Style(s.Width(iconBox), s.Height(iconBox), s.Radius(circle), s.Background(c("accent")), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
						ui.Icon(addIcon).Style(s.FontSize(16), s.TextColor(c("accent-text")))
					})
				})
			})
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				for i, sw := range th.Swatches {
					attrs := []s.Attr{s.Width(dot), s.Height(dot), s.Radius(circle), s.Background(s.Hex(sw)), s.BorderWidth(1.5), s.BorderColor(c("background")), s.NoShrink(true)}
					if i > 0 {
						attrs = append(attrs, s.Margin(0, 0, 0, -float32(int(dot*0.28+0.5))))
					}
					ui.Row().Style(attrs...)
				}
			})
		})
	})
}

func (a *app) themePicker(mode string) {
	dark := mode == string(screen.AppearanceDark)
	title, add := "淺色主題", "新增淺色主題"
	if dark {
		title, add = "深色主題", "新增深色主題"
	}
	a.pushPage("theme-picker", title, a.state.CloseThemePicker, func() {
		a.bareIcon(add, addIcon, 24, nil, a.state.NewTheme)
	}, func() {
		themeScroll("theme-picker-scroll", func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(32), s.Padding(16, pageX, 0)).Children(func() {
				custom := func() []screen.Theme { return a.state.ThemeChoices(mode, screen.GroupCustom) }
				shown := map[string]bool{}
				for _, th := range ui.Untrack(custom) {
					shown[th.ID] = true
				}
				a.customThemes(custom, shown)
				for _, g := range []struct{ title, group string }{{"預設", "default"}, {"內建", "builtin"}} {
					a.themeSection(g.title, ui.Untrack(func() []screen.Theme { return a.state.ThemeChoices(mode, g.group) }))
				}
			})
		})
	})
}

func (a *app) customThemes(custom func() []screen.Theme, shown map[string]bool) {
	empty := func() bool { return len(custom()) == 0 }
	ui.Column().Key("section-自訂").Style(s.Width(s.Fill), s.Gap(8),
		s.When(empty, s.Of(s.Height(0), s.Overflow(s.Clip), s.Margin(0, 0, -themeSectionGap)))).Children(func() {
		ui.Show(func() bool { return !empty() }, func() { cardTitle("自訂") })
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(themeGridGap), s.Margin(0, 0, -themeGridRowExtra)).Children(func() {
			ids := ui.NewMemoFunc(func() []string {
				var out []string
				for _, th := range custom() {
					out = append(out, th.ID)
				}
				return out
			}, slices.Equal)
			ui.For(ids.Get, func(id string) string { return id }, func(id string) {
				last := screen.Theme{}
				current := func() screen.Theme {
					list := custom()
					if i := slices.IndexFunc(list, func(x screen.Theme) bool { return x.ID == id }); i >= 0 {
						last = list[i]
					}
					return last
				}
				el := ui.Column().Key(id)
				el.Children(func() {
					ui.DynamicOn(func() string { return themeKey(current()) }, func(string) { a.themeChoice(ui.Untrack(current)) })
				})
				if !shown[id] {
					el.Style(s.Enter(s.Opacity(0), s.Scale(themeCardFrom)))
				}
				el.Style(s.Margin(0, 0, themeGridRowExtra), s.Exit(s.Opacity(0), s.Scale(themeCardFrom)),
					ui.Animate(enterExit("card-in", "card-out", ui.Transition{Opacity: true, Pose: true})))
			})
		})
	})
}

func (a *app) themeSection(title string, list []screen.Theme) {
	ui.Column().Key("section-"+title).Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		cardTitle(title)
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(themeGridGap), s.Margin(0, 0, -themeGridRowExtra)).Children(func() {
			for _, th := range list {
				a.themeChoice(th).Style(s.Margin(0, 0, themeGridRowExtra))
			}
		})
	})
}

func (a *app) themeChoice(th screen.Theme) ui.Element {
	picked := func() bool { return a.state.ThemePicked(th.ID) }
	return ui.Column().Key(th.ID).Style(s.Width(themeCardW), s.Gap(8), s.Align(s.Center), s.Position(s.Relative)).Children(func() {
		card := ui.Box().Style(s.Pressed(s.Scale(themeCardPressed)), ui.Animate(&ui.Transition{Animation: motion("press").animation(), Pose: true})).Role(ui.RoleButton).
			Label(func() string {
				if picked() {
					return th.Name + "，使用中"
				}
				return th.Name
			}).Checked(picked).Focusable().OnClick(func() {
			if ui.Untrack(picked) {
				return
			}
			a.platform.Haptic(HapticSelection)
			a.state.PickTheme(th.ID)
		})
		card.Children(func() { a.themeSample(th, false, picked) })
		ui.Text(th.Name).Style(s.MaxWidth(s.Fill), s.FontSize(13), s.SingleLine(true), s.Dynamic(func() s.Attr {
			if picked() {
				return s.Of(s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			}
			return s.TextColor(s.Palette.TextMuted)
		}))
		if th.Group == screen.GroupCustom {
			ui.Show(picked, func() {
				ui.Row().Key("edit").Style(s.Position(s.Absolute), s.Right(-14), s.Top(-16), s.Width(tapTarget), s.Height(tapTarget),
					s.Justify(s.Center), s.Align(s.Center), s.Pressed(s.Opacity(0.6))).
					Role(ui.RoleButton).Label("編輯「" + th.Name + "」").Focusable().OnClick(func() { a.state.EditTheme(th.ID) }).Children(func() {
					a.roundedBox(ui.Row().Style(s.Width(30), s.Height(30), s.Justify(s.Center), s.Align(s.Center), s.BorderWidth(2),
						s.BorderColor(a.color(func(r roles) s.Color { return r.Background }))), raised, nil, circle).Children(func() {
						ui.Icon(pencilIcon).Style(s.FontSize(16))
					})
				})
			})
		}
	})
}

type themeEditUI struct {
	discard   *ui.Signal[bool]
	remove    *ui.Signal[bool]
	paste     *ui.Signal[bool]
	pasteText *ui.Signal[string]
}

func newThemeEditUI() themeEditUI {
	return themeEditUI{discard: ui.NewSignal(false), remove: ui.NewSignal(false), paste: ui.NewSignal(false), pasteText: ui.NewSignal("")}
}

const (
	hexFieldW      = 116
	hexFieldH      = 36
	hexFieldRadius = 10
	colorWell      = 30
)

func (a *app) themeEditor(d *screen.ThemeDraft) {
	c := ui.Current()
	back := func() {
		if ui.Untrack(d.Dirty) {
			a.themeEdit.discard.Set(true)
			return
		}
		a.state.CloseThemeDraft()
	}
	a.pushPageAsking("theme-editor", d.Title, back, d.Dirty, func() {
		a.checkButton("儲存並套用", func() bool { return !d.CanSave() }, func() {
			if a.state.SaveThemeDraft() {
				a.platform.Haptic(HapticSuccess)
			}
		})
	}, func() {
		themeScroll("theme-editor-scroll", func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(8, pageX, 0)).Children(func() {
				a.themePreview(d)
				ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Margin(24, 0, 0)).Children(func() {
					formLabel("名稱")
					a.field(d.Name, fieldSpec{label: "名稱"}).MaxLength(20).ReturnKey(ui.ReturnDone)
				})
				a.card("theme-text", func() {
					a.listRow(listItem{key: "paste", title: "貼上主題", icon: pasteIcon, height: formRow, line: iconLine, iconColor: a.color(func(r roles) s.Color { return r.Text }),
						open: func() {
							d.PasteError.Set("")
							a.themeEdit.pasteText.Set(a.platform.ClipboardRead())
							a.themeEdit.paste.Set(true)
						}})
					a.listRow(listItem{key: "copy", title: "複製主題", icon: copyIcon, height: formRow, iconColor: a.color(func(r roles) s.Color { return r.Text }),
						open: func() {
							a.platform.ClipboardWrite(d.Text())
							a.showToast("已複製主題")
						}})
				}).Style(s.Margin(16, 0, 0))
				warnings := ui.NewMemo(func() [20]string {
					w := d.Warnings()
					var out [20]string
					for i, k := range themeTextKeys {
						out[i] = w[k]
					}
					return out
				})
				warn := func(i int) func() string { return func() string { return warnings.Get()[i] } }
				ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Margin(40, 0, 0)).Children(func() {
					cardTitle("顏色")
					a.card("theme-colors", func() {
						for i, k := range screen.ThemeColorKeys {
							a.hexRow(d, k, screen.ThemeColorName(k), warn(i), i < len(screen.ThemeColorKeys)-1)
						}
					})
				})
				ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Margin(32, 0, 0)).Children(func() {
					cardTitle("子類別色票")
					a.card("theme-swatches", func() {
						for i := range 10 {
							n := len(screen.ThemeColorKeys) + i
							a.hexRow(d, themeTextKeys[n], "色票 "+strconv.Itoa(i+1), warn(n), i < 9)
						}
					})
				})
				if d.Editing() {
					ui.Row().Style(s.Width(s.Fill), s.Margin(32, 0, 0)).Children(func() {
						a.iconPill(a.pillOf("刪除主題", pillPage, true, nil, func() { a.themeEdit.remove.Set(true) }), deleteIcon, true)
					})
				}
			})
		})
	})
	ui.Show(a.themeEdit.paste.Get, func() { a.pastePage(d) })
	a.askDialog(a.themeEdit.discard, func() string { return "放棄修改？" }, "", "放棄", true, func() {
		a.themeEdit.discard.Set(false)
		a.state.CloseThemeDraft()
	})
	a.askDialog(a.themeEdit.remove, func() string { return "刪除「" + d.Label() + "」？" }, "", "刪除", true, func() {
		a.themeEdit.remove.Set(false)
		a.platform.Haptic(HapticWarning)
		id, name := d.ID, ui.Untrack(d.Label)
		a.state.CloseThemeDraft()
		c.After(motion("slide-out").duration, func() {
			a.state.DeleteTheme(id)
			a.showToast("已刪除「" + name + "」")
		})
	})
}

var themeTextKeys = screen.ThemeTextKeys()

func hexText(color string) string { return strings.ToUpper(strings.TrimPrefix(color, "#")) }

func hexDigits(v string) string {
	var b strings.Builder
	for _, c := range strings.ToUpper(v) {
		if (c >= '0' && c <= '9') || (c >= 'A' && c <= 'F') {
			b.WriteRune(c)
		}
	}
	out := b.String()
	return out[:min(len(out), 6)]
}

func (a *app) hexRow(d *screen.ThemeDraft, key, label string, warn func() string, line bool) {
	fieldLabel := label + "的色碼"
	if label[len(label)-1] >= '0' && label[len(label)-1] <= '9' {
		fieldLabel = label + " 的色碼"
	}
	color := func() string { return d.Color(key) }
	text := ui.NewSignal(hexText(ui.Untrack(color)))
	focused := ui.NewSignal(false)
	ui.Watch(text.Get, func(v, _ string) {
		if clean := hexDigits(v); clean != v {
			text.Set(clean)
			return
		}
		if len(v) == 6 {
			d.SetColor(key, "#"+v)
		}
	})
	ui.Watch(color, func(c, _ string) {
		if !focused.Peek() {
			text.Set(hexText(c))
		}
	})
	ui.Row().Key(key).Style(s.Width(s.Fill), s.MinHeight(formRow), s.Padding(8, 8, 8, 16), s.Gap(8), s.Align(s.Center), s.Position(s.Relative)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			ui.Text(label).Style(s.FontSize(17))
			ui.Show(func() bool { return warn() != "" }, func() {
				ui.Row().Style(s.Gap(4), s.Align(s.Start)).Children(func() {
					ui.Icon(warningIcon).Style(s.FontSize(14), s.Margin(2, 0, 0), s.TextColor(s.Palette.Danger), s.NoShrink(true))
					ui.Text(warn).Style(s.Shrink(1), s.MinWidth(0), s.FontSize(13), s.TextColor(s.Palette.Danger))
				})
			})
		})
		box := ui.Row().Style(s.Width(hexFieldW), s.Height(hexFieldH), s.Padding(0, 12), s.Gap(4), s.Align(s.Center), s.NoShrink(true), s.Font(monoFont))
		a.roundedBox(box, raised, func() ringKind {
			if focused.Get() {
				return ringAccent
			}
			return ringNone
		}, hexFieldRadius).Children(func() {
			ui.Text("#").Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
			in := ui.TextInputBase(text).MaxLength(6).Autocorrect(false).ReturnKey(ui.ReturnDone)
			in.Label(fieldLabel)
			in.Style(s.Grow(1), s.MinWidth(0), s.Height(hexFieldH), s.FontSize(15), s.Background(s.Transparent))
			in.OnFocus(func(on bool) {
				focused.Set(on)
				if !on {
					text.Set(hexText(d.Color(key)))
				}
			})
		})
		ui.Row().Key(key+"-well").Style(s.Width(tapTarget), s.Height(tapTarget), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true), s.Pressed(s.Opacity(0.6))).
			Role(ui.RoleButton).Label(label + "，打開顏色選擇器").Focusable().OnClick(func() { a.pickColor(d, key) }).Children(func() {
			ui.Row().Style(s.Width(colorWell), s.Height(colorWell), s.Radius(circle), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				s.Background(func() s.Color { return s.Hex(color()) }))
		})
		if line {
			hairline(16)
		}
	})
}

func (a *app) pickColor(d *screen.ThemeDraft, key string) {
	from := ui.Untrack(func() string { return d.Color(key) })
	win := a.win
	var pick iosnative.ColorPick
	var err error
	a.run.waitUser(func(ctx context.Context) { pick, err = a.platform.PickColor(ctx, win, from) }, func() {
		if a.state.ThemeState.ThemeDraft.Peek() != d {
			return
		}
		if err != nil {
			a.showError("打不開顏色選擇器")
			return
		}
		if pick.Picked {
			d.SetColor(key, pick.Hex)
		}
	})
}

func (a *app) themePreview(d *screen.ThemeDraft) {
	c := func(k string) func() s.Color { return func() s.Color { return s.Hex(d.Color(k)) } }
	ui.Column().Key("preview").Style(s.Width(s.Fill), s.Padding(16), s.Gap(12), s.Radius(cardRadius), s.Background(c("background")),
		s.BorderWidth(1), s.BorderColor(c("border"))).Role(ui.RoleImage).Label("預覽").Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
			ui.Text(d.Name).Style(s.Shrink(1), s.MinWidth(0), s.FontSize(17), s.FontWeight(s.Semibold), s.SingleLine(true), s.TextColor(c("text")))
			ui.Text(func() string { return screen.MonthLabel(screen.MonthOf(a.state.Today())) }).Style(s.FontSize(13), s.TextColor(c("text-muted")), s.NoShrink(true))
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			for _, t := range []struct{ label, key, amount string }{{"月支出", "expense", "$12,480"}, {"月收入", "income", "$52,000"}} {
				ui.Column().Style(s.Grow(1), s.Basis(0), s.Padding(8, 12), s.Radius(inputRadius), s.Background(c("surface"))).Children(func() {
					ui.Text(t.label).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(c(t.key)))
					ui.Text(t.amount).Style(s.FontSize(17), s.FontWeight(s.Semibold), s.TextColor(c("text")))
				})
			}
		})
		ui.Column().Style(s.Width(s.Fill), s.Radius(inputRadius), s.Background(c("surface"))).Children(func() {
			for i, r := range []struct{ icon, swatch, item, merchant, amount string }{
				{"utensils", "swatch-1", "午餐", "・鼎泰豐", "$-320"}, {"bus", "swatch-4", "捷運", "", "$-30"},
			} {
				ui.Row().Style(s.Width(s.Fill), s.Height(tapTarget), s.Padding(0, 12), s.Gap(12), s.Align(s.Center), s.Position(s.Relative)).Children(func() {
					ui.Icon(categoryIcon(r.icon)).Style(s.FontSize(20), s.TextColor(c(r.swatch)))
					ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
						ui.Text(r.item).Style(s.FontSize(15), s.TextColor(c("text")))
						if r.merchant != "" {
							ui.Text(r.merchant).Style(s.FontSize(15), s.TextColor(c("text-muted")))
						}
					})
					ui.Text(r.amount).Style(s.FontSize(15), s.TextColor(c("text")))
					if i == 0 {
						ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(1), s.Background(c("border")))
					}
				})
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				for i := range 10 {
					ui.Row().Style(s.Width(16), s.Height(16), s.Margin(0, -4, 0, 0), s.Radius(circle), s.BorderWidth(1.5), s.BorderColor(c("background")),
						s.Background(c(themeTextKeys[len(screen.ThemeColorKeys)+i])))
				}
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("讀不到").Style(s.FontSize(13), s.TextColor(c("danger")))
				ui.Row().Style(s.Height(chipHeight), s.Padding(0, 12), s.Radius(capsule), s.Background(c("accent")), s.Align(s.Center)).Children(func() {
					ui.Text("記一筆").Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(c("accent-text")))
				})
			})
		})
	})
}

const (
	monoFont     = "Menlo"
	pasteBoxH    = 520
	pasteMessage = 18
)

func (a *app) pastePage(d *screen.ThemeDraft) {
	shake := ui.NewAnimated(0, ui.Animation{})
	focused := ui.NewSignal(false)
	closePage := func() { a.themeEdit.paste.Set(false) }
	apply := func() {
		if d.Paste(a.themeEdit.pasteText.Peek()) {
			closePage()
			return
		}
		a.platform.Haptic(HapticError)
		refuse(shake)
	}
	ui.Watch(a.themeEdit.pasteText.Get, func(_, _ string) { d.PasteError.Set("") })
	a.pushPage("theme-paste", "貼上主題", closePage, func() { a.checkButton("套用", nil, apply) }, func() {
		themeScroll("theme-paste-scroll", func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(8, pageX, 0)).Children(func() {
				box := ui.Column().Key("paste-box").Style(s.Width(s.Fill), s.Height(pasteBoxH), s.Padding(16), ui.LivePose(ui.AnimatedPose{X: shake}))
				a.roundedBox(box, surface, func() ringKind {
					switch {
					case d.PasteError.Get() != "":
						return ringDanger
					case focused.Get():
						return ringAccent
					}
					return ringNone
				}, cardRadius).Children(func() {
					area := ui.TextAreaBase(a.themeEdit.pasteText).Autocorrect(false)
					area.Label("主題的文字")
					area.Style(s.Width(s.Fill), s.Height(s.Fill), s.FontSize(13), s.Font(monoFont), s.Background(s.Transparent))
					area.OnFocus(func(on bool) { focused.Set(on) })
				})
				ui.Text(d.PasteError).Style(s.MinHeight(pasteMessage), s.Margin(8, 16, 0), s.FontSize(13), s.TextColor(s.Palette.Danger))
			})
		})
	})
}

func (a *app) checkButton(label string, off func() bool, act func()) {
	if off == nil {
		off = func() bool { return false }
	}
	ui.Row().Key(label).Style(s.Width(tapTarget), s.Height(tapTarget), s.Justify(s.Center), s.Align(s.Center), s.Pressed(s.Opacity(0.6))).
		Role(ui.RoleButton).Label(label).Disabled(off).Focusable().OnClick(func() {
		if !off() {
			act()
		}
	}).Children(func() {
		a.roundedBox(ui.Row().Style(s.Width(36), s.Height(36), s.Justify(s.Center), s.Align(s.Center)), func(r roles) s.Color {
			if off() {
				return r.PrimaryDisabled
			}
			return r.Accent
		}, nil, circle).Children(func() {
			ui.Icon(checkIcon).Style(s.FontSize(20), s.TextColor(a.color(func(r roles) s.Color {
				if off() {
					return r.PrimaryDisabledText
				}
				return r.AccentText
			})))
		})
	})
}
