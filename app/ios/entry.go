package main

import (
	"slices"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

var kindNames = map[rules.Kind]string{rules.KindExpense: "支出", rules.KindIncome: "收入", rules.KindTransfer: "轉帳"}

func (a *app) entryView(c *ui.Context) {
	if a.state.EntrySettings.NeedsRead() {
		a.readEntrySettings()
	}
	e := a.state.Entry
	ui.Column(c).Fill().Children(func() {
		a.entryBar(c, e)
		a.entryMessages(c, e)
		ui.Scroll(c.Key("fields")).Fill().Children(func() {
			entryFields(c.Key("form"), e)
			if e.Editing() {
				deleteField(c.Key("delete"), e)
			}
		})
		if e.Keypad {
			ui.Divider(c)
			keypad(c.Key("keypad"), e)
		}
	})
	a.deleteDialog(c.Key("asking"), e)
}

func (a *app) deleteDialog(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	ui.Modal(c, &e.AskingDelete, func() {
		ui.Text(c, "刪除這筆交易？").FontSize(17).Bold()
		ui.Text(c, "刪除後，它不會出現在列表，也不算進月支出和月收入。").TextColor(t.TextMuted)
		ui.Row(c).FillWidth().Gap(t.Space(2)).Justify(ui.End).Children(func() {
			if ui.Button(c, "不刪除").Height(44).AutoFocus().Clicked() {
				e.AskingDelete = false
			}
			if ui.Button(c, "刪除").Height(44).TextColor(t.Danger).Clicked() {
				e.AskingDelete = false
				a.deleteEntry()
			}
		})
	})
}

func deleteField(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	ui.Column(c).FillWidth().Padding(t.Space(2), t.Space(4), t.Space(4)).Children(func() {
		if ui.Button(c, "刪除這筆交易").Height(44).FillWidth().TextColor(t.Danger).Clicked() {
			e.AskingDelete = true
		}
	})
}

func (a *app) entryBar(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Padding(t.Space(3), t.Space(4)).Children(func() {
		if ui.Button(c, "取消").Height(44).Clicked() {
			a.state.CloseEntry()
		}
		ui.Spacer(c)
		title := "記一筆"
		if e.Editing() {
			title = "修改交易"
		}
		ui.Text(c, title).FontSize(20).Bold()
		ui.Spacer(c)
		if a.state.EntrySettings.Loading && !a.state.EntrySettings.Loaded {
			ui.Spinner(c).Label("讀取中")
		}
		if ui.PrimaryButton(c, "儲存").Height(44).Disabled(!a.state.EntrySettings.Loaded).Clicked() {
			a.saveEntry()
		}
	})
}

func (a *app) entryMessages(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	readError(c, a.state.EntrySettings.Error, a.state.EntrySettings.Loaded)
	if e.Error != "" {
		ui.Text(c, "沒有存成："+e.Error).TextColor(t.Danger).Padding(0, t.Space(4), t.Space(2))
	}
}

func entryFields(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(t.Space(4)).Padding(t.Space(1), t.Space(4), t.Space(4)).Children(func() {
		if kinds := e.Kinds(); len(kinds) > 1 {
			kindField(c.Key("kind"), e, kinds)
		}
		amountBox(c.Key("amount"), e)
		if e.Kind != rules.KindTransfer {
			subcategoryField(c.Key("subcategory"), e)
			merchantField(c.Key("merchant"), e)
		}
		input(c.Key("item"), e, "品項", e.SubcategoryName(), &e.Item)
		accountFields(c.Key("accounts"), e)
		dateField(c.Key("date"), e)
		input(c.Key("note"), e, "備註", "", &e.Note)
		if tags := e.Tags(); len(tags) > 0 {
			chips(c.Key("tags"), "標籤", tags, func(id string) bool { return slices.Contains(e.TagIDs, id) }, e.ToggleTag)
		}
	})
}

func kindField(c *ui.Context, e *screen.Entry, kinds []rules.Kind) {
	var names []string
	for _, k := range kinds {
		names = append(names, kindNames[k])
	}
	kind := slices.Index(kinds, e.Kind)
	if ui.Segmented(c, &kind, names...).FillEqually().Height(44).Label("種類").Changed() {
		e.ChooseKind(kinds[kind])
	}
}

func label(c *ui.Context, text string) ui.Element {
	t := c.Theme()
	return ui.Text(c, text).FontSize(13).TextColor(t.TextMuted)
}

func amountBox(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	shown, color := e.Amount.Expr, t.Text
	if shown == "" {
		shown, color = "輸入金額", t.TextMuted
	}
	total, problem := e.Total()
	ui.Column(c).FillWidth().Gap(t.Space(1)).Children(func() {
		label(c, "金額（"+e.Amount.Currency+"）")
		ui.Row(c).FillWidth().Height(52).AlignItems(ui.Center).Padding(0, t.Space(3)).Radius(t.Radius).Background(t.Surface).
			Label("金額").Focusable().OnClick(func() { e.Keypad = true }).Children(func() {
			ui.Spacer(c)
			ui.Text(c, shown).FontSize(28).Bold().TextColor(color).SingleLine()
		})
		if total != "" {
			ui.Text(c, "= "+total).FontSize(17).TextColor(t.TextMuted).AlignSelf(ui.End)
		}
		if problem != "" {
			ui.Text(c, problem).FontSize(13).TextColor(t.Danger).AlignSelf(ui.End)
		}
		if second := e.SecondAmount(); second != "" {
			ui.Text(c, second).FontSize(17).TextColor(t.TextMuted).AlignSelf(ui.End)
		}
	})
}

func chips(c *ui.Context, title string, choices []screen.Choice, chosen func(id string) bool, choose func(id string)) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(t.Space(1)).Children(func() {
		label(c, title)
		ui.Row(c).FillWidth().Wrap().Gap(t.Space(2)).Children(func() {
			for _, choice := range choices {
				k := c.Key(choice.ID)
				on := chosen(choice.ID)
				if ui.Toggle(k, &on, choice.Name).MinWidth(44).Height(44).Changed() {
					choose(choice.ID)
				}
			}
		})
	})
}

