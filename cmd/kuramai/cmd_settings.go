package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
)

func (c *cli) runCategory(ctx context.Context, args []string) error {
	return c.runResource(ctx, "category", args,
		action{"list", c.runCategoryList}, action{"add", c.runCategoryAdd}, action{"edit", c.runCategoryEdit},
		action{"archive", c.runCategoryArchive}, action{"unarchive", c.runCategoryUnarchive})
}

func (c *cli) runSubcategory(ctx context.Context, args []string) error {
	return c.runResource(ctx, "subcategory", args,
		action{"list", c.runSubcategoryList}, action{"add", c.runSubcategoryAdd}, action{"edit", c.runSubcategoryEdit},
		action{"archive", c.runSubcategoryArchive}, action{"unarchive", c.runSubcategoryUnarchive})
}

func (c *cli) runMerchant(ctx context.Context, args []string) error {
	return c.runResource(ctx, "merchant", args, action{"list", c.runMerchantList}, action{"add", c.runMerchantAdd}, action{"edit", c.runMerchantEdit})
}

func (c *cli) runTag(ctx context.Context, args []string) error {
	return c.runResource(ctx, "tag", args, action{"list", c.runTagList}, action{"add", c.runTagAdd}, action{"edit", c.runTagEdit})
}

func (c *cli) runBudget(ctx context.Context, args []string) error {
	return c.runResource(ctx, "budget", args, action{"get", c.runBudgetGet}, action{"set", c.runBudgetSet}, action{"clear", c.runBudgetClear})
}

func (c *cli) writeCategory(ctx context.Context, w *writeFlags, verb string, op cliproto.Operation) error {
	return runOperation(ctx, c, w, op, func(version int64) cliproto.CategoryWriteResult {
		return cliproto.CategoryWriteResult{LedgerVersion: version}
	}, func(_ context.Context, _ *ledger.Store, done committed, drafted draftedOperation) (cliproto.CategoryWriteResult, error) {
		items := protoCategories(done.set)
		i := slices.IndexFunc(items, func(c cliproto.CategoryItem) bool { return c.ID == drafted.id })
		return cliproto.CategoryWriteResult{LedgerVersion: done.version, Category: &items[i]}, nil
	}, func(w io.Writer, data cliproto.CategoryWriteResult, sync *cliproto.SyncResult) {
		_, _ = io.WriteString(w, settingText(verb, categorySettings.label, cliproto.NamedRef{ID: data.Category.ID, Name: data.Category.Name}, sync))
	})
}

func (c *cli) runCategoryAdd(ctx context.Context, args []string) error {
	var req cliproto.CategoryAddRequest
	w := c.newWriteFlags("kuramai category add")
	w.optional(&req.ID, "id", "呼叫端指定的主類別 ID（選填）")
	w.text(&req.Kind, "kind", "種類：expense 或 income（必填）")
	w.text(&req.Name, "name", "主類別名稱（必填）")
	w.text(&req.Icon, "icon", "圖示名稱，預設 ellipsis")
	w.optionalNumber(&req.SortOrder, "sort-order", "排列順序，預設排在最後")
	if err := w.parse(args, &req); err != nil {
		return err
	}
	return c.writeCategory(ctx, w, "新增", req)
}

func (c *cli) runCategoryEdit(ctx context.Context, args []string) error {
	var req cliproto.CategoryEditRequest
	w := c.newWriteFlags("kuramai category edit").withTarget(categorySettings.label)
	w.optional(&req.Kind, "kind", "種類（建立後不能修改）")
	w.optional(&req.Name, "name", "主類別名稱")
	w.optional(&req.Icon, "icon", "圖示名稱")
	w.optionalNumber(&req.SortOrder, "sort-order", "排列順序")
	if err := w.parseEdit(args, &req, &req.ID); err != nil {
		return err
	}
	return c.writeCategory(ctx, w, "修改", req)
}

func (c *cli) runCategoryArchive(ctx context.Context, args []string) error {
	w := c.newWriteFlags("kuramai category archive").withTarget(categorySettings.label)
	if err := w.parseTarget(args); err != nil {
		return err
	}
	return c.writeCategory(ctx, w, "封存", cliproto.CategoryArchiveRequest{ID: w.target})
}

func (c *cli) runCategoryUnarchive(ctx context.Context, args []string) error {
	w := c.newWriteFlags("kuramai category unarchive").withTarget(categorySettings.label)
	if err := w.parseTarget(args); err != nil {
		return err
	}
	return c.writeCategory(ctx, w, "取消封存", cliproto.CategoryUnarchiveRequest{ID: w.target})
}

