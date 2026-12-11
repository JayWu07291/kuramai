package main

import (
	"slices"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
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

func (a *app) openSheet(e *screen.Entry, sh entrySheet) {
	a.initSignals()
	e.Keypad = false
	a.newName.Set("")
	a.sheet = sh
	a.sheetSig.Set(sh)
	a.bump()
}

func (a *app) closeSheet() {
	a.initSignals()
	e := a.state.Entry
	a.sheet = sheetNone
	a.sheetSig.Set(sheetNone)
	if e != nil {
		e.Keypad = true
	}
	if !a.state.ChangeSending() {
		a.state.CloseCategoryForms()
	}
	a.bump()
}

func (a *app) entrySheets() {
	ui.DynamicOn(a.sheetSig.Get, func(sh entrySheet) {
		e := a.state.Entry
		if e == nil {
			return
		}
		switch sh {
		case sheetPayment:
			a.bottomSheet(map[rules.Kind]string{rules.KindExpense: "付款帳戶和方式", rules.KindIncome: "存入帳戶"}[e.Kind], a.closeSheet, func() {
				ui.Dynamic(func() {
					a.rev.Get()
					if cur := a.state.Entry; cur != nil {
						a.paymentSheet(cur)
					}
				})
			})
		case sheetMerchant:
			a.bottomSheet("店家", a.closeSheet, func() { a.merchantSheet() })
		case sheetAllMerchants:
			a.bottomSheet("全部店家", a.closeSheet, func() {
				ui.Dynamic(func() {
					a.rev.Get()
					if cur := a.state.Entry; cur != nil {
						a.allMerchantsSheet(cur)
					}
				})
			})
		case sheetTags:
			a.bottomSheet("標籤", a.closeSheet, func() { a.tagSheet() })
		case sheetAllTags:
			a.bottomSheet("全部標籤", a.closeSheet, func() {
				ui.Dynamic(func() {
					a.rev.Get()
					if cur := a.state.Entry; cur != nil {
						chips("標籤", cur.Tags(), func(id string) bool { return slices.Contains(cur.TagIDs, id) }, func(id string) {
							cur.ToggleTag(id)
							a.bump()
						}, nil)
					}
				})
			})
		case sheetNote:
			noteSig := ui.NewSignal(e.Note)
			a.bottomSheet("備註", a.closeSheet, func() {
				ui.TextInput(noteSig).Placeholder("可以不填").ReturnKey(ui.ReturnDone).
					OnSubmit(func() {
						a.closeSheet()
					}).OnChange(func() {
					if cur := a.state.Entry; cur != nil {
						cur.Note = noteSig.Peek()
						a.bump()
					}
				}).
					Label("備註").Style(s.Width(s.Fill), s.Height(44)).AutoFocus()
			})
		case sheetItems:
			query := ui.NewSignal("")
			a.bottomSheet("更多品項", a.closeSheet, func() {
				ui.TextInput(query).Placeholder("搜尋品項").ReturnKey(ui.ReturnSearch).
					Label("搜尋品項").Style(s.Width(s.Fill), s.Height(44))
				ui.Dynamic(func() {
					a.rev.Get()
					if cur := a.state.Entry; cur != nil {
						a.itemSheet(cur, query.Get())
					}
				})
			})
		}
	})
}

func (a *app) paymentSheet(e *screen.Entry) {
	chips(accountTitle(e.Kind), e.Accounts(), func(id string) bool { return id == e.AccountID }, func(id string) {
		e.ChooseAccount(id)
		if !e.NeedsMethod() {
			a.closeSheet()
			return
		}
		a.bump()
	}, nil)
	if methods := e.Methods(); len(methods) > 0 {
		var choices []screen.Choice
		for _, m := range methods {
			choices = append(choices, screen.Choice{ID: string(m), Name: m.Label()})
		}
		chips("付款方式", choices, func(id string) bool { return id == string(e.Method) }, func(id string) {
			e.ChooseMethod(rules.PaymentMethod(id))
			a.closeSheet()
		}, nil)
	}
}

func (a *app) merchantSheet() {
	a.nameInput("店家", func() *screen.NameForm { return a.state.MerchantForm }, func() {
		a.addMerchant()
		if a.state.MerchantForm == nil {
			a.closeSheet()
		}
	})
	ui.Dynamic(func() {
		a.rev.Get()
		e := a.state.Entry
		if e == nil {
			return
		}
		usedRow("店家", e.FrequentMerchants(), func(id string) bool { return id == e.MerchantID }, func(id string, on bool) {
			if !on {
				e.ChooseMerchant("")
				a.bump()
				return
			}
			e.ChooseMerchant(id)
			a.closeSheet()
		}, func() {
			a.sheet = sheetAllMerchants
			a.sheetSig.Set(sheetAllMerchants)
			a.bump()
		})
	})
}

func (a *app) allMerchantsSheet(e *screen.Entry) {
	if e.MerchantID != "" {
		ui.Button("不填店家").Style(s.Width(s.Fill), s.Height(44)).OnClick(func() {
			e.ChooseMerchant("")
			a.closeSheet()
		})
	}
	for _, m := range e.Merchants() {
		ui.Button(m.Name).Key(m.ID).Label("選 "+m.Name).Selected(m.ID == e.MerchantID).Style(s.Width(s.Fill), s.Height(44)).OnClick(func() {
			e.ChooseMerchant(m.ID)
			a.closeSheet()
		})
	}
}

func (a *app) tagSheet() {
	a.nameInput("標籤", func() *screen.NameForm { return a.state.TagForm }, func() {
		a.addTag()
		if a.state.TagForm == nil {
			a.newName.Set("")
		}
	})
	ui.Dynamic(func() {
		a.rev.Get()
		e := a.state.Entry
		if e == nil {
			return
		}
		usedRow("標籤", e.FrequentTags(), func(id string) bool { return slices.Contains(e.TagIDs, id) }, func(id string, _ bool) {
			e.ToggleTag(id)
			a.bump()
		}, func() {
			a.sheet = sheetAllTags
			a.sheetSig.Set(sheetAllTags)
			a.bump()
		})
	})
}

func (a *app) itemSheet(e *screen.Entry, query string) {
	items := e.SearchItems(query)
	switch {
	case len(e.FrequentItems()) == 0:
		ui.Text("這個子類別還沒有用過的品項").Style(s.TextColor(s.Palette.TextMuted))
	case len(items) == 0:
		ui.Text("沒有符合「" + strings.TrimSpace(query) + "」的品項").Style(s.TextColor(s.Palette.TextMuted))
	}
	for i, r := range items {
		ui.Button(r.Label).Key(i).Label("選 "+r.Label).Selected(r.Item == e.Item).Style(s.Width(s.Fill), s.Height(44)).OnClick(func() {
			e.ChooseItem(r.Item)
			a.closeSheet()
		})
	}
}

func (a *app) nameInput(noun string, formFn func() *screen.NameForm, submit func()) {
	t := ui.Untrack(ui.Current().Theme)
	sending := func() bool {
		a.rev.Get()
		f := formFn()
		return f != nil && f.Change.State == screen.ChangeSending
	}
	trySubmit := func() {
		f := formFn()
		if (f == nil || f.Change.State != screen.ChangeSending) && a.newName.Peek() != "" {
			submit()
		}
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(1))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			ui.TextInput(a.newName).Placeholder("新的"+noun).ReturnKey(ui.ReturnDone).OnSubmit(trySubmit).Label("新的"+noun).Style(s.Grow(1), s.Height(44))
			ui.Show(sending, func() {
				ui.Spinner().Label("新增中")
			})
			ui.Button("新增").Label("新增" + noun).Style(s.Height(44)).Disabled(func() bool {
				return sending() || a.newName.Get() == ""
			}).OnClick(trySubmit)
		})
		ui.Show(func() bool {
			a.rev.Get()
			f := formFn()
			return f != nil && f.Change.State == screen.ChangeFailed
		}, func() {
			ui.Text(func() string {
				a.rev.Get()
				f := formFn()
				if f == nil {
					return ""
				}
				return "沒有新增：" + f.Change.Error
			}).Style(s.TextColor(s.Palette.Danger))
		})
	})
}