func subcategoryField(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
		chips(c.Key("category"), "主類別", e.Categories(), func(id string) bool { return id == e.CategoryID }, e.ChooseCategory)
		chips(c.Key("subcategory"), "子類別", e.Subcategories(), func(id string) bool { return id == e.SubcategoryID }, e.ChooseSubcategory)
	})
}

const noMerchant = "不填店家"

func merchantField(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	merchants := e.Merchants()
	if len(merchants) == 0 {
		return
	}
	names, chosen := []string{noMerchant}, noMerchant
	for _, m := range merchants {
		names = append(names, m.Name)
		if m.ID == e.MerchantID {
			chosen = m.Name
		}
	}
	ui.Column(c).FillWidth().Gap(t.Space(1)).Children(func() {
		caption := label(c, "店家")
		if ui.Select(c, &chosen, names).LabelledBy(caption).FillWidth().Height(44).Changed() {
			id := ""
			if i := slices.IndexFunc(merchants, func(m screen.Choice) bool { return m.Name == chosen }); i >= 0 {
				id = merchants[i].ID
			}
			e.ChooseMerchant(id)
		}
	})
}

func input(c *ui.Context, e *screen.Entry, name, placeholder string, value *string) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(t.Space(1)).Children(func() {
		caption := label(c, name)
		if ui.TextInput(c, value).LabelledBy(caption).Placeholder(placeholder).FillWidth().Height(44).ReturnKey(ui.ReturnDone).Focused() {
			e.Keypad = false
		}
	})
}

func accountFields(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	from := map[rules.Kind]string{rules.KindExpense: "付款帳戶", rules.KindIncome: "存入帳戶", rules.KindTransfer: "轉出帳戶"}[e.Kind]
	ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
		chips(c.Key("from"), from, e.Accounts(), func(id string) bool { return id == e.AccountID }, e.ChooseAccount)
		if e.Kind == rules.KindTransfer {
			chips(c.Key("to"), "轉入帳戶", e.Accounts(), func(id string) bool { return id == e.ToAccountID }, func(id string) { e.ToAccountID = id })
		}
		if methods := e.Methods(); len(methods) > 0 {
			var choices []screen.Choice
			for _, m := range methods {
				choices = append(choices, screen.Choice{ID: string(m), Name: m.Label()})
			}
			chips(c.Key("method"), "付款方式", choices, func(id string) bool { return id == string(e.Method) }, func(id string) { e.ChooseMethod(rules.PaymentMethod(id)) })
		}
	})
}

func dateField(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(t.Space(1)).Children(func() {
		label(c, "交易日")
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			if iconButton(c, "前一天", previousIcon).Clicked() {
				e.ShiftDate(-1)
			}
			if iconButton(c, "後一天", nextIcon).Clicked() {
				e.ShiftDate(1)
			}
			ui.Text(c, e.DateLabel()).FontSize(17)
			ui.Spacer(c)
			if d, err := time.Parse(time.DateOnly, e.Date); err == nil && ui.DateInput(c, &d).Label("選日期").Height(44).Changed() {
				e.Date = d.Format(time.DateOnly)
			}
		})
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
	ui.Grid(c).Columns(4).Gap(t.Space(1.5)).FillWidth().Padding(t.Space(2), t.Space(4)).Children(func() {
		for _, k := range calcKeys {
			if ui.Button(c.Key(k.name), k.name).Height(44).Clicked() {
				e.Press(k.key)
			}
		}
		if ui.Button(c, "收起").Height(44).ColumnSpan(2).Clicked() {
			e.Keypad = false
		}
	})
}