func (c *cli) runSubcategoryList(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai subcategory list")
	doSync := addReadSyncFlag(fs)
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	return runRead(ctx, c, *doSync, func(version int64) cliproto.SubcategoryListResult {
		return cliproto.SubcategoryListResult{LedgerVersion: version}
	}, func(ec *envContext) (cliproto.SubcategoryListResult, error) {
		set, stamp, err := ec.store.ReadSettings(ctx)
		data := cliproto.SubcategoryListResult{LedgerVersion: stamp.Version, Subcategories: []cliproto.SubcategoryItem{}}
		for _, cat := range protoCategories(set) {
			data.Subcategories = append(data.Subcategories, cat.Subcategories...)
		}
		return data, err
	}, func(w io.Writer, data cliproto.SubcategoryListResult) {
		for _, s := range data.Subcategories {
			suffix := ""
			if s.Archived {
				suffix = " [封存]"
			}
			_, _ = fmt.Fprintf(w, "[%s] %s (%s) category=%s%s\n", s.Kind, s.Name, s.ID, s.CategoryID, suffix)
		}
	})
}

func subcategoryResult(done committed, drafted draftedOperation) cliproto.SubcategoryWriteResult {
	sub, _ := subcategorySettings.find(done.set, drafted.id)
	item := protoSubcategory(sub)
	return cliproto.SubcategoryWriteResult{LedgerVersion: done.version, Subcategory: &item}
}

func (c *cli) writeSubcategory(ctx context.Context, w *writeFlags, verb string, op cliproto.Operation) error {
	return runOperation(ctx, c, w, op, func(version int64) cliproto.SubcategoryWriteResult {
		return cliproto.SubcategoryWriteResult{LedgerVersion: version}
	}, func(_ context.Context, _ *ledger.Store, done committed, drafted draftedOperation) (cliproto.SubcategoryWriteResult, error) {
		return subcategoryResult(done, drafted), nil
	}, func(w io.Writer, data cliproto.SubcategoryWriteResult, sync *cliproto.SyncResult) {
		_, _ = io.WriteString(w, settingText(verb, subcategorySettings.label, cliproto.NamedRef{ID: data.Subcategory.ID, Name: data.Subcategory.Name}, sync))
	})
}

func (c *cli) runSubcategoryEdit(ctx context.Context, args []string) error {
	var req cliproto.SubcategoryEditRequest
	w := c.newWriteFlags("kuramai subcategory edit").withTarget(subcategorySettings.label)
	w.optional(&req.Category, "category", "主類別名稱或 ID")
	w.optional(&req.Name, "name", "子類別名稱")
	w.optional(&req.Icon, "icon", "圖示名稱")
	w.optionalNumber(&req.Swatch, "swatch", "色票號碼 1–10")
	w.optionalNumber(&req.SortOrder, "sort-order", "排列順序")
	if err := w.parseEdit(args, &req, &req.ID); err != nil {
		return err
	}
	return c.writeSubcategory(ctx, w, "修改", req)
}

func (c *cli) runSubcategoryArchive(ctx context.Context, args []string) error {
	w := c.newWriteFlags("kuramai subcategory archive").withTarget(subcategorySettings.label)
	if err := w.parseTarget(args); err != nil {
		return err
	}
	return c.writeSubcategory(ctx, w, "封存", cliproto.SubcategoryArchiveRequest{ID: w.target})
}

func (c *cli) runSubcategoryUnarchive(ctx context.Context, args []string) error {
	w := c.newWriteFlags("kuramai subcategory unarchive").withTarget(subcategorySettings.label)
	if err := w.parseTarget(args); err != nil {
		return err
	}
	return c.writeSubcategory(ctx, w, "取消封存", cliproto.SubcategoryUnarchiveRequest{ID: w.target})
}

func usedItem(id, name string, uses rules.Uses) cliproto.UsedItem {
	return cliproto.UsedItem{ID: id, Name: name, UseCount: uses.Counts[id], LastUsedAt: optionalRef(uses.LastCreatedAt[id])}
}

func usedMerchants(set rules.Settings, uses rules.Uses) []cliproto.UsedItem {
	out := []cliproto.UsedItem{}
	for _, m := range rules.MerchantsByUse(set.Merchants, uses) {
		out = append(out, usedItem(m.ID, m.Name, uses))
	}
	return out
}

func usedTags(set rules.Settings, uses rules.Uses) []cliproto.UsedItem {
	out := []cliproto.UsedItem{}
	for _, t := range rules.TagsByUse(set.Tags, uses) {
		out = append(out, usedItem(t.ID, t.Name, uses))
	}
	return out
}

func printUsedItems(w io.Writer, items []cliproto.UsedItem) {
	for _, it := range items {
		_, _ = fmt.Fprintf(w, "%s (%s)\t用過 %d 次\n", it.Name, it.ID, it.UseCount)
	}
}

