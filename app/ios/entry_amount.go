package main

import (
	"cmp"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) amountRow() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(1))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			ui.Icon(func() *ui.SVG {
				a.rev.Get()
				e := a.state.Entry
				if e == nil || e.Kind == rules.KindTransfer {
					return transferIcon
				}
				return categoryIcon(e.SubcategoryIcon(e.SubcategoryID))
			}).Style(s.FontSize(24), s.NoShrink(true))
			ui.Show(func() bool {
				a.rev.Get()
				return a.state.Entry != nil && a.state.Entry.Kind != rules.KindTransfer
			}, func() {
				a.currencyButton()
			})
			var first ui.Element
			a.liveAmountBox(
				"first",
				func() string { return "金額" },
				func() string { return "金額 " + a.firstBox().Currency },
				func() screen.Calculator {
					a.rev.Get()
					if a.state.Entry == nil {
						return screen.Calculator{}
					}
					return a.state.Entry.Amount
				},
				func() bool {
					a.rev.Get()
					e := a.state.Entry
					return e != nil && e.HasSecond() && !e.SecondActive
				},
				func() bool {
					a.rev.Get()
					return a.state.Entry != nil && a.state.Entry.HasSecond()
				},
				func() {
					if e := a.state.Entry; e != nil {
						e.ChooseSecond(false)
						e.Keypad = true
						a.bump()
					}
				},
			).Ref(&first)
			ui.Show(func() bool {
				a.rev.Get()
				return a.state.Entry != nil && a.state.Entry.HasSecond()
			}, func() {
				a.liveAmountBox(
					"second",
					func() string {
						a.rev.Get()
						if a.state.Entry == nil {
							return ""
						}
						return a.state.Entry.SecondLabel()
					},
					func() string {
						a.rev.Get()
						if a.state.Entry == nil {
							return ""
						}
						return a.state.Entry.SecondCaption()
					},
					func() screen.Calculator {
						a.rev.Get()
						if a.state.Entry == nil {
							return screen.Calculator{}
						}
						return a.state.Entry.Second
					},
					func() bool {
						a.rev.Get()
						return a.state.Entry != nil && a.state.Entry.SecondActive
					},
					func() bool { return true },
					func() {
						if e := a.state.Entry; e != nil {
							e.ChooseSecond(true)
							e.Keypad = true
							a.bump()
						}
					},
				)
			})
			var itemEl ui.Element
			itemPlaceholder := func() string {
				a.rev.Get()
				if a.state.Entry == nil {
					return "品項"
				}
				return cmp.Or(a.state.Entry.SubcategoryName(), "品項")
			}
			ui.TextInput(a.itemText).Placeholder(itemPlaceholder).ReturnKey(ui.ReturnDone).
				OnSubmit(func() {
					if e := a.state.Entry; e != nil {
						e.Keypad = true
					}
					first.Focus()
					a.bump()
				}).OnChange(func() {
				if e := a.state.Entry; e != nil {
					e.TypeItem(a.itemText.Peek())
					a.bump()
				}
			}).
				Key("item").Label("品項").Style(s.Width(104), s.NoShrink(true), s.Height(44)).OnFocus(func(in bool) {
				if in && a.state.Entry != nil && a.state.Entry.Keypad {
					a.state.Entry.Keypad = false
					a.bump()
				}
			}).Ref(&itemEl)
			ui.Watch(itemPlaceholder, func(_, _ string) {
				itemEl.Label("品項")
			})
		})
		ui.Dynamic(func() {
			a.rev.Get()
			e := a.state.Entry
			if e == nil {
				return
			}
			for _, line := range []string{e.Amount.Problem(), e.Second.Problem()} {
				if line != "" {
					ui.Text(line).Style(s.FontSize(13), s.TextColor(s.Palette.Danger), s.AlignSelf(s.End))
				}
			}
			for _, line := range []string{e.Converted(), e.ExchangeRate(), e.FxGainLoss()} {
				if line != "" {
					ui.Text(line).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.AlignSelf(s.End))
				}
			}
		})
	})
}

func (a *app) currencyButton() {
	ui.Button(func() string {
		a.rev.Get()
		if a.state.Entry == nil {
			return ""
		}
		return a.state.Entry.Amount.Currency
	}).Key("currency").Label(func() string {
		a.rev.Get()
		if a.state.Entry == nil {
			return "幣別"
		}
		return "幣別 " + a.state.Entry.Amount.Currency
	}).Style(s.Height(44), s.NoShrink(true)).Disabled(func() bool {
		a.rev.Get()
		return a.state.Entry == nil || len(a.state.Entry.Currencies()) == 0
	}).OnClick(func() {
		if a.state.Entry != nil {
			a.openCurrencyWheel(a.state.Entry)
		}
	})
}

func (a *app) liveAmountBox(key string, name, caption func() string, box func() screen.Calculator, active, small func() bool, choose func()) ui.Element {
	t := ui.Untrack(ui.Current().Theme)
	return ui.Column().Key(key).Style(
		s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(52),
		s.Justify(s.Center), s.Align(s.End), s.Padding(0, t.Space(2)),
		s.Radius(t.Radius), s.Background(s.Palette.Background),
		s.Dynamic(func() s.Attr {
			if active() {
				return s.Of(s.BorderWidth(2), s.BorderColor(s.Palette.Accent))
			}
			return s.Attr{}
		}),
	).Label(name).Focusable().OnClick(choose).Children(func() {
		ui.Text(func() string { return box().Display() }).Style(
			s.FontWeight(s.Bold), s.SingleLine(true),
			s.Dynamic(func() s.Attr {
				color := s.Palette.Text
				if box().Dim() {
					color = s.Palette.TextMuted
				}
				size := float32(28)
				if small() {
					size = 20
				}
				return s.Of(s.FontSize(size), s.TextColor(color))
			}),
		)
		ui.Show(small, func() {
			ui.Text(caption).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
	})
}

func (a *app) firstBox() screen.Calculator {
	a.rev.Get()
	if a.state.Entry == nil {
		return screen.Calculator{}
	}
	return a.state.Entry.Amount
}

func staticAmountBox(name string, box screen.Calculator, active, small bool, choose func()) ui.Element {
	t := ui.Untrack(ui.Current().Theme)
	color := s.Palette.Text
	if box.Dim() {
		color = s.Palette.TextMuted
	}
	size := float32(28)
	if small {
		size = 20
	}
	attrs := []s.Attr{
		s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(52),
		s.Justify(s.Center), s.Align(s.End), s.Padding(0, t.Space(2)),
		s.Radius(t.Radius), s.Background(s.Palette.Background),
	}
	if active {
		attrs = append(attrs, s.BorderWidth(2), s.BorderColor(s.Palette.Accent))
	}
	return ui.Column().Key(name).Style(attrs...).Label(name).Focusable().OnClick(choose).Children(func() {
		ui.Text(box.Display()).Style(s.FontSize(size), s.FontWeight(s.Bold), s.TextColor(color), s.SingleLine(true))
		if small {
			ui.Text(name+" "+box.Currency).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		}
	})
}
