package main

import (
	"math"
	"slices"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

type entrySheet int

const (
	sheetNone entrySheet = iota
	sheetPayment
	sheetMerchant
	sheetAllMerchants
	sheetTags
	sheetAllTags
	sheetNote
	sheetItems
)

func (a *app) openSheet(e *screen.Entry, s entrySheet) {
	e.Keypad, a.sheet, a.newName = false, s, ""
}

func (a *app) closeSheet() {
	e := a.state.Entry
	a.sheet = sheetNone
	if e != nil {
		e.Keypad = true
	}
	if !a.state.ChangeSending() {
		a.state.CloseCategoryForms()
	}
}

func (a *app) entrySheets(c *ui.Context, e *screen.Entry) {
	switch a.sheet {
	case sheetPayment:
		bottomSheet(c, map[rules.Kind]string{rules.KindExpense: "付款帳戶和方式", rules.KindIncome: "存入帳戶"}[e.Kind], a.closeSheet, func() { paymentSheet(c, e) })
	case sheetMerchant:
		bottomSheet(c, "店家", a.closeSheet, func() { a.merchantSheet(c, e) })
	case sheetAllMerchants:
		bottomSheet(c, "全部店家", a.closeSheet, func() { a.allMerchantsSheet(c, e) })
	case sheetTags:
		bottomSheet(c, "標籤", a.closeSheet, func() { a.tagSheet(c, e) })
	case sheetAllTags:
		bottomSheet(c, "全部標籤", a.closeSheet, func() {
			chips(c.Key("all"), "標籤", e.Tags(), func(id string) bool { return slices.Contains(e.TagIDs, id) }, e.ToggleTag, nil)
		})
	case sheetNote:
		bottomSheet(c, "備註", a.closeSheet, func() {
			if ui.TextInput(c, &e.Note).Label("備註").Placeholder("可以不填").FillWidth().Height(44).ReturnKey(ui.ReturnDone).AutoFocus().Submitted() {
				a.closeSheet()
			}
		})
	case sheetItems:
		bottomSheet(c, "更多品項", a.closeSheet, func() { a.itemSheet(c, e) })
	}
}

func paymentSheet(c *ui.Context, e *screen.Entry) {
	from := map[rules.Kind]string{rules.KindExpense: "付款帳戶", rules.KindIncome: "存入帳戶"}[e.Kind]
	chips(c.Key("account"), from, e.Accounts(), func(id string) bool { return id == e.AccountID }, e.ChooseAccount, nil)
	if methods := e.Methods(); len(methods) > 0 {
		var choices []screen.Choice
		for _, m := range methods {
			choices = append(choices, screen.Choice{ID: string(m), Name: m.Label()})
		}
		chips(c.Key("method"), "付款方式", choices, func(id string) bool { return id == string(e.Method) }, func(id string) { e.ChooseMethod(rules.PaymentMethod(id)) }, nil)
	}
}

func (a *app) merchantSheet(c *ui.Context, e *screen.Entry) {
	a.nameInput(c.Key("new"), "店家", a.state.MerchantForm, func() {
		a.addMerchant()
		if a.state.MerchantForm == nil {
			a.closeSheet()
		}
	})
	usedRow(c.Key("used"), "店家", e.FrequentMerchants(), func(id string) bool { return id == e.MerchantID }, func(id string, on bool) {
		if !on {
			e.ChooseMerchant("")
			return
		}
		e.ChooseMerchant(id)
		a.closeSheet()
	}, func() { a.sheet = sheetAllMerchants })
}

func (a *app) allMerchantsSheet(c *ui.Context, e *screen.Entry) {
	if e.MerchantID != "" && ui.Button(c, "不填店家").FillWidth().Height(44).Clicked() {
		e.ChooseMerchant("")
		a.closeSheet()
	}
	for _, m := range e.Merchants() {
		k := c.Key(m.ID)
		if ui.Button(k, m.Name).Label("選 " + m.Name).Selected(m.ID == e.MerchantID).FillWidth().Height(44).Clicked() {
			e.ChooseMerchant(m.ID)
			a.closeSheet()
		}
	}
}

func (a *app) tagSheet(c *ui.Context, e *screen.Entry) {
	a.nameInput(c.Key("new"), "標籤", a.state.TagForm, func() {
		a.addTag()
		if a.state.TagForm == nil {
			a.newName = ""
		}
	})
	usedRow(c.Key("used"), "標籤", e.FrequentTags(), func(id string) bool { return slices.Contains(e.TagIDs, id) }, func(id string, _ bool) {
		e.ToggleTag(id)
	}, func() { a.sheet = sheetAllTags })
}

func (a *app) itemSheet(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	if e.Items.Error != "" {
		ui.Text(c, e.Items.Error).TextColor(t.Danger)
	}
	items := e.FrequentItems()
	if len(items) == 0 {
		ui.Text(c, "這個子類別還沒有用過的品項").TextColor(t.TextMuted)
	}
	for i, r := range items {
		k := c.Key(i)
		if ui.Button(k, r.Label).Label("選 " + r.Label).Selected(r.Item == e.Item).FillWidth().Height(44).Clicked() {
			e.ChooseItem(r.Item)
			a.closeSheet()
		}
	}
}

func (a *app) nameInput(c *ui.Context, noun string, form *screen.NameForm, submit func()) {
	t := c.Theme()
	sending := form != nil && form.Change.State == screen.ChangeSending
	ui.Column(c).FillWidth().Gap(t.Space(1)).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			typed := ui.TextInput(c, &a.newName).Label("新的" + noun).Placeholder("新的" + noun).Grow(1).Height(44).ReturnKey(ui.ReturnDone)
			if sending {
				ui.Spinner(c).Label("新增中")
			}
			add := ui.Button(c, "新增").Label("新增" + noun).Height(44).Disabled(sending || a.newName == "")
			if (typed.Submitted() || add.Clicked()) && !sending && a.newName != "" {
				submit()
			}
		})
		if form != nil && form.Change.State == screen.ChangeFailed {
			ui.Text(c, "沒有新增："+form.Change.Error).TextColor(t.Danger)
		}
	})
}

