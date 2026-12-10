package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

const defaultListLimit = 50

func runList(ctx context.Context, args []string, env *envFlag, d deps) error {
	fs := newSubFlagSet("kuramai list", env, d)
	doSync := fs.Bool("sync", false, "查詢前先從 R2 拉取（不補算、不上傳）")
	month := fs.String("month", "", "只列指定月份（YYYY-MM）")
	limit := fs.Int("limit", defaultListLimit, "最多顯示筆數")
	if err := parseWithEnv(fs, args, env); err != nil {
		return err
	}
	if *month != "" {
		if _, err := time.Parse("2006-01", *month); err != nil {
			return usageErrorf("--month 必須是 YYYY-MM：%v", err)
		}
	}
	if *limit <= 0 {
		return usageErrorf("--limit 必須是正整數，收到 %d", *limit)
	}

	ec, err := openEnv(ctx, env.val, d)
	if err != nil {
		return err
	}
	defer ec.close()

	if *doSync {
		if _, err := ec.coord.Pull(ctx); err != nil {
			return err
		}
	}
	txs, err := ec.store.RecentTransactions(ctx, *month, *limit)
	if err != nil {
		return err
	}
	if len(txs) == 0 {
		_, _ = fmt.Fprintln(d.stdout, "沒有符合條件的交易。")
		return nil
	}
	for _, tv := range txs {
		r := tv.Row
		acct := tv.AccountName
		if r.ToAccountID != nil {
			acct += " -> " + tv.ToAccountName
		}
		sub := tv.SubcategoryName
		if sub == "" {
			sub = "-"
		}
		_, _ = fmt.Fprintf(d.stdout, "%s\t%s\t%s\t%s\t%s %s\t%s\n",
			r.Date, exportKindLabel(r.Kind), sub, r.Item, formatMilli(r.OrigAmount), r.OrigCurrency, acct)
	}
	return nil
}

func runStatus(ctx context.Context, args []string, env *envFlag, d deps) error {
	fs := newSubFlagSet("kuramai status", env, d)
	doSync := fs.Bool("sync", false, "查詢前先從 R2 拉取（不補算、不上傳）")
	if err := parseWithEnv(fs, args, env); err != nil {
		return err
	}
	ec, err := openEnv(ctx, env.val, d)
	if err != nil {
		return err
	}
	defer ec.close()

	if *doSync {
		if _, err := ec.coord.Pull(ctx); err != nil {
			return err
		}
	}
	paired := true
	if _, err := ec.creds.Load(ec.env); errors.Is(err, kuramaisync.ErrNotPaired) {
		paired = false
	} else if err != nil {
		return err
	}
	st, err := ec.coord.State()
	if err != nil {
		return err
	}
	ver, err := ec.store.LedgerVersion(ctx)
	if err != nil {
		return err
	}
	pending := max(int64(0), ver-st.SyncedLedgerVersion)
	lastSync := st.LastSyncAt
	if lastSync == "" {
		lastSync = "-"
	}
	pairLabel := "已配對"
	if !paired {
		pairLabel = "未配對"
	}
	_, _ = fmt.Fprintf(d.stdout, "環境：%s\n配對狀態：%s\nsynced_seq：%d\nledger_version：%d\n待上傳變更：%d\n上次同步：%s\n狀態：%s\n",
		ec.env, pairLabel, st.SyncedSeq, ver, pending, lastSync, st.Status)
	return nil
}

func runCategories(ctx context.Context, args []string, env *envFlag, d deps) error {
	rest, help, err := consumeLeadingEnv(args, env)
	if err != nil {
		return err
	}
	if help {
		_, _ = fmt.Fprintln(d.stdout, "用法：kuramai categories <list|add> --env prod|test [旗標]")
		return nil
	}
	if len(rest) == 0 {
		return usageErrorf("categories 需要子指令 list 或 add")
	}
	switch rest[0] {
	case "list":
		return runCategoriesList(ctx, rest[1:], env, d)
	case "add":
		return runCategoriesAdd(ctx, rest[1:], env, d)
	default:
		return usageErrorf("categories 不認得的子指令 %q（可用：list、add）", rest[0])
	}
}

func runCategoriesList(ctx context.Context, args []string, env *envFlag, d deps) error {
	fs := newSubFlagSet("kuramai categories list", env, d)
	doSync := fs.Bool("sync", false, "查詢前先從 R2 拉取（不補算、不上傳）")
	if err := parseWithEnv(fs, args, env); err != nil {
		return err
	}
	ec, err := openEnv(ctx, env.val, d)
	if err != nil {
		return err
	}
	defer ec.close()

	if *doSync {
		if _, err := ec.coord.Pull(ctx); err != nil {
			return err
		}
	}
	set, err := ec.store.Settings(ctx)
	if err != nil {
		return err
	}

	cats := slices.Clone(set.Categories)
	slices.SortFunc(cats, func(a, b rules.Category) int {
		return cmp.Or(strings.Compare(string(a.Kind), string(b.Kind)), cmp.Compare(a.SortOrder, b.SortOrder), strings.Compare(a.ID, b.ID))
	})
	subsByCat := map[string][]rules.Subcategory{}
	for _, s := range set.Subcategories {
		subsByCat[s.CategoryID] = append(subsByCat[s.CategoryID], s)
	}
	for _, c := range cats {
		flags := ""
		if c.Archived {
			flags = " [封存]"
		}
		_, _ = fmt.Fprintf(d.stdout, "[%s] %s (%s)%s\n", c.Kind, c.Name, c.ID, flags)
		subs := subsByCat[c.ID]
		slices.SortFunc(subs, func(a, b rules.Subcategory) int {
			return cmp.Or(cmp.Compare(a.SortOrder, b.SortOrder), strings.Compare(a.ID, b.ID))
		})
		for _, s := range subs {
			var tags []string
			if s.IsSystem {
				tags = append(tags, "系統")
			}
			if s.Archived {
				tags = append(tags, "封存")
			}
			suffix := ""
			if len(tags) > 0 {
				suffix = " [" + strings.Join(tags, ",") + "]"
			}
			_, _ = fmt.Fprintf(d.stdout, "  - %s (%s) icon=%s swatch=%d%s\n", s.Name, s.ID, s.Icon, s.Swatch, suffix)
		}
	}
	return nil
}

