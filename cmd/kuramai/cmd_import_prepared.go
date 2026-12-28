package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/rules"
)

const preparedImportVersion = 1

type preparedImportFile struct {
	Version       int                   `json:"version"`
	Subcategories []preparedSubcategory `json:"subcategories"`
	Merchants     []preparedMerchant    `json:"merchants"`
	Tags          []preparedTag         `json:"tags"`
	Transactions  []preparedTransaction `json:"transactions"`
}

type rawPreparedImportFile struct {
	Version       int                   `json:"version"`
	Subcategories []preparedSubcategory `json:"subcategories"`
	Merchants     []preparedMerchant    `json:"merchants"`
	Tags          []preparedTag         `json:"tags"`
	Transactions  []json.RawMessage     `json:"transactions"`
}

type preparedSubcategory struct {
	ID         string `json:"id"`
	CategoryID string `json:"category_id"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Icon       string `json:"icon"`
	Swatch     int    `json:"swatch"`
	SortOrder  int    `json:"sort_order"`
}

type preparedNamedItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type preparedMerchant = preparedNamedItem
type preparedTag = preparedNamedItem

type preparedTransaction struct {
	Date          string          `json:"date"`
	Kind          string          `json:"kind"`
	SubcategoryID string          `json:"subcategory_id"`
	Amount        json.RawMessage `json:"amount"`
	Item          string          `json:"item"`
	MerchantID    string          `json:"merchant_id"`
	TagIDs        []string        `json:"tag_ids"`
	Note          string          `json:"note"`
}

type preparedRow struct {
	index         int
	date          string
	dayStartTW    time.Time
	kind          rules.Kind
	subcategoryID string
	amount        int64
	item          string
	merchantID    string
	tagIDs        []string
	note          string
}

type preparedPlan struct {
	subcategories      []rules.Subcategory
	merchants          []rules.Merchant
	tags               []rules.Tag
	rows               []preparedRow
	expenseCount       int
	expenseTotal       int64
	incomeCount        int
	incomeTotal        int64
	openingAmount      int64
	earliestDate       string
	earliestDayStartTW time.Time
	latestDate         string
}

func (c *cli) runImportPrepared(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai import prepared")
	filePath := fs.String("file", "", "前處理匯入 JSON 檔案路徑（必填）")
	preview := fs.Bool("preview", false, "只預覽筆數、合計與設定摘要，不寫入帳本")
	doSync := fs.Bool("sync", false, "寫入前先拉取，寫入後上傳快照（不得與 --preview 同時傳入）")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	if *preview && *doSync {
		return usageErrorf("--preview 不得與 --sync 同時傳入")
	}
	if strings.TrimSpace(*filePath) == "" {
		return usageErrorf("import prepared 必須提供 --file <json>")
	}

	raw, err := readPreparedFile(*filePath)
	if err != nil {
		return err
	}
	if *preview {
		return c.previewPrepared(raw)
	}
	return runWrite(ctx, c, *doSync, func(ctx context.Context, ec *envContext) (cliproto.ImportPreparedResult, error) {
		return c.commitPrepared(ctx, ec, raw)
	}, c.printPreparedResult)
}

func (c *cli) previewPrepared(raw preparedImportFile) error {
	defaults := rules.DefaultSettings()
	plan, err := buildPreparedPlan(raw, defaults)
	if err != nil {
		return err
	}
	batches, err := c.buildPreparedBatches(defaults, plan)
	if err != nil {
		return err
	}
	now := c.d.now()
	l := rules.NewLedger(0, defaults)
	commit1, err := l.Assemble(rules.AssembleInput{Changes: batches.importChanges, Now: now})
	if err != nil {
		return batches.describeFailure(defaults, plan, now, "預覽驗證失敗", err)
	}
	l = l.Apply(commit1, 0)
	if _, err := l.Assemble(rules.AssembleInput{Changes: batches.archiveChanges, Now: now}); err != nil {
		return fmt.Errorf("預覽驗證失敗（封存帳戶）：%w", err)
	}
	data := cliproto.ImportPreparedPreview{
		ImportPreparedTotals: plan.totals(),
		SubcategoryCount:     len(plan.subcategories),
		MerchantCount:        len(plan.merchants),
		TagCount:             len(plan.tags),
	}
	c.emit(result{data: data, text: func(w io.Writer) { printPreparedPreview(w, data) }})
	return nil
}

func (c *cli) commitPrepared(ctx context.Context, ec *envContext, raw preparedImportFile) (cliproto.ImportPreparedResult, error) {
	var none cliproto.ImportPreparedResult
	live, err := ec.store.RecentTransactions(ctx, "", 1)
	if err != nil {
		return none, err
	}
	if len(live) > 0 {
		return none, fmt.Errorf("帳本已有存活非期初交易，拒絕匯入前處理資料")
	}
	set, err := ec.store.Settings(ctx)
	if err != nil {
		return none, err
	}
	plan, err := buildPreparedPlan(raw, set)
	if err != nil {
		return none, err
	}
	backupPath, err := c.backupLocalDB(ctx, ec)
	if err != nil {
		return none, err
	}
	batches, err := c.buildPreparedBatches(set, plan)
	if err != nil {
		return none, err
	}
	now := c.d.now()
	res, err := ec.store.CommitSequence(ctx, [][]rules.Change{batches.importChanges, batches.archiveChanges}, now, rules.Rates{})
	if err != nil {
		return none, batches.describeFailure(set, plan, now, "原子匯入失敗（已回滾）", err)
	}
	return cliproto.ImportPreparedResult{
		ImportPreparedTotals:  plan.totals(),
		AddedSubcategoryCount: batches.addedSubcategories,
		AddedMerchantCount:    batches.addedMerchants,
		AddedTagCount:         batches.addedTags,
		BackupPath:            backupPath,
		LedgerVersion:         res.LedgerVersion,
	}, nil
}

func (p *preparedPlan) totals() cliproto.ImportPreparedTotals {
	return cliproto.ImportPreparedTotals{
		TransactionCount: len(p.rows),
		ImportSummary: cliproto.ImportSummary{
			ExpenseCount:        p.expenseCount,
			ExpenseTotalMilli:   p.expenseTotal,
			IncomeCount:         p.incomeCount,
			IncomeTotalMilli:    p.incomeTotal,
			OpeningBalanceMilli: p.openingAmount,
			StartDate:           p.earliestDate,
			EndDate:             p.latestDate,
		},
	}
}

func (c *cli) printPreparedResult(w io.Writer, r cliproto.ImportPreparedResult, sync *cliproto.SyncResult) {
	_, _ = fmt.Fprintf(w, "已匯入 %d 筆交易（支出 %d 筆合計 %s；收入 %d 筆合計 %s）至已封存帳戶「簡單記帳」，期初餘額 %s，餘額 0。\n",
		r.TransactionCount, r.ExpenseCount, formatMilli(r.ExpenseTotalMilli), r.IncomeCount, formatMilli(r.IncomeTotalMilli), formatMilli(r.OpeningBalanceMilli))
	_, _ = fmt.Fprintf(w, "已新增設定：子類別 %d、店家 %d、標籤 %d。\n",
		r.AddedSubcategoryCount, r.AddedMerchantCount, r.AddedTagCount)
	_, _ = fmt.Fprintf(w, "本機備份：%s\n", r.BackupPath)
	switch {
	case sync == nil:
		_, _ = fmt.Fprintf(w, "已寫入本機帳本（ledger_version=%d），尚未上傳。需要上傳時請執行 kuramai sync --env %s。\n", r.LedgerVersion, c.env.val)
	case sync.Error != nil:
		_, _ = fmt.Fprintf(w, "本機帳本已匯入這批資料（ledger_version=%d），但快照沒有上傳完成。不得重複匯入，請改執行 kuramai sync --env %s。\n", r.LedgerVersion, c.env.val)
	default:
		_, _ = fmt.Fprintf(w, "已整批上傳快照 seq=%d（ledger_version=%d）。\n", sync.Seq, r.LedgerVersion)
	}
}

func decodeStrictJSON(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("JSON 尾端有多餘內容")
	}
	return nil
}

func readPreparedFile(path string) (preparedImportFile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return preparedImportFile{}, usageErrorf("讀取匯入檔 %s：%v", path, err)
	}
	raw = bytes.TrimPrefix(raw, utf8BOM)
	if !utf8.Valid(raw) {
		return preparedImportFile{}, usageErrorf("匯入檔不是有效的 UTF-8 編碼")
	}
	var envelope rawPreparedImportFile
	if err := decodeStrictJSON(raw, &envelope); err != nil {
		return preparedImportFile{}, usageErrorf("解析匯入檔 %s：%v", path, err)
	}
	if envelope.Version != preparedImportVersion {
		return preparedImportFile{}, usageErrorf("不支援的匯入檔版本 %d（預期 %d）", envelope.Version, preparedImportVersion)
	}
	txs := make([]preparedTransaction, len(envelope.Transactions))
	for i, rawTx := range envelope.Transactions {
		if err := decodeStrictJSON(rawTx, &txs[i]); err != nil {
			return preparedImportFile{}, usageErrorf("transactions[%d] 格式無效：%v", i+1, err)
		}
	}
	return preparedImportFile{
		Version:       envelope.Version,
		Subcategories: envelope.Subcategories,
		Merchants:     envelope.Merchants,
		Tags:          envelope.Tags,
		Transactions:  txs,
	}, nil
}

func collectNamedItems(section string, items []preparedNamedItem, existingIDs map[string]bool) ([]preparedNamedItem, error) {
	seen := make(map[string]bool, len(items))
	out := make([]preparedNamedItem, 0, len(items))
	for i, item := range items {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			return nil, usageErrorf("%s[%d] 缺少 id", section, i)
		}
		if seen[id] {
			return nil, usageErrorf("%s[%d] 重複 id：%s", section, i, id)
		}
		seen[id] = true
		existingIDs[id] = true
		out = append(out, preparedNamedItem{
			ID:   id,
			Name: strings.TrimSpace(item.Name),
		})
	}
	return out, nil
}

func buildPreparedPlan(pf preparedImportFile, existing rules.Settings) (*preparedPlan, error) {
	if len(pf.Transactions) == 0 {
		return nil, usageErrorf("匯入檔沒有任何交易")
	}

	catKind := make(map[string]rules.Kind, len(existing.Categories))
	for _, cat := range existing.Categories {
		catKind[cat.ID] = cat.Kind
	}
	subKind := make(map[string]rules.Kind, len(existing.Subcategories)+len(pf.Subcategories))
	for _, sub := range existing.Subcategories {
		subKind[sub.ID] = sub.Kind
	}
	seenNewSub := make(map[string]bool, len(pf.Subcategories))
	subcategories := make([]rules.Subcategory, 0, len(pf.Subcategories))
	for i, sub := range pf.Subcategories {
		id := strings.TrimSpace(sub.ID)
		if id == "" {
			return nil, usageErrorf("subcategories[%d] 缺少 id", i)
		}
		if seenNewSub[id] {
			return nil, usageErrorf("subcategories[%d] 重複 id：%s", i, id)
		}
		seenNewSub[id] = true
		catID := strings.TrimSpace(sub.CategoryID)
		expectedKind, ok := catKind[catID]
		if !ok {
			return nil, usageErrorf("subcategories[%d] (%s) 找不到主類別 %s", i, id, catID)
		}
		kind, err := parseMapKind(sub.Kind)
		if err != nil {
			return nil, usageErrorf("subcategories[%d] (%s)：%v", i, id, err)
		}
		if kind != expectedKind {
			return nil, usageErrorf("subcategories[%d] (%s) kind=%s 與主類別 %s (%s) 不符", i, id, kind, catID, expectedKind)
		}
		subKind[id] = kind
		subcategories = append(subcategories, rules.Subcategory{
			ID:         id,
			CategoryID: catID,
			Kind:       kind,
			Name:       strings.TrimSpace(sub.Name),
			Icon:       strings.TrimSpace(sub.Icon),
			Swatch:     sub.Swatch,
			SortOrder:  sub.SortOrder,
		})
	}

	knownMerchants := make(map[string]bool, len(existing.Merchants)+len(pf.Merchants))
	for _, m := range existing.Merchants {
		knownMerchants[m.ID] = true
	}
	namedMerchants, err := collectNamedItems("merchants", pf.Merchants, knownMerchants)
	if err != nil {
		return nil, err
	}
	merchants := make([]rules.Merchant, len(namedMerchants))
	for i, m := range namedMerchants {
		merchants[i] = rules.Merchant{ID: m.ID, Name: m.Name}
	}

	knownTags := make(map[string]bool, len(existing.Tags)+len(pf.Tags))
	for _, t := range existing.Tags {
		knownTags[t.ID] = true
	}
	namedTags, err := collectNamedItems("tags", pf.Tags, knownTags)
	if err != nil {
		return nil, err
	}
	tags := make([]rules.Tag, len(namedTags))
	for i, t := range namedTags {
		tags[i] = rules.Tag{ID: t.ID, Name: t.Name}
	}

	plan := &preparedPlan{
		subcategories: subcategories,
		merchants:     merchants,
		tags:          tags,
		rows:          make([]preparedRow, 0, len(pf.Transactions)),
	}
	for i, tx := range pf.Transactions {
		rowNum := i + 1
		dateStr, dayStart, err := parseSimpleAccountingDate(tx.Date)
		if err != nil {
			return nil, usageErrorf("transactions[%d] 交易日無效：%v", rowNum, err)
		}
		kind, err := parseMapKind(tx.Kind)
		if err != nil {
			return nil, usageErrorf("transactions[%d] 類型無效：%v", rowNum, err)
		}
		subID := strings.TrimSpace(tx.SubcategoryID)
		gotSubKind, ok := subKind[subID]
		if !ok {
			return nil, usageErrorf("transactions[%d] 找不到子類別 %q", rowNum, subID)
		}
		if gotSubKind != kind {
			return nil, usageErrorf("transactions[%d] 子類別 %q 類型為 %s，與交易類型 %s 不符", rowNum, subID, gotSubKind, kind)
		}
		amt, err := parsePreparedAmount(tx.Amount)
		if err != nil {
			return nil, usageErrorf("transactions[%d] 金額無效：%v", rowNum, err)
		}
		merchantID := strings.TrimSpace(tx.MerchantID)
		if merchantID != "" && !knownMerchants[merchantID] {
			return nil, usageErrorf("transactions[%d] 找不到店家 %q", rowNum, merchantID)
		}
		var tagIDs []string
		for _, rawTag := range tx.TagIDs {
			tid := strings.TrimSpace(rawTag)
			if tid == "" {
				return nil, usageErrorf("transactions[%d] 包含空白標籤 ID", rowNum)
			}
			if !knownTags[tid] {
				return nil, usageErrorf("transactions[%d] 找不到標籤 %q", rowNum, tid)
			}
			if !slices.Contains(tagIDs, tid) {
				tagIDs = append(tagIDs, tid)
			}
		}

		plan.rows = append(plan.rows, preparedRow{
			index:         rowNum,
			date:          dateStr,
			dayStartTW:    dayStart,
			kind:          kind,
			subcategoryID: subID,
			amount:        amt,
			item:          strings.TrimSpace(tx.Item),
			merchantID:    merchantID,
			tagIDs:        tagIDs,
			note:          strings.TrimSpace(tx.Note),
		})
		if kind == rules.KindExpense {
			plan.expenseCount++
			sum, ok := addInt64Checked(plan.expenseTotal, amt)
			if !ok {
				return nil, usageErrorf("transactions[%d] 支出合計超出範圍", rowNum)
			}
			plan.expenseTotal = sum
		} else {
			plan.incomeCount++
			sum, ok := addInt64Checked(plan.incomeTotal, amt)
			if !ok {
				return nil, usageErrorf("transactions[%d] 收入合計超出範圍", rowNum)
			}
			plan.incomeTotal = sum
		}
		if plan.earliestDate == "" || dateStr < plan.earliestDate {
			plan.earliestDate = dateStr
			plan.earliestDayStartTW = dayStart
		}
		if plan.latestDate == "" || dateStr > plan.latestDate {
			plan.latestDate = dateStr
		}
	}

	opening, ok := subInt64Checked(plan.expenseTotal, plan.incomeTotal)
	if !ok {
		return nil, usageErrorf("期初餘額計算超出範圍")
	}
	plan.openingAmount = opening

	slices.SortStableFunc(plan.rows, func(a, b preparedRow) int {
		return cmp.Compare(a.date, b.date)
	})

	return plan, nil
}

func addInt64Checked(a, b int64) (int64, bool) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, false
	}
	return a + b, true
}

func subInt64Checked(a, b int64) (int64, bool) {
	if (b < 0 && a > math.MaxInt64+b) || (b > 0 && a < math.MinInt64+b) {
		return 0, false
	}
	return a - b, true
}

func parsePreparedAmount(raw json.RawMessage) (int64, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0, fmt.Errorf("金額不能為空")
	}
	var s string
	if strings.HasPrefix(trimmed, "\"") {
		if err := json.Unmarshal(raw, &s); err != nil {
			return 0, err
		}
		s = strings.TrimSpace(s)
	} else {
		if _, err := strconv.ParseFloat(trimmed, 64); err != nil {
			return 0, fmt.Errorf("無法解析金額 %q", trimmed)
		}
		s = trimmed
	}
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = strings.TrimSpace(strings.TrimPrefix(s, "-"))
		if s == "" || strings.HasPrefix(s, "-") || strings.HasPrefix(s, "+") {
			return 0, fmt.Errorf("金額格式錯誤 %q", string(raw))
		}
	}
	mag, err := parseSimpleAccountingAmount(s)
	if err != nil {
		return 0, err
	}
	if neg {
		return -mag, nil
	}
	return mag, nil
}

func printPreparedPreview(w io.Writer, p cliproto.ImportPreparedPreview) {
	_, _ = fmt.Fprintf(w, "前處理匯入預覽：\n")
	_, _ = fmt.Fprintf(w, "  總筆數：%d（交易日範圍：%s ～ %s）\n", p.TransactionCount, p.StartDate, p.EndDate)
	_, _ = fmt.Fprintf(w, "  支出：%d 筆，合計 %s\n", p.ExpenseCount, formatMilli(p.ExpenseTotalMilli))
	_, _ = fmt.Fprintf(w, "  收入：%d 筆，合計 %s\n", p.IncomeCount, formatMilli(p.IncomeTotalMilli))
	_, _ = fmt.Fprintf(w, "  「簡單記帳」開帳日：%s，期初餘額：%s（匯入後餘額 0）\n", p.StartDate, formatMilli(p.OpeningBalanceMilli))
	_, _ = fmt.Fprintf(w, "  宣告設定：子類別 %d、店家 %d、標籤 %d\n", p.SubcategoryCount, p.MerchantCount, p.TagCount)
	_, _ = fmt.Fprintf(w, "  驗證狀態：已依預設設定完成離線格式與 rules 驗證（正式匯入時會再以帳本設定重驗）。\n")
}

type labeledChange struct {
	label  string
	change rules.Change
}

type preparedBatches struct {
	account            rules.PaymentAccount
	opening            rules.NewTransaction
	setupChanges       []labeledChange
	txChanges          []rules.NewTransaction
	importChanges      []rules.Change
	archiveChanges     []rules.Change
	addedSubcategories int
	addedMerchants     int
	addedTags          int
}

func (c *cli) buildPreparedBatches(set rules.Settings, plan *preparedPlan) (preparedBatches, error) {
	existingSub := make(map[string]rules.Subcategory, len(set.Subcategories))
	maxSubOrder := make(map[string]int, len(set.Categories))
	for _, sub := range set.Subcategories {
		existingSub[sub.ID] = sub
		if !sub.IsSystem && sub.SortOrder > maxSubOrder[sub.CategoryID] {
			maxSubOrder[sub.CategoryID] = sub.SortOrder
		}
	}
	existingTag := make(map[string]rules.Tag, len(set.Tags))
	for _, t := range set.Tags {
		existingTag[t.ID] = t
	}
	existingMerchant := make(map[string]rules.Merchant, len(set.Merchants))
	for _, m := range set.Merchants {
		existingMerchant[m.ID] = m
	}

	var setupChanges []labeledChange
	addedSub, addedTag, addedMerchant := 0, 0, 0
	for i, sub := range plan.subcategories {
		if prev, ok := existingSub[sub.ID]; ok {
			if sub.Icon != "" && !slices.Contains(rules.Icons, sub.Icon) {
				return preparedBatches{}, usageErrorf("subcategories[%d] (%s) 圖示無效：%q", i, sub.ID, sub.Icon)
			}
			if sub.Swatch < 1 || sub.Swatch > rules.SwatchCount {
				return preparedBatches{}, usageErrorf("subcategories[%d] (%s) 色票號碼無效：%d", i, sub.ID, sub.Swatch)
			}
			if prev.CategoryID != sub.CategoryID || prev.Kind != sub.Kind || prev.Name != sub.Name ||
				(sub.Icon != "" && prev.Icon != sub.Icon) || prev.Swatch != sub.Swatch {
				return preparedBatches{}, usageErrorf("subcategories[%d] (%s) 與帳本既有子類別設定衝突（既有：%s/%s）", i, sub.ID, prev.CategoryID, prev.Name)
			}
			continue
		}
		if sub.SortOrder <= 0 {
			maxSubOrder[sub.CategoryID]++
			sub.SortOrder = maxSubOrder[sub.CategoryID]
		}
		setupChanges = append(setupChanges, labeledChange{
			label:  fmt.Sprintf("subcategories[%d] (%s)", i, sub.ID),
			change: rules.SaveSubcategory{Subcategory: sub},
		})
		addedSub++
	}
	for i, tag := range plan.tags {
		if prev, ok := existingTag[tag.ID]; ok {
			if prev.Name != tag.Name {
				return preparedBatches{}, usageErrorf("tags[%d] (%s) 與帳本既有標籤名稱衝突（既有：%s）", i, tag.ID, prev.Name)
			}
			continue
		}
		setupChanges = append(setupChanges, labeledChange{
			label:  fmt.Sprintf("tags[%d] (%s)", i, tag.ID),
			change: rules.SaveTag{Tag: tag},
		})
		addedTag++
	}
	for i, m := range plan.merchants {
		if prev, ok := existingMerchant[m.ID]; ok {
			if prev.Name != m.Name {
				return preparedBatches{}, usageErrorf("merchants[%d] (%s) 與帳本既有店家名稱衝突（既有：%s）", i, m.ID, prev.Name)
			}
			continue
		}
		setupChanges = append(setupChanges, labeledChange{
			label:  fmt.Sprintf("merchants[%d] (%s)", i, m.ID),
			change: rules.SaveMerchant{Merchant: m},
		})
		addedMerchant++
	}

	maxOrder := 0
	for _, a := range set.PaymentAccounts {
		if a.SortOrder > maxOrder {
			maxOrder = a.SortOrder
		}
	}
	accountID, err := randomUUIDv4(c.d.rand)
	if err != nil {
		return preparedBatches{}, err
	}
	account := rules.PaymentAccount{
		ID:        accountID,
		Name:      "簡單記帳",
		Kind:      rules.AccountCash,
		Currency:  rules.HomeCurrency,
		Icon:      "wallet",
		SortOrder: maxOrder + 1,
		Archived:  false,
	}
	openingChange := rules.NewTransaction{
		TxID:      rules.OpeningTxID(account.ID),
		CreatedAt: plan.earliestDayStartTW.UTC(),
		Entry: rules.OpeningBalance{
			Date:             plan.earliestDate,
			PaymentAccountID: account.ID,
			Amount:           plan.openingAmount,
		},
	}

	importChanges := make([]rules.Change, 0, len(setupChanges)+2+len(plan.rows))
	for _, sc := range setupChanges {
		importChanges = append(importChanges, sc.change)
	}
	importChanges = append(importChanges, rules.SavePaymentAccount{Account: account}, openingChange)

	txChanges := make([]rules.NewTransaction, 0, len(plan.rows))
	dateCounts := make(map[string]int)
	for _, r := range plan.rows {
		seq := dateCounts[r.date]
		dateCounts[r.date] = seq + 1
		createdAt := r.dayStartTW.Add(time.Duration(seq) * time.Second).UTC()

		txID, err := randomUUIDv4(c.d.rand)
		if err != nil {
			return preparedBatches{}, err
		}
		nt := rules.NewTransaction{
			TxID:      txID,
			CreatedAt: createdAt,
			Entry:     buildPreparedEntry(r, account.ID),
		}
		txChanges = append(txChanges, nt)
		importChanges = append(importChanges, nt)
	}

	archived := account
	archived.Archived = true
	archiveChanges := []rules.Change{rules.SavePaymentAccount{Account: archived, AllowArchiveLast: true}}

	return preparedBatches{
		account:            account,
		opening:            openingChange,
		setupChanges:       setupChanges,
		txChanges:          txChanges,
		importChanges:      importChanges,
		archiveChanges:     archiveChanges,
		addedSubcategories: addedSub,
		addedMerchants:     addedMerchant,
		addedTags:          addedTag,
	}, nil
}

func buildPreparedEntry(r preparedRow, accountID string) rules.Entry {
	if r.kind == rules.KindIncome {
		return rules.Income{
			Date:             r.date,
			Item:             r.item,
			MerchantID:       r.merchantID,
			Note:             r.note,
			SubcategoryID:    r.subcategoryID,
			PaymentAccountID: accountID,
			Amount:           r.amount,
			Currency:         rules.HomeCurrency,
			TagIDs:           r.tagIDs,
		}
	}
	return rules.Expense{
		Date:             r.date,
		Item:             r.item,
		MerchantID:       r.merchantID,
		Note:             r.note,
		SubcategoryID:    r.subcategoryID,
		PaymentAccountID: accountID,
		PaymentMethod:    rules.MethodCash,
		Amount:           r.amount,
		Currency:         rules.HomeCurrency,
		TagIDs:           r.tagIDs,
	}
}

func (b preparedBatches) describeFailure(set rules.Settings, plan *preparedPlan, now time.Time, prefix string, cause error) error {
	l := rules.NewLedger(0, set)
	for _, sc := range b.setupChanges {
		commit, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{sc.change}, Now: now})
		if err != nil {
			return fmt.Errorf("%s（%s）：%w", prefix, sc.label, err)
		}
		l = l.Apply(commit, 0)
	}
	acctCommit, err := l.Assemble(rules.AssembleInput{
		Changes: []rules.Change{rules.SavePaymentAccount{Account: b.account}, b.opening},
		Now:     now,
	})
	if err != nil {
		return fmt.Errorf("%s（建立帳戶與期初餘額）：%w", prefix, err)
	}
	l = l.Apply(acctCommit, 0)

	wctx := rules.WriteContext{
		OpeningDates: map[string]string{b.account.ID: plan.earliestDate},
	}
	seenIDs := map[string]bool{b.opening.TxID: true}
	for i, nt := range b.txChanges {
		if seenIDs[nt.TxID] {
			return fmt.Errorf("%s（第 %d 筆交易）：%w", prefix, plan.rows[i].index, cause)
		}
		seenIDs[nt.TxID] = true
		if _, err := l.Assemble(rules.AssembleInput{
			Changes: []rules.Change{nt},
			Now:     now,
			Ctx:     wctx,
		}); err != nil {
			return fmt.Errorf("%s（第 %d 筆交易）：%w", prefix, plan.rows[i].index, err)
		}
	}
	return fmt.Errorf("%s：%w", prefix, cause)
}
