package main

import (
	"cmp"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

func (a *app) amountRow(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	second := e.HasSecond()
	ui.Column(c).FillWidth().Gap(t.Space(1)).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			icon := transferIcon
			if e.Kind != rules.KindTransfer {
				icon = categoryIcon(e.SubcategoryIcon(e.SubcategoryID))
			}
			ui.Icon(c, icon).FontSize(24).Shrink(0)
			if e.Kind != rules.KindTransfer {
				a.currencyButton(c.Key("currency"), e)
			}
			first := amountBox(c.Key("first"), "金額", e.Amount, second && !e.SecondActive, second, func() { e.ChooseSecond(false); e.Keypad = true })
			if a.itemDone {
				first.Focus()
				a.itemDone = false
			}
			if second {
				amountBox(c.Key("second"), e.SecondLabel(), e.Second, e.SecondActive, true, func() { e.ChooseSecond(true); e.Keypad = true })
			}
			item := e.Item
			input := ui.TextInput(c.Key("item"), &item).Label("品項").Placeholder(cmp.Or(e.SubcategoryName(), "品項")).Width(104).Shrink(0).Height(44).
				ReturnKey(ui.ReturnDone)
			a.itemDone = input.Submitted()
			if focused := input.Focused(); focused != a.typingItem {
				e.Keypad, a.typingItem = !focused, focused
			}
			e.TypeItem(item)
		})
		for _, line := range []string{e.Amount.Problem(), e.Second.Problem()} {
			if line != "" {
				ui.Text(c, line).FontSize(13).TextColor(t.Danger).AlignSelf(ui.End)
			}
		}
		for _, line := range []string{e.Converted(), e.ExchangeRate(), e.FxGainLoss()} {
			if line != "" {
				ui.Text(c, line).FontSize(13).TextColor(t.TextMuted).AlignSelf(ui.End)
			}
		}
	})
}

func (a *app) currencyButton(c *ui.Context, e *screen.Entry) {
	currencies := e.Currencies()
	if ui.Button(c, e.Amount.Currency).Label("幣別 " + e.Amount.Currency).Height(44).Shrink(0).Disabled(len(currencies) == 0).Clicked() {
		a.openCurrencyWheel(e)
	}
}

func amountBox(c *ui.Context, name string, box screen.Calculator, active, small bool, choose func()) ui.Element {
	t := c.Theme()
	color := t.Text
	if box.Dim() {
		color = t.TextMuted
	}
	size := float32(28)
	if small {
		size = 20
	}
	row := ui.Column(c).Grow(1).Basis(0).MinWidth(0).Height(52).Justify(ui.Center).AlignItems(ui.End).Padding(0, t.Space(2)).Radius(t.Radius).Background(t.Background)
	if active {
		row = row.Border(2, t.Accent)
	}
	return row.Label(name).Focusable().OnClick(choose).Children(func() {
		ui.Text(c, box.Display()).FontSize(size).Bold().TextColor(color).SingleLine()
		if small {
			ui.Text(c, name+" "+box.Currency).FontSize(11).TextColor(t.TextMuted).SingleLine()
		}
	})
}