func runCategoriesAdd(ctx context.Context, args []string, env *envFlag, d deps) error {
	fs := newSubFlagSet("kuramai categories add", env, d)
	catArg := fs.String("category", "", "主類別名稱或 ID（必填）")
	kindArg := fs.String("kind", "", "主類別收支種類：expense 或 income（同名主類別消歧時必填）")
	name := fs.String("name", "", "子類別名稱（必填）")
	icon := fs.String("icon", "", "圖示名稱（必填）")
	swatch := fs.Int("swatch", 0, "色票號碼 1–10（必填）")
	if err := parseWithEnv(fs, args, env); err != nil {
		return err
	}

	catQuery := strings.TrimSpace(*catArg)
	subName := strings.TrimSpace(*name)
	subIcon := strings.TrimSpace(*icon)
	if catQuery == "" || subName == "" || subIcon == "" || *swatch == 0 {
		return usageErrorf("categories add 必須提供 --category、--name、--icon 與 --swatch（1–10）")
	}
	var filterKind rules.Kind
	switch strings.TrimSpace(*kindArg) {
	case "":
	case string(rules.KindExpense):
		filterKind = rules.KindExpense
	case string(rules.KindIncome):
		filterKind = rules.KindIncome
	default:
		return usageErrorf("--kind 只接受 expense 或 income，收到 %q", *kindArg)
	}
	if *swatch < 1 || *swatch > rules.SwatchCount {
		return usageErrorf("--swatch 必須是 1 到 %d，收到 %d", rules.SwatchCount, *swatch)
	}

	ec, err := openEnv(ctx, env.val, d)
	if err != nil {
		return err
	}
	defer ec.close()

	if _, err := ec.coord.Pull(ctx); err != nil {
		if errors.Is(err, kuramaisync.ErrDiverged) {
			printDivergenceHint(ec, d)
		}
		return err
	}

	set, err := ec.store.Settings(ctx)
	if err != nil {
		return err
	}
	cat, err := resolveCategory(set.Categories, catQuery, filterKind)
	if err != nil {
		return err
	}

	maxOrder := 0
	for _, s := range set.Subcategories {
		if s.CategoryID == cat.ID && s.SortOrder > maxOrder {
			maxOrder = s.SortOrder
		}
	}
	id, err := randomUUIDv4(d.rand)
	if err != nil {
		return err
	}
	sub := rules.Subcategory{
		ID:         id,
		CategoryID: cat.ID,
		Kind:       cat.Kind,
		Name:       subName,
		Icon:       subIcon,
		Swatch:     *swatch,
		SortOrder:  maxOrder + 1,
	}
	if _, err := ec.store.Commit(ctx, []rules.Change{rules.SaveSubcategory{Subcategory: sub}}, d.now(), rules.Rates{}); err != nil {
		return err
	}
	pushRes, err := ec.coord.Push(ctx)
	if err != nil {
		if errors.Is(err, kuramaisync.ErrDiverged) || errors.Is(err, kuramaisync.ErrPreconditionFailed) {
			printDivergenceHint(ec, d)
		}
		return err
	}
	_, _ = fmt.Fprintf(d.stdout, "已新增子類別 %s（id=%s，主類別=%s/%s，swatch=%d），已上傳快照 seq=%d。\n",
		sub.Name, sub.ID, cat.Name, cat.Kind, sub.Swatch, pushRes.Seq)
	return nil
}

func resolveCategory(categories []rules.Category, query string, filterKind rules.Kind) (rules.Category, error) {
	var filtered []rules.Category
	for _, c := range categories {
		if filterKind == "" || c.Kind == filterKind {
			filtered = append(filtered, c)
		}
	}
	for _, c := range filtered {
		if c.ID == query {
			return c, nil
		}
	}
	var byName []rules.Category
	for _, c := range filtered {
		if c.Name == query {
			byName = append(byName, c)
		}
	}
	switch len(byName) {
	case 0:
		return rules.Category{}, usageErrorf("找不到主類別 %q", query)
	case 1:
		return byName[0], nil
	default:
		return rules.Category{}, usageErrorf("主類別 %q 同時對應支出與收入，請加 --kind expense 或 --kind income", query)
	}
}

func randomUUIDv4(r io.Reader) (string, error) {
	var b [16]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return "", fmt.Errorf("產生 UUID：%w", err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