func usedRow(noun string, choices []screen.Choice, chosen func(id string) bool, choose func(id string, on bool), more func()) {
	t := ui.Current().Theme()
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(1))).Children(func() {
		label("用過的" + noun)
		usedChips{choices: choices, moreName: "更多" + noun, chosen: chosen, choose: choose, more: more}.draw()
	})
}

func (a *app) openCurrencyWheel(e *screen.Entry) {
	a.initSignals()
	currencies := e.Currencies()
	if len(currencies) == 0 {
		return
	}
	i := max(slices.IndexFunc(currencies, func(c screen.Choice) bool { return c.ID == e.Amount.Currency }), 0)
	a.wheelIndex.Set(i)
	a.currencyWheel = ui.NewScrollState()
	a.currencyWheel.ScrollTo(0, float32(i*wheelRow))
	a.choosingCurrency = true
	a.currencyOpen.Set(true)
	a.bump()
}

func (a *app) currencyDialog() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Watch(a.currencyOpen.Get, func(open, _ bool) {
		a.choosingCurrency = open
	})
	ui.Dialog(a.currencyOpen, func(_ ui.Element) {
		e := a.state.Entry
		if e == nil {
			return
		}
		currencies := e.Currencies()
		if len(currencies) == 0 {
			return
		}
		names := make([]string, len(currencies))
		for i, cur := range currencies {
			names[i] = cur.Name
		}
		ui.Text("幣別").Style(s.FontSize(17), s.FontWeight(s.Bold))
		ui.Column().Style(s.Width(280)).Children(func() { wheelList(a.currencyWheel, a.wheelIndex, names) })
		ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(2)), s.Justify(s.End)).Children(func() {
			ui.Button("取消").Style(s.Height(44)).OnClick(func() {
				a.choosingCurrency = false
				a.currencyOpen.Set(false)
			})
			ui.PrimaryButton("選這個幣別").Style(s.Height(44)).AutoFocus().OnClick(func() {
				idx := min(max(a.wheelIndex.Peek(), 0), len(currencies)-1)
				e.ChooseCurrency(currencies[idx].ID)
				a.choosingCurrency = false
				a.currencyOpen.Set(false)
				a.bump()
			})
		})
	})
}

