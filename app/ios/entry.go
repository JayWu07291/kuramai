package main

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var kindNames = map[rules.Kind]string{rules.KindExpense: "支出", rules.KindIncome: "收入", rules.KindTransfer: "轉帳"}

func (a *app) entryView() {
	ui.Watch(a.rev.Get, func(_, _ int) {
		if a.state.EntrySettings.NeedsRead() {
			a.readEntry()
			a.bump()
		}
		e := a.state.Entry
		if e == nil {
			return
		}
		if id, ok := e.ItemsWanted(); ok {
			a.readItems(id)
			a.bump()
		}
		if currency, date, ok := e.RateWanted(); ok {
			a.readRate(currency, date)
		}
	})
	ui.Column().Key("entry").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.entryHeader()
		a.entryMessages()
		ui.ScrollView().Key("upper").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.Dynamic(func() {
				a.rev.Get()
				e := a.state.Entry
				if e == nil {
					return
				}
				if e.Kind == rules.KindTransfer {
					a.transferAccounts(e)
				} else {
					a.subcategoryGrid(e)
				}
			})
		})
		a.entryPanel()
	})
	a.deleteDialog()
	a.entrySheets()
	a.currencyDialog()
	a.subcategoryDialog()
}

func (a *app) entryHeader() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(t.Space(1), t.Space(2))).Children(func() {
		iconButton("返回", previousIcon).OnClick(func() {
			a.state.CloseEntry()
			a.bump()
		})
		ui.Row().Style(s.Grow(1), s.Justify(s.Center), s.Gap(t.Space(4))).Children(func() {
			a.kindTabs()
		})
		ui.Dynamic(func() {
			a.rev.Get()
			e := a.state.Entry
			if e == nil {
				return
			}
			switch {
			case a.state.EntrySettings.Loading && !a.state.EntrySettings.Loaded:
				ui.Row().Style(s.Width(44), s.Height(44), s.Justify(s.Center), s.Align(s.Center)).Children(func() { ui.Spinner().Label("讀取中") })
			case e.Editing():
				iconButton("刪除這筆交易", deleteIcon).OnClick(func() {
					e.AskingDelete = true
					a.bump()
				})
			case e.Kind != rules.KindTransfer:
				ui.Button("管理").Label("管理分類").Style(s.MinWidth(44), s.Height(44)).OnClick(func() {
					a.openCategories()
				})
			default:
				ui.Row().Style(s.Width(44), s.Height(44))
			}
		})
	})
}

func (a *app) kindTabs() {
	t := ui.Untrack(ui.Current().Theme)
	for _, k := range []rules.Kind{rules.KindExpense, rules.KindIncome, rules.KindTransfer} {
		on := func() bool {
			a.rev.Get()
			return a.state.Entry != nil && a.state.Entry.Kind == k
		}
		allowed := func() bool {
			a.rev.Get()
			return a.state.Entry != nil && slices.Contains(a.state.Entry.Kinds(), k)
		}
		tab := ui.Column().Key(k).Style(s.Height(44), s.Justify(s.Center), s.Align(s.Center), s.Gap(t.Space(1)), s.Padding(0, t.Space(2)), s.Background(s.Transparent)).
			Role(ui.RoleTab).Label(kindNames[k]).Selected(on).Focusable().Disabled(func() bool { return !allowed() })
		tab.Children(func() {
			ui.Text(kindNames[k]).Style(s.FontSize(17), s.Dynamic(func() s.Attr {
				if on() {
					return s.Of(s.TextColor(s.Palette.Accent), s.FontWeight(s.Bold))
				}
				return s.TextColor(s.Palette.TextMuted)
			}))
			ui.Row().Style(s.Width(28), s.Height(2), s.Dynamic(func() s.Attr {
				if on() {
					return s.Background(s.Palette.Accent)
				}
				return s.Attr{}
			}))
		})
		tab.OnClick(func() {
			e := a.state.Entry
			if e != nil && slices.Contains(e.Kinds(), k) {
				e.ChooseKind(k)
				a.bump()
			}
		})
	}
}