func (c *cli) runMerchantList(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai merchant list")
	doSync := addReadSyncFlag(fs)
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	return runRead(ctx, c, *doSync, func(version int64) cliproto.MerchantListResult {
		return cliproto.MerchantListResult{LedgerVersion: version}
	}, func(ec *envContext) (cliproto.MerchantListResult, error) {
		read, err := ec.store.ReadPrefill(ctx, "")
		return cliproto.MerchantListResult{LedgerVersion: read.Stamp.Version, Merchants: usedMerchants(read.Settings, read.MerchantTagUses.Merchants)}, err
	}, func(w io.Writer, data cliproto.MerchantListResult) { printUsedItems(w, data.Merchants) })
}

func (c *cli) writeMerchant(ctx context.Context, w *writeFlags, verb string, op cliproto.Operation) error {
	return runOperation(ctx, c, w, op, func(version int64) cliproto.MerchantWriteResult {
		return cliproto.MerchantWriteResult{LedgerVersion: version}
	}, func(_ context.Context, _ *ledger.Store, done committed, drafted draftedOperation) (cliproto.MerchantWriteResult, error) {
		m, _ := merchantSettings.find(done.set, drafted.id)
		return cliproto.MerchantWriteResult{LedgerVersion: done.version, Merchant: &cliproto.NamedRef{ID: m.ID, Name: m.Name}}, nil
	}, func(w io.Writer, data cliproto.MerchantWriteResult, sync *cliproto.SyncResult) {
		_, _ = io.WriteString(w, settingText(verb, merchantSettings.label, *data.Merchant, sync))
	})
}

func (c *cli) runMerchantAdd(ctx context.Context, args []string) error {
	var req cliproto.MerchantAddRequest
	w := c.newWriteFlags("kuramai merchant add")
	w.optional(&req.ID, "id", "呼叫端指定的店家 ID（選填）")
	w.text(&req.Name, "name", "店家名稱（必填）")
	if err := w.parse(args, &req); err != nil {
		return err
	}
	return c.writeMerchant(ctx, w, "新增", req)
}

func (c *cli) runMerchantEdit(ctx context.Context, args []string) error {
	var req cliproto.MerchantEditRequest
	w := c.newWriteFlags("kuramai merchant edit").withTarget(merchantSettings.label)
	w.text(&req.Name, "name", "店家名稱（必填）")
	if err := w.parseEdit(args, &req, &req.ID); err != nil {
		return err
	}
	return c.writeMerchant(ctx, w, "修改", req)
}

func (c *cli) runTagList(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai tag list")
	doSync := addReadSyncFlag(fs)
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	return runRead(ctx, c, *doSync, func(version int64) cliproto.TagListResult {
		return cliproto.TagListResult{LedgerVersion: version}
	}, func(ec *envContext) (cliproto.TagListResult, error) {
		read, err := ec.store.ReadPrefill(ctx, "")
		return cliproto.TagListResult{LedgerVersion: read.Stamp.Version, Tags: usedTags(read.Settings, read.MerchantTagUses.Tags)}, err
	}, func(w io.Writer, data cliproto.TagListResult) { printUsedItems(w, data.Tags) })
}

func (c *cli) writeTag(ctx context.Context, w *writeFlags, verb string, op cliproto.Operation) error {
	return runOperation(ctx, c, w, op, func(version int64) cliproto.TagWriteResult {
		return cliproto.TagWriteResult{LedgerVersion: version}
	}, func(_ context.Context, _ *ledger.Store, done committed, drafted draftedOperation) (cliproto.TagWriteResult, error) {
		t, _ := tagSettings.find(done.set, drafted.id)
		return cliproto.TagWriteResult{LedgerVersion: done.version, Tag: &cliproto.NamedRef{ID: t.ID, Name: t.Name}}, nil
	}, func(w io.Writer, data cliproto.TagWriteResult, sync *cliproto.SyncResult) {
		_, _ = io.WriteString(w, settingText(verb, tagSettings.label, *data.Tag, sync))
	})
}

func (c *cli) runTagAdd(ctx context.Context, args []string) error {
	var req cliproto.TagAddRequest
	w := c.newWriteFlags("kuramai tag add")
	w.optional(&req.ID, "id", "呼叫端指定的標籤 ID（選填）")
	w.text(&req.Name, "name", "標籤名稱（必填）")
	if err := w.parse(args, &req); err != nil {
		return err
	}
	return c.writeTag(ctx, w, "新增", req)
}

func (c *cli) runTagEdit(ctx context.Context, args []string) error {
	var req cliproto.TagEditRequest
	w := c.newWriteFlags("kuramai tag edit").withTarget(tagSettings.label)
	w.text(&req.Name, "name", "標籤名稱（必填）")
	if err := w.parseEdit(args, &req, &req.ID); err != nil {
		return err
	}
	return c.writeTag(ctx, w, "修改", req)
}