func (a *app) subcategoryDialog() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Watch(a.subcatDialogOpen.Get, func(open, prev bool) {
		if prev && !open && a.state.SubcategoryForm != nil && !a.state.SubcategoryForm.Editing() {
			a.state.CloseCategoryForms()
			a.bump()
		}
	})
	ui.Dialog(a.subcatDialogOpen, func(_ ui.Element) {
		f := a.state.SubcategoryForm
		if f == nil || f.Editing() {
			return
		}
		nameSig := ui.NewSignal(f.Name)
		ui.Text("新增子類別").Style(s.FontSize(17), s.FontWeight(s.Bold))
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(1))).Children(func() {
			caption := label("名稱")
			ui.TextInput(nameSig).ReturnKey(ui.ReturnDone).OnChange(func() {
				f.Name = nameSig.Peek()
				a.bump()
			}).LabelledBy(caption).Style(s.Width(s.Fill), s.Height(44)).AutoFocus()
		})
		ui.Dynamic(func() {
			a.rev.Get()
			chips("主類別", f.Categories(), func(id string) bool { return id == f.CategoryID }, func(id string) {
				f.ChooseCategory(id)
				a.bump()
			}, nil)
			if f.Change.State == screen.ChangeFailed {
				ui.Text("沒有新增：" + f.Change.Error).Style(s.TextColor(s.Palette.Danger))
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(2)), s.Justify(s.End), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool {
				a.rev.Get()
				return f.Change.State == screen.ChangeSending
			}, func() {
				ui.Spinner().Label("新增中")
			})
			ui.Button("不新增").Style(s.Height(44)).OnClick(func() {
				a.subcatDialogOpen.Set(false)
			})
			ui.PrimaryButton("新增").Style(s.Height(44)).Disabled(func() bool {
				a.rev.Get()
				return f.Change.State == screen.ChangeSending || nameSig.Get() == ""
			}).OnClick(func() {
				a.saveSubcategory()
			})
		})
	})
}
