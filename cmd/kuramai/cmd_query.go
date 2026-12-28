package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

const defaultListLimit = 50

func (c *cli) runList(ctx context.Context, args []string) error {
	c.enableJSON()
	fs := c.newFlagSet("kuramai list")
	doSync := fs.Bool("sync", false, "查詢前先從 R2 拉取（不補算、不上傳）")
	month := fs.String("month", "", "只列指定月份（YYYY-MM）")
	limit := fs.Int("limit", defaultListLimit, "最多顯示筆數")
	if err := c.parseWithEnv(fs, args); err != nil {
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

	ec, err := c.openEnvMaybePull(ctx, *doSync)
	if err != nil {
		return err
	}
	defer ec.close()

	ver, err := ec.store.LedgerVersion(ctx)
	if err != nil {
		return err
	}
	txs, err := ec.store.RecentTransactions(ctx, *month, *limit)
	if err != nil {
		return err
	}
	data := cliproto.ListResult{LedgerVersion: ver, Transactions: make([]cliproto.Transaction, len(txs))}
	for i, tv := range txs {
		data.Transactions[i] = protoTransaction(tv)
	}
	c.emit(result{data: data, text: func(w io.Writer) { printTransactions(w, txs) }})
	return nil
}

func printTransactions(w io.Writer, txs []view.TransactionView) {
	if len(txs) == 0 {
		_, _ = fmt.Fprintln(w, "沒有符合條件的交易。")
		return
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
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s %s\t%s\n",
			r.Date, kindLabel(r.Kind), sub, r.Item, formatMilli(r.OrigAmount), r.OrigCurrency, acct)
	}
}

func protoTransaction(tv view.TransactionView) cliproto.Transaction {
	r := tv.Row
	tx := cliproto.Transaction{
		ID:                  r.ID,
		Date:                r.Date,
		Kind:                string(r.Kind),
		Item:                r.Item,
		OrigCurrency:        r.OrigCurrency,
		OrigAmountMilli:     r.OrigAmount,
		ToOrigCurrency:      r.ToOrigCurrency,
		ToOrigAmountMilli:   r.ToOrigAmount,
		AccountDeltaMilli:   r.AccountDelta,
		ToAccountDeltaMilli: r.ToAccountDelta,
		SubcatAmountMilli:   r.SubcatAmount,
		MarketRate:          (*float64)(r.MarketRate),
		IsEstimate:          r.IsEstimate,
		PendingFill:         r.PendingFill,
		ActualAmountMilli:   r.ActualAmount,
		PaymentMethod:       (*string)(r.PaymentMethod),
		Subcategory:         namedRef(r.SubcategoryID, tv.SubcategoryName),
		Account:             cliproto.NamedRef{ID: r.AccountID, Name: tv.AccountName},
		ToAccount:           namedRef(r.ToAccountID, tv.ToAccountName),
		Merchant:            namedRef(r.MerchantID, tv.MerchantName),
		Tags:                make([]cliproto.NamedRef, len(r.TagIDs)),
		Note:                r.Note,
		RecurringID:         r.RecurringID,
		ScheduledDate:       r.ScheduledDate,
		CreatedAt:           r.CreatedAt,
		UpdatedAt:           r.UpdatedAt,
	}
	if tv.CategoryID != "" {
		tx.Category = &cliproto.NamedRef{ID: tv.CategoryID, Name: tv.CategoryName}
	}
	for i, id := range r.TagIDs {
		tx.Tags[i] = cliproto.NamedRef{ID: id, Name: tv.TagNames[i]}
	}
	return tx
}

func namedRef(id *string, name string) *cliproto.NamedRef {
	if id == nil {
		return nil
	}
	return &cliproto.NamedRef{ID: *id, Name: name}
}

