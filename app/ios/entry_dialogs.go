package main

import (
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/ui"
)

func (a *app) moreItemsDialog(c *ui.Context, e *screen.Entry) {
	t := c.Theme()
	online := a.state.CanChangeCategories()
	ui.Modal(c, &a.showingMore, func() {
		ui.Text(c, "更多品項").FontSize(17).Bold()
		if e.Items.Error != "" {
			ui.Text(c, e.Items.Error).TextColor(t.Danger)
		}
		ui.Scroll(c.Key("list")).FillWidth().MaxHeight(480).Children(func() {
			for i, r := range e.MoreItems() {
				k := c.Key(i)
				ui.Row(k).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
					color, toggle, icon := t.Text, "隱藏 "+r.Label, eyeOffIcon
					if r.Hidden {
						color, toggle, icon = t.TextMuted, "取消隱藏 "+r.Label, eyeIcon
					}
					if ui.Button(k, r.Label).Label("選 " + r.Label).TextColor(color).Grow(1).Height(44).Clicked() {
						e.ChooseItem(r.Item)
						a.showingMore = false
					}
					if iconButton(k, toggle, icon).Disabled(!online).Clicked() {
						a.setItemHidden(r.Item, !r.Hidden)
					}
				})
			}
		})
		if !online {
			ui.Text(c, "隱藏品項需要連線").FontSize(13).TextColor(t.TextMuted)
		}
		ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
			if ui.Button(c, "關閉").Height(44).AutoFocus().Clicked() {
				a.showingMore = false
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

func (a *app) tagDialog(c *ui.Context) {
	f := a.state.TagForm
	if f == nil || f.Editing() {
		return
	}
	a.nameDialog(c, "新增標籤", &f.Name, f.Change, a.saveTag, nil)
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