func (c *cli) runBudgetGet(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai budget get")
	month := fs.String("month", "", "預算月份 YYYY-MM（必填）")
	today := fs.String("today", rates.TodayAt(c.d.now()), "計算每日可用金額的日期 YYYY-MM-DD，預設台灣今天")
	doSync := addReadSyncFlag(fs)
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	if err := cmp.Or(checkMonthFlag("month", *month), checkDateFlag("today", *today)); err != nil {
		return err
	}
	return runRead(ctx, c, *doSync, func(version int64) cliproto.BudgetGetResult {
		return cliproto.BudgetGetResult{LedgerVersion: version, BudgetStatus: cliproto.BudgetStatus{Month: *month}}
	}, func(ec *envContext) (cliproto.BudgetGetResult, error) {
		status, stamp, err := ec.store.ReadBudgetStatus(ctx, *month, *today)
		return cliproto.BudgetGetResult{LedgerVersion: stamp.Version, BudgetStatus: protoBudgetStatus(status)}, err
	}, func(w io.Writer, data cliproto.BudgetGetResult) { printBudgetStatus(w, data.BudgetStatus) })
}

func protoBudgetStatus(status view.BudgetStatus) cliproto.BudgetStatus {
	data := cliproto.BudgetStatus{
		Month: status.Month, TotalLimitMilli: status.TotalLimit, TotalSpentMilli: status.TotalSpent,
		RemainingMilli: status.Remaining, DailyAvailableMilli: status.DailyAvailable, AlertLevel: status.AlertLevel,
		Categories: make([]cliproto.CategoryBudgetStatus, len(status.ByCategory)),
	}
	for i, c := range status.ByCategory {
		data.Categories[i] = cliproto.CategoryBudgetStatus{CategoryID: c.CategoryID, Name: c.Name, LimitMilli: c.Limit, SpentMilli: c.Spent, UsedRatio: c.Percent}
	}
	return data
}

func printBudgetStatus(w io.Writer, data cliproto.BudgetStatus) {
	if data.TotalLimitMilli == 0 {
		_, _ = fmt.Fprintf(w, "%s 沒有設定預算，已用 %s TWD。\n", data.Month, formatMilli(data.TotalSpentMilli))
		return
	}
	_, _ = fmt.Fprintf(w, "%s 已用 %s / %s TWD，剩餘 %s，每日可用 %s\n", data.Month,
		formatMilli(data.TotalSpentMilli), formatMilli(data.TotalLimitMilli), formatMilli(data.RemainingMilli), formatMilli(data.DailyAvailableMilli))
	for _, c := range data.Categories {
		_, _ = fmt.Fprintf(w, "  - %s (%s)：%s / %s\n", c.Name, c.CategoryID, formatMilli(c.SpentMilli), formatMilli(c.LimitMilli))
	}
}

func protoBudget(b rules.Budget) cliproto.Budget {
	budget := cliproto.Budget{TotalMilli: &b.Total, Categories: []cliproto.CategoryBudget{}}
	for id, limit := range b.ByCategory {
		budget.Categories = append(budget.Categories, cliproto.CategoryBudget{CategoryID: id, LimitMilli: limit})
	}
	slices.SortFunc(budget.Categories, func(a, b cliproto.CategoryBudget) int { return strings.Compare(a.CategoryID, b.CategoryID) })
	return budget
}

func (c *cli) writeBudget(ctx context.Context, w *writeFlags, verb string, op cliproto.Operation) error {
	return runOperation(ctx, c, w, op, func(version int64) cliproto.BudgetWriteResult {
		return cliproto.BudgetWriteResult{LedgerVersion: version}
	}, func(_ context.Context, _ *ledger.Store, done committed, _ draftedOperation) (cliproto.BudgetWriteResult, error) {
		budget := protoBudget(done.set.Budget)
		return cliproto.BudgetWriteResult{LedgerVersion: done.version, Budget: &budget}, nil
	}, func(w io.Writer, _ cliproto.BudgetWriteResult, sync *cliproto.SyncResult) {
		_, _ = fmt.Fprintf(w, "已%s預算，%s。\n", verb, uploadStatus(sync))
	})
}

func (c *cli) runBudgetSet(ctx context.Context, args []string) error {
	var req cliproto.BudgetSetRequest
	w := c.newWriteFlags("kuramai budget set")
	if err := w.parse(args, &req); err != nil {
		return err
	}
	return c.writeBudget(ctx, w, "設定", req)
}

func (c *cli) runBudgetClear(ctx context.Context, args []string) error {
	w := c.newWriteFlags("kuramai budget clear")
	if err := c.parseWithEnv(w.fs, args); err != nil {
		return err
	}
	return c.writeBudget(ctx, w, "清除", cliproto.BudgetClearRequest{})
}