func (c *cli) runStatus(ctx context.Context, args []string) error {
	c.enableJSON()
	fs := c.newFlagSet("kuramai status")
	doSync := fs.Bool("sync", false, "查詢前先從 R2 拉取（不補算、不上傳）")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	ec, err := c.openEnvMaybePull(ctx, *doSync)
	if err != nil {
		return err
	}
	defer ec.close()

	data, syncErr := readSyncStatus(ec)
	if syncErr != nil && *doSync {
		return syncErr
	}
	ver, err := ec.store.LedgerVersion(ctx)
	if err != nil {
		return err
	}
	data.LedgerVersion = ver
	if syncErr == nil {
		pending := max(int64(0), ver-data.syncedVersion)
		data.PendingChanges = &pending
	} else {
		data.SyncStatus = cliproto.SyncStatusUnknown
		data.SyncError = protoError(syncErr)
	}
	c.emit(result{data: data.StatusResult, text: func(w io.Writer) { printStatus(w, data.StatusResult) }})
	return nil
}

type localStatus struct {
	cliproto.StatusResult
	syncedVersion int64
}

func readSyncStatus(ec *envContext) (localStatus, error) {
	data := localStatus{StatusResult: cliproto.StatusResult{Env: cliproto.Env(ec.env)}}
	_, credErr := ec.creds.Load(ec.env)
	notPaired := errors.Is(credErr, kuramaisync.ErrNotPaired)
	if credErr == nil || notPaired {
		paired := !notPaired
		data.Paired = &paired
		credErr = nil
	} else {
		credErr = fmt.Errorf("%w：讀取憑證：%w", kuramaisync.ErrStateUnknown, credErr)
	}
	st, err := ec.coord.State()
	if err != nil {
		return data, err
	}
	data.SyncedSeq = &st.SyncedSeq
	if st.LastSyncAt != "" {
		data.LastSyncAt = &st.LastSyncAt
	}
	data.SyncStatus = cliproto.SyncStatus(st.Status)
	data.syncedVersion = st.SyncedLedgerVersion
	return data, credErr
}

func printStatus(w io.Writer, st cliproto.StatusResult) {
	pairLabel := "未知"
	if st.Paired != nil {
		pairLabel = "未配對"
		if *st.Paired {
			pairLabel = "已配對"
		}
	}
	lastSync := "-"
	if st.LastSyncAt != nil || st.SyncedSeq == nil {
		lastSync = orUnknown(st.LastSyncAt)
	}
	status := string(st.SyncStatus)
	if st.SyncStatus == cliproto.SyncStatusUnknown {
		status = "未知"
	}
	_, _ = fmt.Fprintf(w, "環境：%s\n配對狀態：%s\nsynced_seq：%s\nledger_version：%d\n待上傳變更：%s\n上次同步：%s\n狀態：%s\n",
		st.Env, pairLabel, orUnknown(st.SyncedSeq), st.LedgerVersion, orUnknown(st.PendingChanges), lastSync, status)
	if st.SyncError != nil {
		_, _ = fmt.Fprintf(w, "同步錯誤：%s\n", st.SyncError.Message)
	}
}

func orUnknown[T any](v *T) string {
	if v == nil {
		return "未知"
	}
	return fmt.Sprint(*v)
}

func (c *cli) runCategories(ctx context.Context, args []string) error {
	rest, help, err := c.consumeLeadingGlobals(args)
	if err != nil {
		return err
	}
	if help {
		_, _ = fmt.Fprintln(c.d.stdout, "用法：kuramai categories <list|add> --env prod|test [旗標]")
		return flag.ErrHelp
	}
	if len(rest) == 0 {
		return usageErrorf("categories 需要子指令 list 或 add")
	}
	switch rest[0] {
	case "list":
		return c.runCategoriesList(ctx, rest[1:])
	case "add":
		return c.runCategoriesAdd(ctx, rest[1:])
	default:
		return usageErrorf("categories 不認得的子指令 %q（可用：list、add）", rest[0])
	}
}

