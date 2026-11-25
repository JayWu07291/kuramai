package main

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

var kindNames = map[rules.Kind]string{rules.KindExpense: "支出", rules.KindIncome: "收入", rules.KindTransfer: "轉帳"}

func (a *app) entryView(c *ui.Context) {
	if a.state.EntrySettings.NeedsRead() {
		a.readEntry()
	}
	e := a.state.Entry
	if id, ok := e.ItemsWanted(); ok {
		a.readItems(id)
	}
	if currency, date, ok := e.RateWanted(); ok {
		a.readRate(currency, date)
	}
	ui.Column(c).Fill().Children(func() {
		a.entryHeader(c.Key("header"), e)
		a.entryMessages(c, e)
		ui.Scroll(c.Key("upper")).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
			if e.Kind == rules.KindTransfer {
				transferAccounts(c.Key("transfer"), e)
			} else {
				a.subcategoryGrid(c.Key("subcategories"), e)
			}
		})
		a.entryPanel(c.Key("panel"), e)
	})
	a.deleteDialog(c.Key("asking"), e)
	a.entrySheets(c.Key("sheets"), e)
	a.currencyDialog(c.Key("currency-wheel"), e)
	a.subcategoryDialog(c.Key("new-subcategory"))
}

func (a *app) entryHeader(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(t.Space(1), t.Space(2)).Children(func() {
		if iconButton(c, "返回", previousIcon).Clicked() {
			a.state.CloseEntry()
		}
		ui.Row(c).Grow(1).Justify(ui.Center).Gap(t.Space(4)).Children(func() {
			kindTabs(c, e)
		})
		switch {
		case a.state.EntrySettings.Loading && !a.state.EntrySettings.Loaded:
			ui.Row(c).Width(44).Height(44).Justify(ui.Center).AlignItems(ui.Center).Children(func() { ui.Spinner(c).Label("讀取中") })
		case e.Editing():
			if iconButton(c, "刪除這筆交易", deleteIcon).Clicked() {
				e.AskingDelete = true
			}
		case e.Kind != rules.KindTransfer:
			if ui.Button(c, "管理").Label("管理分類").MinWidth(44).Height(44).Clicked() {
				a.openCategories()
			}
		default:
			ui.Row(c).Width(44).Height(44)
		}
	})
}

func kindTabs(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	kinds := e.Kinds()
	for _, k := range []rules.Kind{rules.KindExpense, rules.KindIncome, rules.KindTransfer} {
		on := k == e.Kind
		tab := ui.Column(c.Key(k)).Height(44).Justify(ui.Center).AlignItems(ui.Center).Gap(t.Space(1)).Padding(0, t.Space(2)).
			Role(ui.RoleTab).Label(kindNames[k]).Selected(on).Background(ui.Color{}).Focusable().Disabled(!slices.Contains(kinds, k))
		tab.Children(func() {
			color := t.TextMuted
			if on {
				color = t.Accent
			}
			text := ui.Text(c, kindNames[k]).FontSize(17).TextColor(color)
			if on {
				text.Bold()
			}
			bar := ui.Row(c).Width(28).Height(2)
			if on {
				bar.Background(t.Accent)
			}
		})
		if tab.Clicked() && slices.Contains(kinds, k) {
			e.ChooseKind(k)
		}
	}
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

func (a *app) entryMessages(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	readError(c, a.state.EntrySettings.Error, a.state.EntrySettings.Loaded)
	if e.Error != "" {
		ui.Text(c, "沒有存成："+e.Error).TextColor(t.Danger).Padding(0, t.Space(4), t.Space(2))
	}
}

func (a *app) subcategoryGrid(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	online := a.state.CanChangeCategories()
	ui.Grid(c).Columns(4).Gap(t.Space(1)).FillWidth().Padding(t.Space(1), t.Space(4), t.Space(2)).Children(func() {
		for _, s := range e.Subcategories() {
			k := c.Key(s.ID)
			on := s.ID == e.SubcategoryID
			if ui.Toggle(k, &on, "").Label(s.Name).FillWidth().MinHeight(64).Children(func() {
				gridCell(k, categoryIcon(e.SubcategoryIcon(s.ID)), s.Name)
			}).Changed() {
				e.ChooseSubcategory(s.ID)
			}
		}
		if ui.Button(c, "").Label("新增子類別").FillWidth().MinHeight(64).Disabled(!online || e.CategoryID == "").Children(func() {
			gridCell(c, addIcon, "新增")
		}).Clicked() {
			a.state.EntryAddSubcategory()
		}
	})
}

func gridCell(c *ui.Context, icon *ui.SVG, name string) {
	t := c.Theme()
	ui.Column(c).AlignItems(ui.Center).Gap(t.Space(1)).Padding(t.Space(2), 0).Children(func() {
		ui.Icon(c, icon).FontSize(24)
		ui.Text(c, name).FontSize(13).SingleLine()
	})
}

func transferAccounts(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(t.Space(3)).Padding(t.Space(1), t.Space(4), t.Space(2)).Children(func() {
		chips(c.Key("from"), accountTitle(e.Kind), e.Accounts(), func(id string) bool { return id == e.AccountID }, e.ChooseAccount, nil)
		chips(c.Key("to"), "轉入帳戶", e.Accounts(), func(id string) bool { return id == e.ToAccountID }, e.ChooseToAccount, nil)
	})
}

func (a *app) entryPanel(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	ui.Divider(c)
	ui.Column(c).FillWidth().Gap(t.Space(2)).Padding(t.Space(3), t.Space(4)).Background(t.Surface).Children(func() {
		a.amountRow(c.Key("amount"), e)
		a.itemChips(c.Key("items"), e)
		a.detailChips(c.Key("details"), e)
		dateRow(c.Key("date"), e)
		if e.Keypad {
			calculator(c.Key("keypad"), activeBox(e), e.Press, a.state.EntrySettings.Loaded, a.saveEntry)
		}
	})
}

func activeBox(e *screen.Entry) screen.Calculator {
	if e.SecondActive && e.HasSecond() {
		return e.Second
	}
	return e.Amount
}

func chipRow(c *ui.Context, children func()) {
	t := c.Theme()
	ui.ScrollHorizontal(c).FillWidth().Children(func() {
		ui.Row(c).Gap(t.Space(2)).AlignItems(ui.Center).Children(children)
	})
}

func chip(c *ui.Context, icon *ui.SVG, text, name string, set bool) ui.Element {
	t := c.Theme()
	color := t.Text
	if set {
		color = t.Accent
	}
	return ui.Button(c, "").Label(name).MinWidth(44).Height(44).Shrink(0).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
			ui.Icon(c, icon).FontSize(17).TextColor(t.TextMuted)
			ui.Text(c, text).TextColor(color).SingleLine().MaxWidth(160)
		})
	})
}

