package main

import (
	"fmt"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) mainIcon(id string) *ui.SVG {
	cats := a.state.CategoriesState.Categories.Get()
	for _, list := range []screen.CategoryList{cats.Expense, cats.Income} {
		for _, g := range list.Categories {
			if g.ID == id {
				return categoryIcon(g.Icon)
			}
		}
	}
	return gridIcon
}

func (a *app) subcategoryPage() {
	ui.DynamicOn(a.state.CategoriesState.SubcategoryForm.Get, func(f *screen.SubcategoryForm) {
		if f == nil {
			return
		}
		title := "新增子類別"
		if f.Editing() {
			title = "修改子類別"
		}
		problem := func() string {
			if taken := f.Taken(); taken != "" {
				return taken
			}
			if c := f.Change.Get(); c.State == screen.ChangeFailed {
				return "沒有存成：" + c.Error
			}
			return ""
		}
		mainSel := ui.NewSelector(f.CategoryID)
		swatchSel := ui.NewSelector(f.Swatch)
		iconSel := ui.NewSelector(f.Icon)

		a.pushPage("subcategory", title, a.state.CloseCategoryForms, nil, func() {
			ui.ScrollView().Scrollbars(false).Key("form").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(8, pageX, 16)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Height(64), s.Align(s.Center), s.Gap(12)).Children(func() {
						a.rounded(ui.Row().Key("preview").Style(s.Width(52), s.Height(52), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)), surface, inputRadius).Children(func() {
							ui.Icon(func() *ui.SVG { return categoryIcon(f.Icon.Get()) }).
								Style(s.FontSize(28), s.TextColor(a.swatchOf(f.Swatch.Get)))
						})
						a.field(f.Name, fieldSpec{label: "名稱", placeholder: "名稱，例如：宵夜", bad: func() bool { return problem() != "" }, grow: true}).ReturnKey(ui.ReturnDone)
					})
					ui.Text(problem).Style(s.Height(16), s.FontSize(13), s.TextColor(s.Palette.Danger), s.Padding(0, 0, 0, 64))
					cardTitle("主類別")
					a.card("mains", func() {
						ui.Box().Style(s.Width(s.Fill), s.Padding(8), s.Columns(s.Repeat(5, s.Fr(1))), s.AutoRows(s.Tracks(s.Fixed(64))), s.Gap(4)).Children(func() {
							for _, c := range f.Categories() {
								on := func() bool { return mainSel.Is(c.ID) }
								color := a.color(func(r roles) s.Color {
									if on() {
										return r.Accent
									}
									return r.Text
								})
								ui.Column().Key(c.ID).Style(s.Justify(s.Center), s.Align(s.Center), s.Gap(4), s.MinWidth(0)).
									Role(ui.RoleButton).Label("主類別 " + c.Name).Checked(on).Focusable().OnClick(func() {
									a.platform.Haptic(HapticSelection)
									f.ChooseCategory(c.ID)
								}).Children(func() {
									ui.Icon(func() *ui.SVG { return a.mainIcon(c.ID) }).Style(s.FontSize(24), s.TextColor(color))
									ui.Text(c.Name).Style(s.FontSize(13), s.SingleLine(true), s.TextColor(color), s.Dynamic(func() s.Attr {
										if on() {
											return s.FontWeight(s.Semibold)
										}
										return s.Attr{}
									}))
								})
							}
						})
					})
					ui.Row().Style(s.Height(8))
					cardTitle("顏色")
					a.card("swatches", func() {
						ui.Box().Style(s.Width(s.Fill), s.Padding(8), s.Columns(s.Repeat(5, s.Fr(1))), s.AutoRows(s.Tracks(s.Fixed(48))), s.JustifyItems(s.Center), s.Align(s.Center)).Children(func() {
							for i := range len(roles{}.Swatches) {
								n := i + 1
								on := func() bool { return swatchSel.Is(n) }
								ring := a.roundedBox(ui.Row().Key(fmt.Sprint("color-", n)).Style(s.Width(swatchSize+2*(ringGap+ringWidth)), s.Height(swatchSize+2*(ringGap+ringWidth)),
									s.Justify(s.Center), s.Align(s.Center)), func(roles) s.Color { return s.Transparent }, func() ringKind {
									if on() {
										return ringAccent
									}
									return ringNone
								}, circle, ringWidth)
								ring.Role(ui.RoleButton).Label(colorName(i)).Checked(on).Focusable().OnClick(func() {
									a.platform.Haptic(HapticSelection)
									f.Swatch.Set(n)
								}).Children(func() {
									a.roundedBox(ui.Row().Style(s.Width(swatchSize), s.Height(swatchSize)), func(r roles) s.Color { return r.Swatches[n-1] }, nil, circle)
								})
							}
						})
					})
					ui.Row().Style(s.Height(8))
					cardTitle("圖示")
					a.card("icons", func() {
						ui.Box().Style(s.Width(s.Fill), s.Padding(8), s.Columns(s.Repeat(6, s.Fr(1))), s.AutoRows(s.Tracks(s.Fixed(formRow))), s.Gap(4)).Children(func() {
							for _, code := range rules.Icons {
								on := func() bool { return iconSel.Is(code) }
								ui.Row().Key("icon-"+code).Style(s.Justify(s.Center), s.Align(s.Center)).Role(ui.RoleButton).Label("圖示 " + code).Checked(on).Focusable().OnClick(func() {
									a.platform.Haptic(HapticSelection)
									f.Icon.Set(code)
								}).Children(func() {
									ui.Icon(categoryIcon(code)).Style(s.FontSize(24), s.TextColor(a.color(func(r roles) s.Color {
										if on() {
											return r.Accent
										}
										return r.Text
									})))
								})
							}
						})
					})
					if f.Editing() {
						a.subcategoryArchive(f)
					}
				})
			})
			ui.Row().Key("save").Style(s.Width(s.Fill), s.Padding(bottomPad(12, 0)), s.NoShrink(true)).Children(func() {
				a.pill(saveText(f.Editing()), true, false, func() bool {
					return strings.TrimSpace(f.Name.Get()) == "" || f.Taken() != "" || f.Change.Get().State == screen.ChangeSending
				}, a.saveSubcategory)
			})
		})
	})
}

const (
	swatchSize = 30
	ringGap    = 3
	ringWidth  = 3
)

func (a *app) subcategoryArchive(f *screen.SubcategoryForm) {
	ui.Column().Key("archive").Style(s.Width(s.Fill), s.Gap(8), s.Margin(16, 0, 0)).Children(func() {
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			a.pillOf(archiveText(f.Archived, ""), pillPage, !f.Archived, func() bool {
				return f.System || !a.canChange(f.Change.Get())
			}, func() { a.archiveSubcategory(!f.Archived) })
		})
		note := f.Note
		if f.System {
			note = "系統子類別不能封存"
		}
		if note != "" {
			ui.Text(note).Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
		}
	})
}

func colorName(i int) string {
	return fmt.Sprint("顏色 ", i+1)
}

func (a *app) canChange(change screen.FormChange) bool {
	return a.state.CanChangeCategories() && change.State != screen.ChangeSending
}

func saveText(editing bool) string {
	if editing {
		return "儲存"
	}
	return "新增"
}