func (a *app) deleteDialog() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Watch(a.deletingEntry.Get, func(open, prev bool) {
		if prev && !open && a.state.Entry != nil && a.state.Entry.AskingDelete {
			a.state.Entry.AskingDelete = false
			a.bump()
		}
	})
	ui.Dialog(a.deletingEntry, func(_ ui.Element) {
		ui.Text("刪除這筆交易？").Style(s.FontSize(17), s.FontWeight(s.Bold))
		ui.Text("刪除後，它不會出現在列表，也不算進月支出和月收入。").Style(s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(2)), s.Justify(s.End)).Children(func() {
			ui.Button("不刪除").Style(s.Height(44)).AutoFocus().OnClick(func() {
				if a.state.Entry != nil {
					a.state.Entry.AskingDelete = false
				}
				a.bump()
			})
			ui.Button("刪除").Style(s.Height(44), s.TextColor(s.Palette.Danger)).OnClick(func() {
				if a.state.Entry != nil {
					a.state.Entry.AskingDelete = false
				}
				a.deleteEntry()
			})
		})
	})
}

func (a *app) entryMessages() {
	ui.Dynamic(func() {
		a.rev.Get()
		t := ui.Current().Theme()
		readError(a.state.EntrySettings.Error, a.state.EntrySettings.Loaded)
		if a.state.Entry != nil && a.state.Entry.Error != "" {
			ui.Text("沒有存成："+a.state.Entry.Error).Style(s.TextColor(s.Palette.Danger), s.Padding(0, t.Space(4), t.Space(2)))
		}
	})
}

func (a *app) subcategoryGrid(e *screen.Entry) {
	t := ui.Current().Theme()
	online := a.state.CanChangeCategories()
	ui.Box().Style(s.Columns(s.Repeat(4, s.Fr(1))), s.Gap(t.Space(1)), s.Width(s.Fill), s.Padding(t.Space(1), t.Space(4), t.Space(2))).Children(func() {
		for _, sub := range e.Subcategories() {
			on := ui.NewSignal(sub.ID == e.SubcategoryID)
			ui.Toggle(on, "").Key(sub.ID).Label(sub.Name).Style(s.Width(s.Fill), s.MinHeight(64)).Children(func() {
				gridCell(categoryIcon(e.SubcategoryIcon(sub.ID)), sub.Name)
			}).OnChange(func() {
				e.ChooseSubcategory(sub.ID)
				a.bump()
			})
		}
		ui.Button("").Label("新增子類別").Style(s.Width(s.Fill), s.MinHeight(64)).Disabled(!online || e.CategoryID == "").Children(func() {
			gridCell(addIcon, "新增")
		}).OnClick(func() {
			a.state.EntryAddSubcategory()
			a.bump()
		})
	})
}

func gridCell(icon *ui.SVG, name string) {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(s.Align(s.Center), s.Gap(t.Space(1)), s.Padding(t.Space(2), 0)).Children(func() {
		ui.Icon(icon).Style(s.FontSize(24))
		ui.Text(name).Style(s.FontSize(13), s.SingleLine(true))
	})
}

func (a *app) transferAccounts(e *screen.Entry) {
	t := ui.Current().Theme()
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(3)), s.Padding(t.Space(1), t.Space(4), t.Space(2))).Children(func() {
		chips(accountTitle(e.Kind), e.Accounts(), func(id string) bool { return id == e.AccountID }, func(id string) {
			e.ChooseAccount(id)
			a.bump()
		}, nil)
		chips("轉入帳戶", e.Accounts(), func(id string) bool { return id == e.ToAccountID }, func(id string) {
			e.ChooseToAccount(id)
			a.bump()
		}, nil)
	})
}

