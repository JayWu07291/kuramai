package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	dialogWidth   = 300
	iconLine      = 16 + 24 + 12
	textLine      = 16
	pageBarSide   = 52
	inputRadius   = 12
	segmentHeight = 36
	segmentRadius = 8
	formRow       = 52
	listRow       = 56
	chipHeight    = 32
	tagRadius     = 8
)

func raised(r roles) s.Color { return r.Raised }

func direction(from, to int) float32 {
	if to < from {
		return -1
	}
	return 1
}

func (a *app) bareIcon(label string, icon *ui.SVG, size float32, color func() s.Color, act func()) ui.Element {
	el := ui.Row().Key(label).Style(s.Width(tapTarget), s.Height(tapTarget), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true),
		s.Pressed(s.Opacity(0.5)), s.Disabled(s.Opacity(0.4))).Role(ui.RoleButton).Label(label).Focusable().OnClick(act)
	el.Children(func() {
		attrs := []s.Attr{s.FontSize(size)}
		if color != nil {
			attrs = append(attrs, s.TextColor(color))
		}
		ui.Icon(icon).Style(attrs...)
	})
	return el
}

func (a *app) pageBar(title string, back func(), trailing func()) {
	a.pageBarOf(func() string { return title }, back, trailing)
}

func (a *app) pageBarOf(title func() string, back func(), trailing func()) {
	ui.Row().Key("page-bar").Style(s.Width(s.Fill), s.Height(topBarHeight), s.Align(s.Center), s.Padding(0, 4), s.NoShrink(true)).Children(func() {
		ui.Row().Style(s.Width(pageBarSide), s.Height(tapTarget), s.Align(s.Center)).Children(func() {
			a.bareIcon("返回", previousIcon, 24, nil, back)
		})
		ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Justify(s.Center)).Children(func() {
			ui.Text(title).Style(s.Shrink(1), s.MinWidth(0), s.FontSize(17), s.FontWeight(s.Semibold), s.SingleLine(true))
		})
		ui.Row().Style(s.Width(pageBarSide), s.Height(tapTarget), s.Align(s.Center), s.Justify(s.End)).Children(func() {
			if trailing != nil {
				trailing()
			}
		})
	})
}

func (a *app) pushPage(key, title string, back func(), trailing func(), body func()) {
	a.pushPageOf(key, func() string { return title }, back, trailing, body)
}

func (a *app) pushPageOf(key string, title func() string, back func(), trailing func(), body func()) {
	a.pushPageAsking(key, title, back, nil, trailing, body)
}

func (a *app) pushPageAsking(key string, title func() string, back func(), asks func() bool, trailing func(), body func()) {
	pull := ui.NewSignal(ui.Point{})
	follow := ui.NewAnimated(0, ui.Animation{})
	ui.Watch(pull.Get, func(p, _ ui.Point) { follow.Jump(p.X) })
	safe := ui.Current().SafeArea()
	ui.Overlay(func() {
		ui.Column().Key(key).Style(
			s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
			s.Background(s.Palette.Background),
			s.Padding(func() s.Edges { return s.Pad(safe.Get().Top, 0, 0, 0) }),
			ui.LivePose(ui.AnimatedPose{X: follow}),
			ui.Animate(enterExit("slide-in", "slide-out", ui.Transition{Pose: true})),
			s.Enter(s.TranslatePercent(100, 0)), s.Exit(s.TranslatePercent(100, 0)),
		).Role(ui.RoleDialog).Label(ui.Untrack(title)).Modal().OverlayShortcut(0, ui.KeyEscape, back).Children(func() {
			a.pageBarOf(title, back, trailing)
			body()
		})
	})
	a.edgeOverlay(pull, back, asks)
}

func (a *app) edgeOverlay(pull *ui.Signal[ui.Point], back func(), asks func() bool) {
	ui.Overlay(func() { a.edgeBack(pull, back, asks) })
}

const (
	edgeWidth  = 20
	edgeReturn = 0.35
)

func (a *app) edgeBack(pull *ui.Signal[ui.Point], back func(), asks func() bool) {
	width := ui.Current().Size().Peek().Width
	limit := width * edgeReturn
	offset := ui.NewSignal(ui.Point{})
	past := false
	ui.Watch(pull.Get, func(p, _ ui.Point) {
		if over := p.X > limit; over != past {
			past = over
			a.platform.Haptic(HapticLight)
		}
	})
	ui.Box().Key("edge-back").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(edgeWidth)).
		Draggable(offset, ui.DraggableOptions{Axis: s.Horizontal, Shown: pull, Bounds: &ui.Rect{W: width}, Rigid: true,
			Snap: func(p ui.Point) ui.Point {
				if p.X <= limit {
					return ui.Point{}
				}
				ui.Current().After(0, back)
				if asks != nil && ui.Untrack(asks) {
					return ui.Point{}
				}
				return ui.Point{X: width}
			}})
}