func (a *app) itemChips(c *ui.Context, e *screen.Entry) {
	if e.Kind == rules.KindTransfer && e.ExchangeRate() != "" {
		return
	}
	var items []screen.Choice
	for _, r := range e.FrequentItems() {
		items = append(items, screen.Choice{ID: r.Item, Name: r.Label})
	}
	usedChips{
		choices: items, prefix: "常用品項：", moreName: "更多品項",
		chosen: func(item string) bool { return item == e.Item },
		choose: func(item string, on bool) {
			if !on {
				item = ""
			}
			e.ChooseItem(item)
		},
		more: func() {
			e.Items.Error = ""
			a.openSheet(e, sheetItems)
		},
	}.draw(c)
}

func (a *app) detailChips(c *ui.Context, e *screen.Entry) {
	chipRow(c, func() {
		if e.Kind != rules.KindTransfer {
			if chip(c.Key("payment"), cardIcon, paymentText(e), "付款", false).Clicked() {
				a.openSheet(e, sheetPayment)
			}
			merchant, set := choiceName(e.Merchants(), e.MerchantID)
			if !set {
				merchant = "店家"
			}
			if chip(c.Key("merchant"), storeIcon, merchant, "店家", set).Clicked() {
				a.openSheet(e, sheetMerchant)
			}
		}
		tags := tagText(e)
		if chip(c.Key("tags"), tagIcon, cmp.Or(tags, "標籤"), "標籤", tags != "").Clicked() {
			a.openSheet(e, sheetTags)
		}
		note := strings.TrimSpace(e.Note)
		if chip(c.Key("note"), noteIcon, cmp.Or(note, "備註"), "備註", note != "").Clicked() {
			a.openSheet(e, sheetNote)
		}
	})
}

func choiceName(choices []screen.Choice, id string) (string, bool) {
	if i := slices.IndexFunc(choices, func(c screen.Choice) bool { return c.ID == id }); id != "" && i >= 0 {
		return choices[i].Name, true
	}
	return "", false
}

func paymentText(e *screen.Entry) string {
	name, ok := choiceName(e.Accounts(), e.AccountID)
	if !ok {
		name = accountTitle(e.Kind)
	}
	if len(e.Methods()) > 1 && e.Method != "" {
		name += "・" + e.Method.Label()
	}
	return name
}

func accountTitle(k rules.Kind) string {
	return map[rules.Kind]string{rules.KindExpense: "付款帳戶", rules.KindIncome: "存入帳戶", rules.KindTransfer: "轉出帳戶"}[k]
}

func tagText(e *screen.Entry) string {
	var names []string
	for _, tag := range e.Tags() {
		if slices.Contains(e.TagIDs, tag.ID) {
			names = append(names, "#"+tag.Name)
		}
	}
	return strings.Join(names, " ")
}

func dateRow(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
		if iconButton(c, "前一天", previousIcon).Clicked() {
			e.ShiftDate(-1)
		}
		ui.Spacer(c)
		ui.Text(c, e.DateLabel()).TextColor(t.TextMuted)
		if d, err := time.Parse(time.DateOnly, e.Date); err == nil && ui.DateInput(c, &d).Label("選日期").Height(44).Changed() {
			e.Date = d.Format(time.DateOnly)
		}
		ui.Spacer(c)
		if iconButton(c, "後一天", nextIcon).Clicked() {
			e.ShiftDate(1)
		}
	})
}

func label(c *ui.Context, text string) ui.Element {
	t := c.Theme()
	return ui.Text(c, text).FontSize(13).TextColor(t.TextMuted)
}

func chips(c *ui.Context, title string, choices []screen.Choice, chosen func(id string) bool, choose func(id string), extra func()) {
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
			if extra != nil {
				extra()
			}
		})
	})
}