func (a *app) entryPanel() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Divider()
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(2)), s.Padding(t.Space(3), t.Space(4)), s.Background(s.Palette.Surface)).Children(func() {
		a.amountRow()
		ui.Dynamic(func() {
			a.rev.Get()
			e := a.state.Entry
			if e == nil {
				return
			}
			a.itemChips(e)
			a.detailChips(e)
			a.dateRow(e)
			if e.Keypad {
				calculator(activeBox(e), func(k screen.CalcKey) {
					e.Press(k)
					a.bump()
				}, a.state.EntrySettings.Loaded, a.saveEntry)
			}
		})
	})
}

func activeBox(e *screen.Entry) screen.Calculator {
	if e.SecondActive && e.HasSecond() {
		return e.Second
	}
	return e.Amount
}

func chipRow(children func()) {
	t := ui.Current().Theme()
	ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Gap(t.Space(2)), s.Align(s.Center)).Children(children)
	})
}

func chip(icon *ui.SVG, text, name string, set bool) ui.Element {
	t := ui.Untrack(ui.Current().Theme)
	color := s.Palette.Text
	if set {
		color = s.Palette.Accent
	}
	return ui.Button("").Label(name).Style(s.MinWidth(44), s.Height(44), s.NoShrink(true)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(1))).Children(func() {
			ui.Icon(icon).Style(s.FontSize(17), s.TextColor(s.Palette.TextMuted))
			ui.Text(text).Style(s.TextColor(color), s.SingleLine(true), s.MaxWidth(160))
		})
	})
}

func (a *app) itemChips(e *screen.Entry) {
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
			a.bump()
		},
		more: func() {
			e.Items.Error = ""
			a.openSheet(e, sheetItems)
		},
	}.draw()
}

func (a *app) detailChips(e *screen.Entry) {
	chipRow(func() {
		if e.Kind != rules.KindTransfer {
			chip(cardIcon, paymentText(e), "付款", false).Key("payment").OnClick(func() {
				a.openSheet(e, sheetPayment)
			})
			merchant, set := choiceName(e.Merchants(), e.MerchantID)
			if !set {
				merchant = "店家"
			}
			chip(storeIcon, merchant, "店家", set).Key("merchant").OnClick(func() {
				a.openSheet(e, sheetMerchant)
			})
		}
		tags := tagText(e)
		chip(tagIcon, cmp.Or(tags, "標籤"), "標籤", tags != "").Key("tags").OnClick(func() {
			a.openSheet(e, sheetTags)
		})
		note := strings.TrimSpace(e.Note)
		chip(noteIcon, cmp.Or(note, "備註"), "備註", note != "").Key("note").OnClick(func() {
			a.openSheet(e, sheetNote)
		})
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

func (a *app) dateRow(e *screen.Entry) {
	t := ui.Current().Theme()
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
		iconButton("前一天", previousIcon).OnClick(func() {
			e.ShiftDate(-1)
			a.bump()
		})
		ui.Spacer()
		ui.Text(e.DateLabel()).Style(s.TextColor(s.Palette.TextMuted))
		if d, err := time.Parse(time.DateOnly, e.Date); err == nil {
			sig := ui.NewSignal(d)
			ui.DateInput(sig).Label("選日期").Style(s.Height(44)).OnChange(func() {
				e.Date = sig.Peek().Format(time.DateOnly)
				a.bump()
			})
		}
		ui.Spacer()
		iconButton("後一天", nextIcon).OnClick(func() {
			e.ShiftDate(1)
			a.bump()
		})
	})
}

func label(text string) ui.Element {
	return ui.Text(text).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
}

func chips(title string, choices []screen.Choice, chosen func(id string) bool, choose func(id string), extra func()) {
	t := ui.Current().Theme()
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(1))).Children(func() {
		label(title)
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(t.Space(2))).Children(func() {
			for _, choice := range choices {
				on := ui.NewSignal(chosen(choice.ID))
				ui.Toggle(on, choice.Name).Key(choice.ID).Style(s.MinWidth(44), s.Height(44)).OnChange(func() {
					choose(choice.ID)
				})
			}
			if extra != nil {
				extra()
			}
		})
	})
}