func usedRow(c *ui.Context, noun string, choices []screen.Choice, chosen func(id string) bool, choose func(id string, on bool), more func()) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(t.Space(1)).Children(func() {
		label(c, "用過的"+noun)
		chipRow(c, func() {
			for _, choice := range choices {
				k := c.Key(choice.ID)
				on := chosen(choice.ID)
				if ui.Toggle(k, &on, choice.Name).MinWidth(44).Height(44).Shrink(0).Changed() {
					choose(choice.ID, on)
				}
			}
			if ui.Button(c, "更多").Label("更多" + noun).MinWidth(44).Height(44).Shrink(0).Clicked() {
				more()
			}
		})
	})
}

const wheelRow = 44

func (a *app) openCurrencyWheel(e *screen.Entry) {
	i := max(slices.IndexFunc(e.Currencies(), func(c screen.Choice) bool { return c.ID == e.Amount.Currency }), 0)
	a.choosingCurrency, a.wheelIndex = true, i
	a.currencyWheel = ui.ScrollState{Y: float32(i * wheelRow)}
}

func (a *app) currencyDialog(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	currencies := e.Currencies()
	if !a.choosingCurrency || len(currencies) == 0 {
		a.choosingCurrency = false
		return
	}
	if !a.currencyWheel.Scrolling() {
		a.wheelIndex = min(max(int(math.Round(float64(a.currencyWheel.Y/wheelRow))), 0), len(currencies)-1)
	}
	ui.Modal(c, &a.choosingCurrency, func() {
		ui.Text(c, "幣別").FontSize(17).Bold()
		ui.Scroll(c.Key("wheel")).TrackScroll(&a.currencyWheel).ScrollSnap(ui.SnapMandatory).Width(280).Height(5*wheelRow).
			Padding(2*wheelRow, 0).Children(func() {
			for i, cur := range currencies {
				k := c.Key(cur.ID)
				on := i == a.wheelIndex
				row := ui.Row(k).FillWidth().Height(wheelRow).Justify(ui.Center).AlignItems(ui.Center).SnapAlign(ui.Center).
					Role(ui.RoleOption).Label(cur.Name).Checked(on).Focusable()
				if on {
					row = row.Radius(t.Radius).Background(t.Surface)
				}
				row.OnClick(func() {
					a.wheelIndex = i
					a.currencyWheel.ScrollTo(0, float32(i*wheelRow), ui.Smooth)
				}).Children(func() {
					text := ui.Text(k, cur.Name).FontSize(17)
					if on {
						text.Bold()
					} else {
						text.TextColor(t.TextMuted)
					}
				})
			}
		})
		ui.Row(c).FillWidth().Gap(t.Space(2)).Justify(ui.End).Children(func() {
			if ui.Button(c, "取消").Height(44).Clicked() {
				a.choosingCurrency = false
			}
			if ui.PrimaryButton(c, "選這個幣別").Height(44).AutoFocus().Clicked() {
				e.ChooseCurrency(currencies[a.wheelIndex].ID)
				a.choosingCurrency = false
			}
		})
	})
}

func (a *app) subcategoryDialog(c *ui.Context) {
	f := a.state.SubcategoryForm
	if f == nil || f.Editing() {
		return
	}
	a.nameDialog(c, "新增子類別", &f.Name, f.Change, a.saveSubcategory, func() {
		chips(c.Key("category"), "主類別", f.Categories(), func(id string) bool { return id == f.CategoryID }, f.ChooseCategory, nil)
	})
}

func (a *app) nameDialog(c *ui.Context, title string, name *string, change screen.FormChange, save func(), more func()) {
	t := c.Theme()
	open := true
	sending := change.State == screen.ChangeSending
	ui.Modal(c, &open, func() {
		ui.Text(c, title).FontSize(17).Bold()
		ui.Column(c).FillWidth().Gap(t.Space(1)).Children(func() {
			caption := label(c, "名稱")
			ui.TextInput(c, name).LabelledBy(caption).FillWidth().Height(44).ReturnKey(ui.ReturnDone).AutoFocus()
		})
		if more != nil {
			more()
		}
		if change.State == screen.ChangeFailed {
			ui.Text(c, "沒有新增："+change.Error).TextColor(t.Danger)
		}
		ui.Row(c).FillWidth().Gap(t.Space(2)).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			if sending {
				ui.Spinner(c).Label("新增中")
			}
			if ui.Button(c, "不新增").Height(44).Clicked() {
				open = false
			}
			if ui.PrimaryButton(c, "新增").Height(44).Disabled(sending || *name == "").Clicked() {
				save()
			}
		})
	})
	if !open {
		a.state.CloseCategoryForms()
	}
}
