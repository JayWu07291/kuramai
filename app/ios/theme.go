package main

import (
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type roles struct {
	Background, Surface, Raised, Border  s.Color
	Text, TextMuted, Accent, AccentText  s.Color
	Expense, Income, Danger, Quiet       s.Color
	PressedSurface, PressedRaised        s.Color
	PrimaryDisabled, PrimaryDisabledText s.Color
	Swatches                             [10]s.Color
}

type look struct {
	light, dark roles
	mode        screen.AppearanceMode
}

func (l look) of(dark bool) roles {
	if dark {
		return l.dark
	}
	return l.light
}

func rolesOf(t screen.Theme) roles {
	c := func(key string) s.Color { return s.Hex(t.Colors[key]) }
	d := screen.DeriveColors(t)
	r := roles{
		Background: c("background"), Surface: c("surface"), Raised: s.Hex(d.Raised), Border: c("border"),
		Text: c("text"), TextMuted: c("text-muted"), Accent: c("accent"), AccentText: c("accent-text"),
		Expense: c("expense"), Income: c("income"), Danger: c("danger"), Quiet: s.Hex(d.Quiet),
		PressedSurface: s.Hex(d.PressedSurface), PressedRaised: s.Hex(d.PressedRaised),
		PrimaryDisabled: s.Hex(d.ButtonPrimaryDisabled), PrimaryDisabledText: s.Hex(d.ButtonPrimaryDisText),
	}
	for i, hex := range t.Swatches {
		r.Swatches[i] = s.Hex(hex)
	}
	return r
}

func lookOf(store screen.ThemeStore) look {
	return look{light: rolesOf(store.Active(false)), dark: rolesOf(store.Active(true)), mode: store.Appearance}
}

func uiTheme(r roles, dark bool) *ui.Theme {
	base := ui.LightTheme()
	if dark {
		base = ui.DarkTheme()
	}
	t := *base
	t.Dark = dark
	t.DisableAutoDimming = true
	t.Background, t.Surface, t.Border = r.Background, r.Surface, r.Border
	t.SurfaceHover, t.SurfacePressed = r.PressedSurface, r.PressedSurface
	t.Text, t.TextMuted = r.Text, r.TextMuted
	t.Accent, t.AccentText = r.Accent, r.AccentText
	t.AccentHover, t.AccentPressed, t.InactiveAccent = r.Accent, r.Accent, r.Accent
	t.Danger, t.Success = r.Danger, r.Income
	t.Focus, t.FocusRingWidth = r.Accent, 2
	return &t
}

func applyLook(c *ui.Context, l look) {
	light, dark := uiTheme(l.light, false), uiTheme(l.dark, true)
	switch l.mode {
	case screen.AppearanceLight:
		c.SetTheme(light)
	case screen.AppearanceDark:
		c.SetTheme(dark)
	default:
		c.SetTheme(nil)
		c.SetThemes(light, dark)
	}
}

func (a *app) color(pick func(roles) s.Color) func() s.Color {
	c := ui.Current()
	return func() s.Color { return pick(a.shell.look.Get().of(c.Theme().Dark)) }
}

func (a *app) swatch(n int) func() s.Color {
	return a.swatchOf(func() int { return n })
}

func (a *app) swatchOf(n func() int) func() s.Color {
	return a.color(func(r roles) s.Color {
		if i := n(); i >= 1 && i <= len(r.Swatches) {
			return r.Swatches[i-1]
		}
		return r.Text
	})
}

type ringKind int

const (
	ringNone ringKind = iota
	ringAccent
	ringDanger
	ringText
)

func (a *app) roundedBox(el ui.Element, fill func(roles) s.Color, ring func() ringKind, radius float32, ringWidth ...float32) ui.Element {
	attrs := []s.Attr{s.Background(a.color(fill)), s.Radius(radius), ui.Animate(&ui.Transition{Animation: motion("selection").animation(), Colors: true})}
	if ring != nil {
		width := float32(2)
		if len(ringWidth) > 0 {
			width = ringWidth[0]
		}
		attrs = append(attrs, s.BorderWidth(width), s.BorderColor(a.color(func(r roles) s.Color {
			switch ring() {
			case ringAccent:
				return r.Accent
			case ringDanger:
				return r.Danger
			case ringText:
				return r.Text
			}
			return s.Transparent
		})))
	}
	return el.Style(attrs...)
}

func (a *app) rounded(el ui.Element, pick func(roles) s.Color, radii ...float32) ui.Element {
	if len(radii) == 0 {
		radii = []float32{0}
	}
	return el.Style(s.Background(a.color(pick)), s.Radius(radii[0], radii[1:]...))
}