func bottomPad(top, extra float32) func() s.Edges {
	safe := ui.Current().SafeArea()
	return func() s.Edges { return s.Pad(top, pageX, max(safe.Get().Bottom, 16)+extra, pageX) }
}

type segment struct {
	key, label string
	on         func() bool
	off        func() bool
	pick       func()
}

func (a *app) segmented(name string, width func() float32, segs []segment) {
	n := float32(len(segs))
	index := func() float32 {
		for i, sg := range segs {
			if sg.on() {
				return float32(i)
			}
		}
		return 0
	}
	box := ui.Row().Key(name).Style(s.Position(s.Relative), s.Padding(4), s.NoShrink(true), s.AlignSelf(s.Center),
		s.Width(func() s.Length { return s.Px(width()*n + 8) })).Role(ui.RoleTabList).Label(name)
	a.rounded(box, surface, inputRadius).Children(func() {
		a.roundedBox(ui.Row().Key("indicator").Style(s.Position(s.Absolute), s.Top(4), s.Height(segmentHeight),
			s.Width(func() s.Length { return s.Px(width()) }),
			s.Left(func() s.Length { return s.Px(4 + width()*index()) }),
			ui.Animate(&ui.Transition{Animation: motion("indicator").animation(), Position: true, Size: true})), raised, nil, segmentRadius)
		for _, sg := range segs {
			off := func() bool { return sg.off != nil && sg.off() }
			ui.Row().Key(sg.key).Style(s.Width(func() s.Length { return s.Px(width()) }), s.Height(segmentHeight),
				s.Justify(s.Center), s.Align(s.Center), s.Dynamic(func() s.Attr {
					if off() {
						return s.Opacity(0.4)
					}
					return s.Attr{}
				})).
				Role(ui.RoleTab).Label(sg.label).Checked(sg.on).Disabled(off).Focusable().OnClick(func() {
				if off() || sg.on() {
					return
				}
				a.platform.Haptic(HapticSelection)
				sg.pick()
			}).Children(func() {
				ui.Text(sg.label).Style(s.FontSize(15), s.SingleLine(true), s.Dynamic(func() s.Attr {
					if sg.on() {
						return s.Of(s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
					}
					return s.TextColor(s.Palette.TextMuted)
				}))
			})
		}
	})
}

func (a *app) chip(key, text string, on func() bool, panel bool, pick func()) ui.Element {
	return a.chipOf(key, func() string { return text }, func() string { return text }, on, panel, pick)
}

func (a *app) chipOf(key string, text, label func() string, on func() bool, panel bool, pick func()) ui.Element {
	el := ui.Row().Key(key).Style(s.Height(tapTarget), s.Align(s.Center), s.NoShrink(true)).
		Role(ui.RoleButton).Label(label).Checked(on).Focusable().OnClick(pick)
	el.Children(func() {
		a.roundedBox(ui.Row().Style(s.Height(chipHeight), s.Padding(0, 12), s.Align(s.Center)), func(r roles) s.Color {
			switch {
			case on():
				return r.Accent
			case panel:
				return r.Raised
			}
			return r.Surface
		}, nil, capsule).Children(func() {
			ui.Text(text).Style(s.FontSize(15), s.SingleLine(true), s.TextColor(a.color(func(r roles) s.Color {
				if on() {
					return r.AccentText
				}
				return r.Text
			})), ui.Animate(&ui.Transition{Animation: motion("selection").animation(), Colors: true}))
		})
	})
	return el
}

func sectionTitle(text string) ui.Element {
	return ui.Text(text).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
}

func cardTitle(text string) {
	sectionTitle(text).Style(s.Padding(0, 4))
}

func (a *app) card(key string, body func()) ui.Element {
	el := ui.Column().Key(key).Style(s.Width(s.Fill), s.NoShrink(true), s.Overflow(s.Clip))
	return a.rounded(el, surface, cardRadius).Children(body)
}

func hairline(left float32) {
	ui.Row().Style(s.Position(s.Absolute), s.Left(left), s.Right(16), s.Bottom(0), s.Height(1), s.Background(s.Palette.Border))
}

func hairlineOf(left func() float32) {
	ui.Show(func() bool { return left() > 0 }, func() {
		ui.Row().Style(s.Position(s.Absolute), s.Left(func() s.Length { return s.Px(left()) }), s.Right(16), s.Bottom(0), s.Height(1), s.Background(s.Palette.Border))
	})
}

func notLast[T any, K comparable](items func() []T, key func(T) K, id K) func() bool {
	return func() bool {
		all := items()
		return len(all) > 0 && key(all[len(all)-1]) != id
	}
}

func lineUnlessLast[T any, K comparable](items func() []T, key func(T) K, id K, inset float32) func() float32 {
	more := notLast(items, key, id)
	return func() float32 {
		if !more() {
			return 0
		}
		return inset
	}
}

type listItem struct {
	key, title, detail, value string
	labelFn, titleFn          func() string
	detailFn, valueFn         func() string
	valueColor                func() s.Color
	icon                      *ui.SVG
	iconFn                    func() *ui.SVG
	iconColor                 func() s.Color
	titleColor                func() s.Color
	height                    float32
	line                      float32
	lineFn                    func() float32
	chevron, lock             bool
	lockFn                    func() bool
	checked                   func() bool
	open                      func()
}

func (a *app) listRow(it listItem) ui.Element {
	return a.fillRow(ui.Row().Key(it.key), it)
}

func (a *app) fillRow(row ui.Element, it listItem) ui.Element {
	h := it.height
	if h == 0 {
		h = listRow
	}
	row.Style(s.Width(s.Fill), s.Height(h), s.Padding(0, 16), s.Align(s.Center), s.Gap(12), s.Position(s.Relative),
		s.Pressed(s.Opacity(0.6))).Role(ui.RoleButton).Focusable()
	switch {
	case it.labelFn != nil:
		row.Label(it.labelFn)
	case it.titleFn != nil:
		row.Label(it.titleFn)
	default:
		row.Label(it.title)
	}
	if it.checked != nil {
		row.Checked(it.checked)
	}
	if it.open != nil {
		row.OnClick(it.open)
	}
	return row.Children(func() {
		if it.iconFn != nil || it.icon != nil {
			color := it.iconColor
			if color == nil {
				color = a.color(func(r roles) s.Color { return r.TextMuted })
			}
			if it.iconFn != nil {
				ui.Icon(it.iconFn).Style(s.FontSize(24), s.TextColor(color), s.NoShrink(true))
			} else {
				ui.Icon(it.icon).Style(s.FontSize(24), s.TextColor(color), s.NoShrink(true))
			}
		}
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
			attrs := []s.Attr{s.FontSize(17), s.SingleLine(true)}
			if it.detailFn != nil {
				attrs = append(attrs, s.Dynamic(func() s.Attr {
					if it.detailFn() != "" {
						return s.FontWeight(s.Medium)
					}
					return s.Attr{}
				}))
			} else if it.detail != "" {
				attrs = append(attrs, s.FontWeight(s.Medium))
			}
			if it.titleColor != nil {
				attrs = append(attrs, s.TextColor(it.titleColor))
			}
			if it.titleFn != nil {
				ui.Text(it.titleFn).Style(attrs...)
			} else {
				ui.Text(it.title).Style(attrs...)
			}
			if it.detailFn != nil {
				ui.Show(func() bool { return it.detailFn() != "" }, func() {
					ui.Text(it.detailFn).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
			} else if it.detail != "" {
				ui.Text(it.detail).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			}
		})
		if it.valueFn != nil {
			valueColor := it.valueColor
			if valueColor == nil {
				valueColor = func() s.Color { return s.Palette.TextMuted }
			}
			ui.Show(func() bool { return it.valueFn() != "" }, func() {
				ui.Text(it.valueFn).Style(s.FontSize(13), s.TextColor(valueColor), s.NoShrink(true))
			})
		} else if it.value != "" {
			ui.Text(it.value).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		}
		if it.lockFn != nil {
			ui.Show(it.lockFn, func() {
				ui.Icon(lockIcon).Label("系統子類別").Style(s.FontSize(18), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			})
		} else if it.lock {
			ui.Icon(lockIcon).Label("系統子類別").Style(s.FontSize(18), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		}
		if it.checked != nil {
			ui.Icon(checkIcon).Style(s.FontSize(20), s.NoShrink(true), s.TextColor(a.color(func(r roles) s.Color {
				if it.checked() {
					return r.Accent
				}
				return s.Transparent
			})))
		}
		if it.chevron {
			ui.Icon(nextIcon).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		}
		if it.lineFn != nil {
			hairlineOf(it.lineFn)
		} else if it.line > 0 {
			hairline(it.line)
		}
	})
}

type fieldSpec struct {
	label, placeholder string
	bad                func() bool
	panel, grow, ring  bool
}

func (a *app) field(value *ui.Signal[string], f fieldSpec) *ui.TextInputElement {
	focused := ui.NewSignal(false)
	size := []s.Attr{s.Width(s.Fill)}
	if f.grow {
		size = []s.Attr{s.Grow(1), s.Basis(0), s.MinWidth(0)}
	}
	box := ui.Row().Key("field-" + f.label).Style(append(size, s.Height(48), s.Padding(0, 12), s.Align(s.Center))...)
	fill := surface
	if f.panel {
		fill = raised
	}
	a.roundedBox(box, fill, func() ringKind {
		switch {
		case f.bad != nil && f.bad():
			return ringDanger
		case f.ring || focused.Get():
			return ringAccent
		}
		return ringNone
	}, inputRadius)
	var in *ui.TextInputElement
	box.Children(func() {
		in = ui.TextInputBase(value)
		in.Placeholder(f.placeholder).Label(f.label)
		in.Style(s.Grow(1), s.Height(48), s.FontSize(17), s.Background(s.Transparent))
		in.OnFocus(func(on bool) { focused.Set(on) })
	})
	return in
}

func (a *app) searchField(value *ui.Signal[string], placeholder string) {
	a.rounded(ui.Row().Key("search").Style(s.Width(s.Fill), s.Height(tapTarget), s.Padding(0, 12), s.Gap(8), s.Align(s.Center), s.NoShrink(true)), surface, capsule).Children(func() {
		ui.Icon(searchIcon).Style(s.FontSize(18), s.TextColor(s.Palette.TextMuted))
		ui.TextInputBase(value).Placeholder(placeholder).ReturnKey(ui.ReturnSearch).Label(placeholder).Style(s.Grow(1), s.Height(tapTarget), s.FontSize(17))
	})
}

type pillKind int

const (
	pillPrimary pillKind = iota
	pillPanel
	pillPage
)

func (a *app) pill(label string, primary, danger bool, off func() bool, act func()) ui.Element {
	kind := pillPanel
	if primary {
		kind = pillPrimary
	}
	return a.pillOf(label, kind, danger, off, act)
}

func (a *app) pillOf(label string, kind pillKind, danger bool, off func() bool, act func()) ui.Element {
	if off == nil {
		off = func() bool { return false }
	}
	primary := kind == pillPrimary
	el := a.roundedBox(ui.Row().Key(label).Style(s.Height(50), s.Grow(1), s.Basis(0), s.Padding(0, 20), s.Justify(s.Center), s.Align(s.Center),
		s.Pressed(s.Opacity(0.8))), func(r roles) s.Color {
		switch {
		case primary && off():
			return r.PrimaryDisabled
		case primary:
			return r.Accent
		case kind == pillPage:
			return r.Surface
		}
		return r.Raised
	}, nil, capsule).Role(ui.RoleButton).Label(label).Disabled(off).Focusable().OnClick(func() {
		if !off() {
			act()
		}
	})
	el.Children(func() {
		ui.Text(label).Style(s.FontSize(17), s.FontWeight(s.Semibold), s.SingleLine(true), s.TextColor(a.color(func(r roles) s.Color {
			switch {
			case primary && off():
				return r.PrimaryDisabledText
			case primary:
				return r.AccentText
			case danger:
				return r.Danger
			}
			return r.Text
		})))
	})
	return el
}

func (a *app) dialogPanel(panel ui.Element, width float32) {
	a.rounded(panel.Style(s.Width(width), s.Padding(16), s.Gap(12), s.Background(s.Transparent), s.BorderWidth(0), s.Shadow(s.BoxShadow{}),
		ui.Animate(enterExit("grow-from-control", "dialog-into-control", ui.Transition{Opacity: true, Pose: true})),
		s.Enter(s.Opacity(0), s.Scale(0.16)), s.Exit(s.Opacity(0), s.Scale(0.16))), surface, dialogRadius)
}

func dialogTitle(text string) {
	ui.Text(text).Style(s.FontSize(17), s.FontWeight(s.Semibold))
}

func (a *app) nameDialog(open *ui.Signal[bool], title, placeholder string, value *ui.Signal[string], problem func() string, okLabel string, ok func()) {
	ui.Dialog(open, func(panel ui.Element) {
		a.dialogPanel(panel, dialogWidth)
		dialogTitle(title)
		a.field(value, fieldSpec{label: title, placeholder: placeholder, bad: func() bool { return problem() != "" }, panel: true}).ReturnKey(ui.ReturnDone).OnSubmit(func() {
			if problem() == "" && value.Peek() != "" {
				ok()
			}
		}).AutoFocus()
		ui.Text(problem).Style(s.Height(16), s.FontSize(13), s.TextColor(s.Palette.Danger))
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			a.pill("取消", false, false, nil, func() { open.Set(false) })
			a.pill(okLabel, true, false, func() bool { return problem() != "" || value.Get() == "" }, ok)
		})
	})
}
