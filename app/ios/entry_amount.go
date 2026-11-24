package main

import (
	"slices"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

func amountFields(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	second := e.HasSecond()
	ui.Column(c).FillWidth().Gap(t.Space(1)).Children(func() {
		currencyField(c.Key("currency"), e)
		amountBox(c.Key("first"), "金額", e.Amount, second && !e.SecondActive, func() { e.ChooseSecond(false); e.Keypad = true })
		total, problem := e.Total()
		if total != "" {
			ui.Text(c, "= "+total).FontSize(17).TextColor(t.TextMuted).AlignSelf(ui.End)
		}
		if problem != "" {
			ui.Text(c, problem).FontSize(13).TextColor(t.Danger).AlignSelf(ui.End)
		}
		if second {
			amountBox(c.Key("second"), e.SecondLabel(), e.Second, e.SecondActive, func() { e.ChooseSecond(true); e.Keypad = true })
		}
		for _, line := range []string{e.Converted(), e.ExchangeRate(), e.FxGainLoss()} {
			if line != "" {
				ui.Text(c, line).FontSize(13).TextColor(t.TextMuted).AlignSelf(ui.End)
			}
		}
	})
}

func currencyField(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	currencies := e.Currencies()
	if len(currencies) == 0 {
		return
	}
	var names []string
	chosen := e.Amount.Currency
	for _, cur := range currencies {
		names = append(names, cur.Name)
		if cur.ID == e.Amount.Currency {
			chosen = cur.Name
		}
	}
	ui.Column(c).FillWidth().Gap(t.Space(1)).Padding(0, 0, t.Space(2)).Children(func() {
		caption := label(c, "幣別")
		if ui.Select(c, &chosen, names).LabelledBy(caption).FillWidth().Height(44).Changed() {
			if i := slices.IndexFunc(currencies, func(cur screen.Choice) bool { return cur.Name == chosen }); i >= 0 {
				e.ChooseCurrency(currencies[i].ID)
			}
		}
	})
}

func amountBox(c *ui.Context, name string, box rules.AmountInput, active bool, choose func()) {
	t := c.Theme()
	shown, color := box.Expr, t.Text
	if shown == "" {
		shown, color = "輸入金額", t.TextMuted
	}
	label(c, name+"（"+box.Currency+"）")
	row := ui.Row(c).FillWidth().Height(52).AlignItems(ui.Center).Padding(0, t.Space(3)).Radius(t.Radius).Background(t.Surface)
	if active {
		row = row.Border(2, t.Accent)
	}
	row.Label(name).Focusable().OnClick(choose).Children(func() {
		ui.Spacer(c)
		ui.Text(c, shown).FontSize(28).Bold().TextColor(color).SingleLine()
	})
}

type calcKey struct {
	name string
	key  rules.CalcKey
}

var calcKeys = []calcKey{
	{"AC", rules.KeyClear}, {"退格", rules.KeyBack}, {"00", "00"}, {"÷", rules.KeyDivide},
	{"7", "7"}, {"8", "8"}, {"9", "9"}, {"×", rules.KeyTimes},
	{"4", "4"}, {"5", "5"}, {"6", "6"}, {"−", rules.KeyMinus},
	{"1", "1"}, {"2", "2"}, {"3", "3"}, {"+", rules.KeyPlus},
	{"0", "0"}, {".", rules.KeyDot},
}

func keypad(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	currency := e.Amount.Currency
	if e.SecondActive && e.HasSecond() {
		currency = e.Second.Currency
	}
	noDecimals := rules.DecimalsOf(currency) == 0
	ui.Grid(c).Columns(4).Gap(t.Space(1.5)).FillWidth().Padding(t.Space(2), t.Space(4)).Children(func() {
		for _, k := range calcKeys {
			if ui.Button(c.Key(k.name), k.name).Height(44).Disabled(k.key == rules.KeyDot && noDecimals).Clicked() {
				e.Press(k.key)
			}
		}
		if ui.Button(c, "收起").Height(44).ColumnSpan(2).Clicked() {
			e.Keypad = false
		}
	})
}