func (c *cli) runCategoriesList(ctx context.Context, args []string) error {
	c.enableJSON()
	fs := c.newFlagSet("kuramai categories list")
	doSync := fs.Bool("sync", false, "查詢前先從 R2 拉取（不補算、不上傳）")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	ec, err := c.openEnvMaybePull(ctx, *doSync)
	if err != nil {
		return err
	}
	defer ec.close()

	ver, err := ec.store.LedgerVersion(ctx)
	if err != nil {
		return err
	}
	set, err := ec.store.Settings(ctx)
	if err != nil {
		return err
	}
	data := cliproto.CategoriesListResult{LedgerVersion: ver, Categories: protoCategories(set)}
	c.emit(result{data: data, text: func(w io.Writer) { printCategories(w, data.Categories) }})
	return nil
}

func protoCategories(set rules.Settings) []cliproto.CategoryItem {
	cats := slices.Clone(set.Categories)
	slices.SortFunc(cats, func(a, b rules.Category) int {
		return cmp.Or(strings.Compare(string(a.Kind), string(b.Kind)), cmp.Compare(a.SortOrder, b.SortOrder), strings.Compare(a.ID, b.ID))
	})
	subs := slices.Clone(set.Subcategories)
	slices.SortFunc(subs, func(a, b rules.Subcategory) int {
		return cmp.Or(cmp.Compare(a.SortOrder, b.SortOrder), strings.Compare(a.ID, b.ID))
	})
	out := make([]cliproto.CategoryItem, len(cats))
	for i, cat := range cats {
		out[i] = cliproto.CategoryItem{
			ID: cat.ID, Kind: string(cat.Kind), Name: cat.Name, Icon: cat.Icon,
			SortOrder: cat.SortOrder, Archived: cat.Archived, Subcategories: []cliproto.SubcategoryItem{},
		}
		for _, s := range subs {
			if s.CategoryID == cat.ID {
				out[i].Subcategories = append(out[i].Subcategories, protoSubcategory(s))
			}
		}
	}
	return out
}

func protoSubcategory(s rules.Subcategory) cliproto.SubcategoryItem {
	return cliproto.SubcategoryItem{
		ID: s.ID, CategoryID: s.CategoryID, Kind: string(s.Kind), Name: s.Name, Icon: s.Icon,
		Swatch: s.Swatch, SortOrder: s.SortOrder, IsSystem: s.IsSystem, Archived: s.Archived,
	}
}

func printCategories(w io.Writer, cats []cliproto.CategoryItem) {
	for _, cat := range cats {
		flags := ""
		if cat.Archived {
			flags = " [封存]"
		}
		_, _ = fmt.Fprintf(w, "[%s] %s (%s)%s\n", cat.Kind, cat.Name, cat.ID, flags)
		for _, s := range cat.Subcategories {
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
			_, _ = fmt.Fprintf(w, "  - %s (%s) icon=%s swatch=%d%s\n", s.Name, s.ID, s.Icon, s.Swatch, suffix)
		}
	}
}

