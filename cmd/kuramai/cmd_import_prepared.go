package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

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

type preparedSubcategory struct {
	ID         string `json:"id"`
	CategoryID string `json:"category_id"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Icon       string `json:"icon"`
	Swatch     int    `json:"swatch"`
	SortOrder  int    `json:"sort_order"`
}

type preparedMerchant struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type preparedTag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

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
	earliestDate       string
	earliestDayStartTW time.Time
	latestDate         string
}

func (p *preparedPlan) openingAmount() int64 {
	return p.expenseTotal - p.incomeTotal
}

func (c *cli) runImportPrepared(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai import prepared")
	filePath := fs.String("file", "", "前處理匯入 JSON 檔案路徑（必填）")
	preview := fs.Bool("preview", false, "只預覽筆數、合計與設定摘要，不寫入帳本")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(*filePath) == "" {
		return usageErrorf("import prepared 必須提供 --file <json>")
	}

	raw, err := readPreparedFile(*filePath)
	if err != nil {
		return err
	}

	if *preview {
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
		if _, err := l.Assemble(rules.AssembleInput{Changes: batches.batch1, Now: now}); err != nil {
			if idx, ok := batches.findFailingPreparedRow(defaults, plan, now); ok {
				return fmt.Errorf("預覽驗證失敗（第 %d 筆交易）：%w", idx, err)
			}
			return fmt.Errorf("預覽驗證失敗：%w", err)
		}
		c.printPreparedPreview(plan)
		return nil
	}

	if err := c.requirePaired(); err != nil {
		return err
	}

	ec, err := c.openEnvMaybePull(ctx, true)
	if err != nil {
		return err
	}
	defer ec.close()

	live, err := ec.store.RecentTransactions(ctx, "", 1)
	if err != nil {
		return err
	}
	if len(live) > 0 {
		return fmt.Errorf("帳本已有存活非期初交易，拒絕匯入前處理資料")
	}

	set, err := ec.store.Settings(ctx)
	if err != nil {
		return err
	}
	plan, err := buildPreparedPlan(raw, set)
	if err != nil {
		return err
	}

	backupPath, err := c.backupLocalDB(ctx, ec)
	if err != nil {
		return err
	}

	batches, err := c.buildPreparedBatches(set, plan)
	if err != nil {
		return err
	}

	now := c.d.now()
	res, err := ec.store.CommitSequence(ctx, [][]rules.Change{batches.batch1, batches.batch2}, now, rules.Rates{})
	if err != nil {
		if idx, ok := batches.findFailingPreparedRow(set, plan, now); ok {
			return fmt.Errorf("第 %d 筆交易匯入失敗（已回滾）：%w", idx, err)
		}
		return fmt.Errorf("原子匯入失敗（已回滾）：%w", err)
	}

	pushRes, err := ec.coord.Push(ctx)
	if err != nil {
		c.hintIfDiverged(ec, err)
		return err
	}

	_, _ = fmt.Fprintf(c.d.stdout, "已匯入 %d 筆交易（支出 %d 筆合計 %s；收入 %d 筆合計 %s）至已封存帳戶「簡單記帳」，期初餘額 %s，餘額 0。\n",
		len(plan.rows), plan.expenseCount, formatMilli(plan.expenseTotal), plan.incomeCount, formatMilli(plan.incomeTotal), formatMilli(plan.openingAmount()))
	_, _ = fmt.Fprintf(c.d.stdout, "已新增設定：子類別 %d、店家 %d、標籤 %d。\n",
		batches.addedSubcategories, batches.addedMerchants, batches.addedTags)
	_, _ = fmt.Fprintf(c.d.stdout, "本機備份：%s\n", backupPath)
	_, _ = fmt.Fprintf(c.d.stdout, "已整批上傳快照 seq=%d（ledger_version=%d）。\n", pushRes.Seq, res.LedgerVersion)
	return nil
}

func readPreparedFile(path string) (preparedImportFile, error) {
	raw, err := readFileTrimBOM(path)
	if err != nil {
		return preparedImportFile{}, fmt.Errorf("讀取匯入檔 %s：%w", path, err)
	}
	var pf preparedImportFile
	if err := json.Unmarshal(raw, &pf); err != nil {
		return preparedImportFile{}, usageErrorf("解析匯入檔 %s：%v", path, err)
	}
	if pf.Version != preparedImportVersion {
		return preparedImportFile{}, usageErrorf("不支援的匯入檔版本 %d（預期 %d）", pf.Version, preparedImportVersion)
	}
	return pf, nil
}

func readFileTrimBOM(path string) ([]byte, error) {
	raw, err := readOSFile(path)
	if err != nil {
		return nil, err
	}
	return bytes.TrimPrefix(raw, utf8BOM), nil
}

func buildPreparedPlan(pf preparedImportFile, existing rules.Settings) (*preparedPlan, error) {
	if len(pf.Transactions) == 0 {
		return nil, usageErrorf("匯入檔沒有任何交易紀錄")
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
			return nil, usageErrorf("subcategories 重複 id：%s", id)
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
	seenNewMerchant := make(map[string]bool, len(pf.Merchants))
	merchants := make([]rules.Merchant, 0, len(pf.Merchants))
	for i, m := range pf.Merchants {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			return nil, usageErrorf("merchants[%d] 缺少 id", i)
		}
		if seenNewMerchant[id] {
			return nil, usageErrorf("merchants 重複 id：%s", id)
		}
		seenNewMerchant[id] = true
		knownMerchants[id] = true
		merchants = append(merchants, rules.Merchant{
			ID:   id,
			Name: strings.TrimSpace(m.Name),
		})
	}

	knownTags := make(map[string]bool, len(existing.Tags)+len(pf.Tags))
	for _, t := range existing.Tags {
		knownTags[t.ID] = true
	}
	seenNewTag := make(map[string]bool, len(pf.Tags))
	tags := make([]rules.Tag, 0, len(pf.Tags))
	for i, t := range pf.Tags {
		id := strings.TrimSpace(t.ID)
		if id == "" {
			return nil, usageErrorf("tags[%d] 缺少 id", i)
		}
		if seenNewTag[id] {
			return nil, usageErrorf("tags 重複 id：%s", id)
		}
		seenNewTag[id] = true
		knownTags[id] = true
		tags = append(tags, rules.Tag{
			ID:   id,
			Name: strings.TrimSpace(t.Name),
		})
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
			return nil, usageErrorf("transactions[%d] 日期無效：%v", rowNum, err)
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
				continue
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
			plan.expenseTotal += amt
		} else {
			plan.incomeCount++
			plan.incomeTotal += amt
		}
		if plan.earliestDate == "" || dateStr < plan.earliestDate {
			plan.earliestDate = dateStr
			plan.earliestDayStartTW = dayStart
		}
		if plan.latestDate == "" || dateStr > plan.latestDate {
			plan.latestDate = dateStr
		}
	}

	slices.SortStableFunc(plan.rows, func(a, b preparedRow) int {
		return cmp.Compare(a.date, b.date)
	})

	return plan, nil
}

func parsePreparedAmount(raw json.RawMessage) (int64, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0, fmt.Errorf("金額不能為空")
	}
	if strings.HasPrefix(trimmed, "\"") {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return 0, err
		}
		return parseSimpleAccountingAmount(s)
	}
	if _, err := strconv.ParseFloat(trimmed, 64); err != nil {
		return 0, fmt.Errorf("無法解析金額 %q", trimmed)
	}
	return parseSimpleAccountingAmount(trimmed)
}

func (c *cli) printPreparedPreview(p *preparedPlan) {
	_, _ = fmt.Fprintf(c.d.stdout, "前處理匯入預覽：\n")
	_, _ = fmt.Fprintf(c.d.stdout, "  總筆數：%d（日期範圍：%s ～ %s）\n", len(p.rows), p.earliestDate, p.latestDate)
	_, _ = fmt.Fprintf(c.d.stdout, "  支出：%d 筆，合計 %s\n", p.expenseCount, formatMilli(p.expenseTotal))
	_, _ = fmt.Fprintf(c.d.stdout, "  收入：%d 筆，合計 %s\n", p.incomeCount, formatMilli(p.incomeTotal))
	_, _ = fmt.Fprintf(c.d.stdout, "  「簡單記帳」開帳日：%s，期初餘額：%s（匯入後餘額 0）\n", p.earliestDate, formatMilli(p.openingAmount()))
	_, _ = fmt.Fprintf(c.d.stdout, "  宣告設定：子類別 %d、店家 %d、標籤 %d\n", len(p.subcategories), len(p.merchants), len(p.tags))
	_, _ = fmt.Fprintf(c.d.stdout, "  驗證狀態：格式與設定參照全部正常，可執行正式匯入。\n")
}

type preparedBatches struct {
	account            rules.PaymentAccount
	opening            rules.NewTransaction
	setupChanges       []rules.Change
	txChanges          []rules.NewTransaction
	batch1             []rules.Change
	batch2             []rules.Change
	addedSubcategories int
	addedMerchants     int
	addedTags          int
}

func (c *cli) buildPreparedBatches(set rules.Settings, plan *preparedPlan) (preparedBatches, error) {
	existingSub := make(map[string]bool, len(set.Subcategories))
	maxSubOrder := make(map[string]int, len(set.Categories))
	for _, sub := range set.Subcategories {
		existingSub[sub.ID] = true
		if !sub.IsSystem && sub.SortOrder > maxSubOrder[sub.CategoryID] {
			maxSubOrder[sub.CategoryID] = sub.SortOrder
		}
	}
	existingTag := make(map[string]bool, len(set.Tags))
	for _, t := range set.Tags {
		existingTag[t.ID] = true
	}
	existingMerchant := make(map[string]bool, len(set.Merchants))
	for _, m := range set.Merchants {
		existingMerchant[m.ID] = true
	}

	var setupChanges []rules.Change
	addedSub, addedTag, addedMerchant := 0, 0, 0
	for _, sub := range plan.subcategories {
		if existingSub[sub.ID] {
			continue
		}
		if sub.SortOrder <= 0 {
			maxSubOrder[sub.CategoryID]++
			sub.SortOrder = maxSubOrder[sub.CategoryID]
		}
		setupChanges = append(setupChanges, rules.SaveSubcategory{Subcategory: sub})
		addedSub++
	}
	for _, tag := range plan.tags {
		if existingTag[tag.ID] {
			continue
		}
		setupChanges = append(setupChanges, rules.SaveTag{Tag: tag})
		addedTag++
	}
	for _, m := range plan.merchants {
		if existingMerchant[m.ID] {
			continue
		}
		setupChanges = append(setupChanges, rules.SaveMerchant{Merchant: m})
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
			Amount:           plan.openingAmount(),
		},
	}

	batch1 := make([]rules.Change, 0, len(setupChanges)+2+len(plan.rows))
	batch1 = append(batch1, setupChanges...)
	batch1 = append(batch1, rules.SavePaymentAccount{Account: account}, openingChange)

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
		var entry rules.Entry
		switch r.kind {
		case rules.KindExpense:
			entry = rules.Expense{
				Date:             r.date,
				Item:             r.item,
				MerchantID:       r.merchantID,
				Note:             r.note,
				SubcategoryID:    r.subcategoryID,
				PaymentAccountID: account.ID,
				PaymentMethod:    rules.MethodCash,
				Amount:           r.amount,
				Currency:         rules.HomeCurrency,
				TagIDs:           r.tagIDs,
			}
		case rules.KindIncome:
			entry = rules.Income{
				Date:             r.date,
				Item:             r.item,
				MerchantID:       r.merchantID,
				Note:             r.note,
				SubcategoryID:    r.subcategoryID,
				PaymentAccountID: account.ID,
				Amount:           r.amount,
				Currency:         rules.HomeCurrency,
				TagIDs:           r.tagIDs,
			}
		}
		nt := rules.NewTransaction{
			TxID:      txID,
			CreatedAt: createdAt,
			Entry:     entry,
		}
		txChanges = append(txChanges, nt)
		batch1 = append(batch1, nt)
	}

	archived := account
	archived.Archived = true
	batch2 := []rules.Change{rules.SavePaymentAccount{Account: archived, AllowArchiveLast: true}}

	return preparedBatches{
		account:            account,
		opening:            openingChange,
		setupChanges:       setupChanges,
		txChanges:          txChanges,
		batch1:             batch1,
		batch2:             batch2,
		addedSubcategories: addedSub,
		addedMerchants:     addedMerchant,
		addedTags:          addedTag,
	}, nil
}

func (b preparedBatches) findFailingPreparedRow(set rules.Settings, plan *preparedPlan, now time.Time) (int, bool) {
	l := rules.NewLedger(0, set)
	setupChanges := make([]rules.Change, 0, len(b.setupChanges)+2)
	setupChanges = append(setupChanges, b.setupChanges...)
	setupChanges = append(setupChanges, rules.SavePaymentAccount{Account: b.account}, b.opening)
	setup, err := l.Assemble(rules.AssembleInput{Changes: setupChanges, Now: now})
	if err != nil {
		return 0, false
	}
	l = l.Apply(setup, 0)

	wctx := rules.WriteContext{
		OpeningDates: map[string]string{b.account.ID: plan.earliestDate},
	}
	seenIDs := map[string]bool{b.opening.TxID: true}
	for i, nt := range b.txChanges {
		if seenIDs[nt.TxID] {
			return plan.rows[i].index, true
		}
		seenIDs[nt.TxID] = true
		if _, err := l.Assemble(rules.AssembleInput{
			Changes: []rules.Change{nt},
			Now:     now,
			Ctx:     wctx,
		}); err != nil {
			return plan.rows[i].index, true
		}
	}
	return 0, false
}