func (c *cli) runCategoriesAdd(ctx context.Context, args []string) error {
	c.enableJSON()
	var req cliproto.AddSubcategoryRequest
	fs := c.newFlagSet("kuramai categories add")
	fs.StringVar(&req.Category, "category", "", "主類別名稱或 ID（必填）")
	fs.StringVar(&req.Kind, "kind", "", "主類別收支種類：expense 或 income（同名主類別消歧時必填）")
	fs.StringVar(&req.Name, "name", "", "子類別名稱（必填）")
	fs.StringVar(&req.Icon, "icon", "", "圖示名稱（必填）")
	fs.IntVar(&req.Swatch, "swatch", 0, "色票號碼 1–10（必填）")
	in := c.addInputFlag(fs, "category", "kind", "name", "icon", "swatch")
	doSync := fs.Bool("sync", false, "寫入前先從 R2 拉取，寫入後上傳（不補算外幣）")
	expected := addExpectedVersionFlag(fs)
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	if _, err := in.read(&req); err != nil {
		return err
	}
	sub, filterKind, err := parseNewSubcategory(req)
	if err != nil {
		return err
	}
	catQuery := strings.TrimSpace(req.Category)

	var cat rules.Category
	return runWrite(ctx, c, *doSync, func(ctx context.Context, ec *envContext) (cliproto.AddSubcategoryResult, error) {
		var none cliproto.AddSubcategoryResult
		if err := expected.check(ctx, ec.store); err != nil {
			return none, err
		}
		set, err := ec.store.Settings(ctx)
		if err != nil {
			return none, err
		}
		if cat, err = resolveCategory(set.Categories, catQuery, filterKind); err != nil {
			return none, err
		}
		if sub.ID, err = randomUUIDv4(c.d.rand); err != nil {
			return none, err
		}
		sub.CategoryID, sub.Kind, sub.SortOrder = cat.ID, cat.Kind, nextSortOrder(set.Subcategories, cat.ID)
		res, err := expected.commit(ctx, ec.store, []rules.Change{rules.SaveSubcategory{Subcategory: sub}}, c.d.now())
		if err != nil {
			return none, err
		}
		return cliproto.AddSubcategoryResult{LedgerVersion: res.LedgerVersion, Subcategory: protoSubcategory(sub)}, nil
	}, func(w io.Writer, data cliproto.AddSubcategoryResult, sync *cliproto.SyncResult) {
		status := "已寫入本機，尚未上傳"
		if sync != nil && sync.Error == nil {
			status = fmt.Sprintf("已上傳快照 seq=%d", sync.Seq)
		}
		added := data.Subcategory
		_, _ = fmt.Fprintf(w, "已新增子類別 %s（id=%s，主類別=%s/%s，swatch=%d），%s。\n",
			added.Name, added.ID, cat.Name, cat.Kind, added.Swatch, status)
	})
}

func parseNewSubcategory(req cliproto.AddSubcategoryRequest) (rules.Subcategory, rules.Kind, error) {
	sub := rules.Subcategory{Name: strings.TrimSpace(req.Name), Icon: strings.TrimSpace(req.Icon), Swatch: req.Swatch}
	if strings.TrimSpace(req.Category) == "" || sub.Name == "" || sub.Icon == "" || sub.Swatch == 0 {
		return sub, "", usageErrorf("categories add 必須提供 --category、--name、--icon 與 --swatch（1–10），或用 --input 提供同名欄位")
	}
	kind := rules.Kind(strings.TrimSpace(req.Kind))
	if kind != "" && kind != rules.KindExpense && kind != rules.KindIncome {
		return sub, "", usageErrorf("--kind 只接受 expense 或 income，收到 %q", req.Kind)
	}
	if sub.Swatch < 1 || sub.Swatch > rules.SwatchCount {
		return sub, "", usageErrorf("--swatch 必須是 1 到 %d，收到 %d", rules.SwatchCount, sub.Swatch)
	}
	return sub, kind, nil
}

func nextSortOrder(subs []rules.Subcategory, categoryID string) int {
	last := 0
	for _, s := range subs {
		if s.CategoryID == categoryID {
			last = max(last, s.SortOrder)
		}
	}
	return last + 1
}

type expectedVersion struct {
	version *int64
}

func addExpectedVersionFlag(fs *flag.FlagSet) *expectedVersion {
	e := &expectedVersion{}
	fs.Func("expected-version", "預期的 ledger_version，不符時不寫入", func(raw string) error {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			return errors.New("必須是 0 以上的整數")
		}
		e.version = &v
		return nil
	})
	return e
}

func (e *expectedVersion) check(ctx context.Context, store *ledger.Store) error {
	if e.version == nil {
		return nil
	}
	current, err := store.LedgerVersion(ctx)
	if err == nil && current != *e.version {
		err = fmt.Errorf("帳本版本是 %d，預期 %d：%w", current, *e.version, view.ErrVersionConflict)
	}
	return err
}

func (e *expectedVersion) commit(ctx context.Context, store *ledger.Store, changes []rules.Change, now time.Time) (view.CommitResult, error) {
	if e.version == nil {
		return store.Commit(ctx, changes, now, rules.Rates{})
	}
	return store.CommitAtVersion(ctx, changes, now, rules.Rates{}, *e.version)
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
