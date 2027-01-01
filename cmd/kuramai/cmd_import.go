package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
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

var (
	utf8BOM    = []byte{0xEF, 0xBB, 0xBF}
	taipeiZone = time.FixedZone("Asia/Taipei", 8*60*60)
)

var requiredSimpleAccountingColumns = []string{
	"日期",
	"時間",
	"類型",
	"大分類",
	"小分類",
	"細分類",
	"金額",
	"備註",
}

type simpleAccountingMapFile struct {
	Mappings []simpleAccountingMapping `json:"mappings"`
}

type simpleAccountingMapping struct {
	Kind          string `json:"kind"`
	Major         string `json:"major"`
	Minor         string `json:"minor"`
	Detail        string `json:"detail"`
	SubcategoryID string `json:"subcategory_id"`
}

type simpleAccountingKey struct {
	Kind   rules.Kind
	Major  string
	Minor  string
	Detail string
}

func compareCategoryKey(a, b simpleAccountingKey) int {
	return cmp.Or(
		strings.Compare(string(a.Kind), string(b.Kind)),
		strings.Compare(a.Major, b.Major),
		strings.Compare(a.Minor, b.Minor),
		strings.Compare(a.Detail, b.Detail),
	)
}

func (k simpleAccountingKey) label() string {
	return fmt.Sprintf("[%s] %s / %s / %s", kindLabel(k.Kind), k.Major, k.Minor, k.Detail)
}

func (k simpleAccountingKey) proto() cliproto.SimpleCategory {
	return cliproto.SimpleCategory{Kind: string(k.Kind), Major: k.Major, Minor: k.Minor, Detail: k.Detail}
}

type simpleAccountingRow struct {
	line       int
	date       string
	dayStartTW time.Time
	kind       rules.Kind
	key        simpleAccountingKey
	amount     int64
	item       string
}

type unmappedEntry struct {
	key   simpleAccountingKey
	count int
}

type multiMappedEntry struct {
	key    simpleAccountingKey
	subIDs []string
	count  int
}

type importTotals struct {
	expenseCount       int
	expenseTotal       int64
	incomeCount        int
	incomeTotal        int64
	earliestDate       string
	earliestDayStartTW time.Time
	latestDate         string
}

func (t importTotals) importSummary(openingAmount int64) cliproto.ImportSummary {
	return cliproto.ImportSummary{
		ExpenseCount:        t.expenseCount,
		ExpenseTotalMilli:   t.expenseTotal,
		IncomeCount:         t.incomeCount,
		IncomeTotalMilli:    t.incomeTotal,
		OpeningBalanceMilli: openingAmount,
		StartDate:           t.earliestDate,
		EndDate:             t.latestDate,
	}
}

type simpleAccountingPlan struct {
	importTotals
	rows        []simpleAccountingRow
	subcatByRow []string
	unmapped    []unmappedEntry
	multiMapped []multiMappedEntry
}

func (p *simpleAccountingPlan) openingAmount() int64 {
	return p.expenseTotal - p.incomeTotal
}

func (p *simpleAccountingPlan) summary() cliproto.SimpleAccountingSummary {
	return cliproto.SimpleAccountingSummary{
		Count:         len(p.rows),
		ImportSummary: p.importSummary(p.openingAmount()),
	}
}

func (p *simpleAccountingPlan) preview() cliproto.SimpleAccountingPreview {
	res := cliproto.SimpleAccountingPreview{
		SimpleAccountingSummary: p.summary(),
		Unmapped:                make([]cliproto.UnmappedSimpleCategory, len(p.unmapped)),
		MultiMapped:             make([]cliproto.MultiMappedSimpleCategory, len(p.multiMapped)),
	}
	for i, u := range p.unmapped {
		res.Unmapped[i] = cliproto.UnmappedSimpleCategory{SimpleCategory: u.key.proto(), Count: u.count}
	}
	for i, m := range p.multiMapped {
		res.MultiMapped[i] = cliproto.MultiMappedSimpleCategory{SimpleCategory: m.key.proto(), SubcategoryIDs: m.subIDs, Count: m.count}
	}
	return res
}

func (p *simpleAccountingPlan) hasMappingIssues() bool {
	return len(p.unmapped) > 0 || len(p.multiMapped) > 0
}

func (c *cli) runImport(ctx context.Context, args []string) error {
	rest, help, err := c.consumeLeadingGlobals(args)
	if err != nil {
		return err
	}
	if help {
		_, _ = fmt.Fprintln(c.d.stdout, "用法：")
		_, _ = fmt.Fprintln(c.d.stdout, "  kuramai import simple-accounting --env prod|test --file <csv> --map <json> [--preview | --sync]")
		_, _ = fmt.Fprintln(c.d.stdout, "  kuramai import prepared --env prod|test --file <json> [--preview | --sync]")
		return flag.ErrHelp
	}
	if len(rest) == 0 {
		return usageErrorf("import 必須指定子指令：simple-accounting 或 prepared")
	}
	switch rest[0] {
	case "simple-accounting":
		return c.runImportSimpleAccounting(ctx, rest[1:])
	case "prepared":
		return c.runImportPrepared(ctx, rest[1:])
	default:
		return usageErrorf("import 只支援 simple-accounting 或 prepared，收到 %q", rest[0])
	}
}

type importMode struct {
	preview bool
	sync    bool
}

func addImportModeFlags(fs *flag.FlagSet, previewUsage string) *importMode {
	mode := &importMode{}
	fs.BoolVar(&mode.preview, "preview", false, previewUsage)
	fs.BoolVar(&mode.sync, "sync", false, "匯入前先拉取雲端快照，匯入後上傳（預設只寫本機，不得與 --preview 同時傳入）")
	return mode
}

func (c *cli) parseImportFlags(fs *flag.FlagSet, args []string, mode *importMode) error {
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	if mode.preview && mode.sync {
		return usageErrorf("--preview 不得與 --sync 同時傳入")
	}
	return nil
}

func printImportSummary(w io.Writer, count int, s cliproto.ImportSummary) {
	_, _ = fmt.Fprintf(w, "已匯入 %d 筆交易（支出 %d 筆合計 %s；收入 %d 筆合計 %s）至已封存帳戶「簡單記帳」，期初餘額 %s，餘額 0。\n",
		count, s.ExpenseCount, formatMilli(s.ExpenseTotalMilli), s.IncomeCount, formatMilli(s.IncomeTotalMilli), formatMilli(s.OpeningBalanceMilli))
}

func (c *cli) printImportStatus(w io.Writer, backupPath string, ledgerVersion int64, sync *cliproto.SyncResult) {
	_, _ = fmt.Fprintf(w, "本機備份：%s\n", backupPath)
	_, _ = fmt.Fprintf(w, "%s（ledger_version=%d）。\n", uploadStatus(sync), ledgerVersion)
	if sync == nil || !sync.Uploaded {
		_, _ = fmt.Fprintf(w, "不得重複匯入。需要上傳時請執行 kuramai sync --env %s。\n", c.env.val)
	}
}

func (c *cli) runImportSimpleAccounting(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai import simple-accounting")
	filePath := fs.String("file", "", "簡單記帳 CSV 檔案路徑（必填）")
	mapPath := fs.String("map", "", "分類對應 JSON 檔案路徑（必填）")
	mode := addImportModeFlags(fs, "只預覽筆數、合計與分類對應問題，不寫入帳本")
	if err := c.parseImportFlags(fs, args, mode); err != nil {
		return err
	}
	if strings.TrimSpace(*filePath) == "" || strings.TrimSpace(*mapPath) == "" {
		return usageErrorf("import simple-accounting 必須同時提供 --file <csv> 與 --map <json>")
	}

	mapping, err := loadSimpleAccountingMap(*mapPath)
	if err != nil {
		return err
	}
	rows, err := parseSimpleAccountingCSV(*filePath)
	if err != nil {
		return err
	}
	plan := buildSimpleAccountingPlan(rows, mapping)

	if mode.preview {
		c.emit(result{data: plan.preview(), text: func(w io.Writer) { c.printSimpleAccountingPreview(w, plan) }})
		return nil
	}
	if plan.hasMappingIssues() {
		return mappingIssuesError(plan)
	}
	return runWrite(ctx, c, mode.sync, func(version int64) cliproto.SimpleAccountingImport {
		return cliproto.SimpleAccountingImport{LedgerVersion: version}
	}, func(ctx context.Context, ec *envContext) (cliproto.SimpleAccountingImport, error) {
		return c.importSimpleAccounting(ctx, ec, plan)
	}, c.printSimpleAccountingImport)
}

func (c *cli) importSimpleAccounting(ctx context.Context, ec *envContext, plan *simpleAccountingPlan) (cliproto.SimpleAccountingImport, error) {
	var none cliproto.SimpleAccountingImport
	live, err := ec.store.RecentTransactions(ctx, "", 1)
	if err != nil {
		return none, err
	}
	if len(live) > 0 {
		return none, fmt.Errorf("帳本已有存活非期初交易，拒絕匯入簡單記帳 CSV")
	}

	set, err := ec.store.Settings(ctx)
	if err != nil {
		return none, err
	}

	backupPath, err := c.backupLocalDB(ctx, ec)
	if err != nil {
		return none, err
	}

	batches, err := c.buildImportBatches(set, plan)
	if err != nil {
		return none, err
	}

	now := c.d.now()
	res, err := ec.store.CommitSequence(ctx, [][]rules.Change{batches.batch1, batches.batch2}, now, rules.Rates{})
	if err != nil {
		if line, ok := batches.findFailingRow(set, plan, now); ok {
			return none, fmt.Errorf("第 %d 列匯入失敗（已回滾）：%w", line, err)
		}
		return none, fmt.Errorf("原子匯入失敗（已回滾）：%w", err)
	}
	return cliproto.SimpleAccountingImport{
		SimpleAccountingSummary: plan.summary(),
		BackupPath:              backupPath,
		LedgerVersion:           res.LedgerVersion,
	}, nil
}

func (c *cli) printSimpleAccountingImport(w io.Writer, data cliproto.SimpleAccountingImport, sync *cliproto.SyncResult) {
	printImportSummary(w, data.Count, data.ImportSummary)
	c.printImportStatus(w, data.BackupPath, data.LedgerVersion, sync)
}

func (c *cli) backupLocalDB(ctx context.Context, ec *envContext) (string, error) {
	raw, _, err := ec.store.SnapshotBytes(ctx)
	if err != nil {
		return "", fmt.Errorf("備份本機資料庫：%w", err)
	}
	stamp := c.d.now().UTC().Format("20060102T150405.000000000Z")
	backupPath := fmt.Sprintf("%s.import.%s.bak", ec.dbPath, stamp)
	if err := os.WriteFile(backupPath, raw, 0o600); err != nil {
		return "", fmt.Errorf("寫入本機備份檔 %s：%w", backupPath, err)
	}
	return backupPath, nil
}

type simpleAccountingBatches struct {
	account   rules.PaymentAccount
	opening   rules.NewTransaction
	txChanges []rules.NewTransaction
	batch1    []rules.Change
	batch2    []rules.Change
}

func (c *cli) buildImportBatches(set rules.Settings, plan *simpleAccountingPlan) (simpleAccountingBatches, error) {
	maxOrder := 0
	for _, a := range set.PaymentAccounts {
		if a.SortOrder > maxOrder {
			maxOrder = a.SortOrder
		}
	}
	accountID, err := randomUUIDv4(c.d.rand)
	if err != nil {
		return simpleAccountingBatches{}, err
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

	batch1 := make([]rules.Change, 0, 2+len(plan.rows))
	batch1 = append(batch1, rules.SavePaymentAccount{Account: account}, openingChange)

	txChanges := make([]rules.NewTransaction, 0, len(plan.rows))
	dateCounts := make(map[string]int)
	for i, r := range plan.rows {
		seq := dateCounts[r.date]
		dateCounts[r.date] = seq + 1
		createdAt := r.dayStartTW.Add(time.Duration(seq) * time.Second).UTC()

		txID, err := randomUUIDv4(c.d.rand)
		if err != nil {
			return simpleAccountingBatches{}, err
		}
		var entry rules.Entry
		switch r.kind {
		case rules.KindExpense:
			entry = rules.Expense{
				Date:             r.date,
				Item:             r.item,
				SubcategoryID:    plan.subcatByRow[i],
				PaymentAccountID: account.ID,
				PaymentMethod:    rules.MethodCash,
				Amount:           r.amount,
				Currency:         rules.HomeCurrency,
			}
		case rules.KindIncome:
			entry = rules.Income{
				Date:             r.date,
				Item:             r.item,
				SubcategoryID:    plan.subcatByRow[i],
				PaymentAccountID: account.ID,
				Amount:           r.amount,
				Currency:         rules.HomeCurrency,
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

	return simpleAccountingBatches{
		account:   account,
		opening:   openingChange,
		txChanges: txChanges,
		batch1:    batch1,
		batch2:    batch2,
	}, nil
}

func (b simpleAccountingBatches) findFailingRow(set rules.Settings, plan *simpleAccountingPlan, now time.Time) (int, bool) {
	l := rules.NewLedger(0, set)
	setup, err := l.Assemble(rules.AssembleInput{
		Changes: []rules.Change{rules.SavePaymentAccount{Account: b.account}, b.opening},
		Now:     now,
	})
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
			return plan.rows[i].line, true
		}
		seenIDs[nt.TxID] = true
		if _, err := l.Assemble(rules.AssembleInput{
			Changes: []rules.Change{nt},
			Now:     now,
			Ctx:     wctx,
		}); err != nil {
			return plan.rows[i].line, true
		}
	}
	return 0, false
}

func mappingIssuesError(p *simpleAccountingPlan) error {
	var b strings.Builder
	b.WriteString("分類對應不完整，拒絕寫入帳本：\n")
	writeMappingIssues(&b, p)
	return usageErrorf("%s", strings.TrimRight(b.String(), "\n"))
}

func writeMappingIssues(w io.Writer, p *simpleAccountingPlan) {
	if len(p.unmapped) > 0 {
		_, _ = fmt.Fprintf(w, "漏對分類（%d 種）：\n", len(p.unmapped))
		for _, u := range p.unmapped {
			_, _ = fmt.Fprintf(w, "  - %s（%d 筆）\n", u.key.label(), u.count)
		}
	}
	if len(p.multiMapped) > 0 {
		_, _ = fmt.Fprintf(w, "多重對應分類（%d 種）：\n", len(p.multiMapped))
		for _, m := range p.multiMapped {
			_, _ = fmt.Fprintf(w, "  - %s → %s（%d 筆）\n", m.key.label(), strings.Join(m.subIDs, ", "), m.count)
		}
	}
}

func loadSimpleAccountingMap(path string) (map[simpleAccountingKey][]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, usageErrorf("讀取對應檔 %s：%v", path, err)
	}
	raw = bytes.TrimPrefix(raw, utf8BOM)
	var mf simpleAccountingMapFile
	if err := json.Unmarshal(raw, &mf); err != nil {
		return nil, usageErrorf("解析對應檔 %s：%v", path, err)
	}
	byKey := make(map[simpleAccountingKey][]string, len(mf.Mappings))
	for i, m := range mf.Mappings {
		kind, err := parseMapKind(m.Kind)
		if err != nil {
			return nil, usageErrorf("對應檔第 %d 筆：%v", i+1, err)
		}
		subID := strings.TrimSpace(m.SubcategoryID)
		if subID == "" {
			return nil, usageErrorf("對應檔第 %d 筆缺少 subcategory_id", i+1)
		}
		key := simpleAccountingKey{
			Kind:   kind,
			Major:  strings.TrimSpace(m.Major),
			Minor:  strings.TrimSpace(m.Minor),
			Detail: strings.TrimSpace(m.Detail),
		}
		if !slices.Contains(byKey[key], subID) {
			byKey[key] = append(byKey[key], subID)
		}
	}
	for k := range byKey {
		slices.Sort(byKey[k])
	}
	return byKey, nil
}

func parseMapKind(raw string) (rules.Kind, error) {
	switch strings.TrimSpace(raw) {
	case string(rules.KindExpense):
		return rules.KindExpense, nil
	case string(rules.KindIncome):
		return rules.KindIncome, nil
	default:
		return "", fmt.Errorf("kind 只接受 expense 或 income，收到 %q", raw)
	}
}

func parseSimpleAccountingCSV(path string) ([]simpleAccountingRow, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, usageErrorf("讀取 CSV %s：%v", path, err)
	}
	raw = bytes.TrimPrefix(raw, utf8BOM)
	if !utf8.Valid(raw) {
		return nil, usageErrorf("CSV %s 不是有效的 UTF-8 編碼", path)
	}

	r := csv.NewReader(bytes.NewReader(raw))
	header, err := r.Read()
	if errors.Is(err, io.EOF) {
		return nil, usageErrorf("CSV %s 沒有表頭列", path)
	}
	if err != nil {
		return nil, usageErrorf("讀取 CSV 表頭失敗：%v", err)
	}
	colIdx, err := indexSimpleAccountingHeader(header)
	if err != nil {
		return nil, err
	}

	var rows []simpleAccountingRow
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				return nil, usageErrorf("CSV 第 %d 列格式錯誤：%v", pe.Line, pe.Err)
			}
			return nil, usageErrorf("讀取 CSV 失敗：%v", err)
		}
		line, _ := r.FieldPos(0)
		row, err := parseSimpleAccountingRow(line, rec, colIdx)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, usageErrorf("CSV %s 沒有任何交易列", path)
	}
	return rows, nil
}

func indexSimpleAccountingHeader(header []string) (map[string]int, error) {
	required := make(map[string]bool, len(requiredSimpleAccountingColumns))
	for _, col := range requiredSimpleAccountingColumns {
		required[col] = true
	}
	idx := make(map[string]int, len(requiredSimpleAccountingColumns))
	for i, cell := range header {
		name := strings.TrimSpace(cell)
		if !required[name] {
			continue
		}
		if _, dup := idx[name]; dup {
			return nil, usageErrorf("CSV 表頭重複出現必填欄位：%s", name)
		}
		idx[name] = i
	}
	var missing []string
	for _, col := range requiredSimpleAccountingColumns {
		if _, ok := idx[col]; !ok {
			missing = append(missing, col)
		}
	}
	if len(missing) > 0 {
		return nil, usageErrorf("CSV 表頭缺少必填欄位：%s", strings.Join(missing, "、"))
	}
	return idx, nil
}

func parseSimpleAccountingRow(line int, rec []string, col map[string]int) (simpleAccountingRow, error) {
	normDate, dayStartTW, err := parseSimpleAccountingDate(rec[col["日期"]])
	if err != nil {
		return simpleAccountingRow{}, usageErrorf("第 %d 列「日期」欄錯誤：%v", line, err)
	}
	kind, err := parseSimpleAccountingKind(rec[col["類型"]])
	if err != nil {
		return simpleAccountingRow{}, usageErrorf("第 %d 列類型錯誤：%v", line, err)
	}
	amount, err := parseSimpleAccountingAmount(rec[col["金額"]])
	if err != nil {
		return simpleAccountingRow{}, usageErrorf("第 %d 列金額錯誤：%v", line, err)
	}
	key := simpleAccountingKey{
		Kind:   kind,
		Major:  strings.TrimSpace(rec[col["大分類"]]),
		Minor:  strings.TrimSpace(rec[col["小分類"]]),
		Detail: strings.TrimSpace(rec[col["細分類"]]),
	}
	return simpleAccountingRow{
		line:       line,
		date:       normDate,
		dayStartTW: dayStartTW,
		kind:       kind,
		key:        key,
		amount:     amount,
		item:       rec[col["備註"]],
	}, nil
}

func parseSimpleAccountingDate(raw string) (string, time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", time.Time{}, fmt.Errorf("交易日不得為空")
	}
	var sep string
	switch {
	case strings.Contains(s, "-") && !strings.Contains(s, "/"):
		sep = "-"
	case strings.Contains(s, "/") && !strings.Contains(s, "-"):
		sep = "/"
	default:
		return "", time.Time{}, fmt.Errorf("不支援的交易日格式 %q", raw)
	}
	parts := strings.Split(s, sep)
	if len(parts) != 3 || len(parts[0]) != 4 || len(parts[1]) < 1 || len(parts[1]) > 2 || len(parts[2]) < 1 || len(parts[2]) > 2 {
		return "", time.Time{}, fmt.Errorf("不支援的交易日格式 %q", raw)
	}
	t, err := time.Parse("2006"+sep+"1"+sep+"2", s)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("無效交易日 %q", raw)
	}
	dayStartTW := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, taipeiZone)
	return t.Format(time.DateOnly), dayStartTW, nil
}

func parseSimpleAccountingKind(raw string) (rules.Kind, error) {
	switch strings.TrimSpace(raw) {
	case "支出":
		return rules.KindExpense, nil
	case "收入":
		return rules.KindIncome, nil
	default:
		return "", fmt.Errorf("只接受「支出」或「收入」，收到 %q", raw)
	}
}

func parseSimpleAccountingAmount(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("金額不得為空")
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("金額不得為負數 %q", raw)
	}
	intPart, fracPart, hasDot := strings.Cut(s, ".")
	cleanInt, ok := stripThousandsCommas(intPart)
	if !ok {
		return 0, fmt.Errorf("金額不是有效數字 %q", raw)
	}
	if hasDot {
		if fracPart == "" || !allASCIIDigits(fracPart) {
			return 0, fmt.Errorf("金額不是有效數字 %q", raw)
		}
		if len(fracPart) > 3 {
			return 0, fmt.Errorf("金額不得超過 3 位小數 %q", raw)
		}
	}
	whole, err := strconv.ParseInt(cleanInt, 10, 64)
	if err != nil || whole > math.MaxInt64/rules.AmountScale {
		return 0, fmt.Errorf("金額超出範圍 %q", raw)
	}
	var frac int64
	if hasDot {
		padded := fracPart + strings.Repeat("0", 3-len(fracPart))
		frac, err = strconv.ParseInt(padded, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("金額格式無效 %q", raw)
		}
	}
	total := whole * rules.AmountScale
	if total > math.MaxInt64-frac {
		return 0, fmt.Errorf("金額超出範圍 %q", raw)
	}
	return total + frac, nil
}

func stripThousandsCommas(s string) (string, bool) {
	if s == "" {
		return "", false
	}
	if !strings.Contains(s, ",") {
		return s, allASCIIDigits(s)
	}
	groups := strings.Split(s, ",")
	if len(groups[0]) < 1 || len(groups[0]) > 3 || !allASCIIDigits(groups[0]) {
		return "", false
	}
	for _, g := range groups[1:] {
		if len(g) != 3 || !allASCIIDigits(g) {
			return "", false
		}
	}
	return strings.Join(groups, ""), true
}

func allASCIIDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func buildSimpleAccountingPlan(rows []simpleAccountingRow, mapping map[simpleAccountingKey][]string) *simpleAccountingPlan {
	p := &simpleAccountingPlan{
		rows:        rows,
		subcatByRow: make([]string, len(rows)),
	}
	unmappedCount := map[simpleAccountingKey]int{}
	multiCount := map[simpleAccountingKey]int{}

	for i, r := range rows {
		if p.earliestDate == "" || r.date < p.earliestDate {
			p.earliestDate = r.date
			p.earliestDayStartTW = r.dayStartTW
		}
		if p.latestDate == "" || r.date > p.latestDate {
			p.latestDate = r.date
		}
		switch r.kind {
		case rules.KindExpense:
			p.expenseCount++
			p.expenseTotal += r.amount
		case rules.KindIncome:
			p.incomeCount++
			p.incomeTotal += r.amount
		}
		targets := mapping[r.key]
		switch len(targets) {
		case 0:
			unmappedCount[r.key]++
		case 1:
			p.subcatByRow[i] = targets[0]
		default:
			multiCount[r.key]++
		}
	}

	for key, count := range unmappedCount {
		p.unmapped = append(p.unmapped, unmappedEntry{key: key, count: count})
	}
	slices.SortFunc(p.unmapped, func(a, b unmappedEntry) int {
		return compareCategoryKey(a.key, b.key)
	})

	for key, count := range multiCount {
		p.multiMapped = append(p.multiMapped, multiMappedEntry{
			key:    key,
			subIDs: mapping[key],
			count:  count,
		})
	}
	slices.SortFunc(p.multiMapped, func(a, b multiMappedEntry) int {
		return compareCategoryKey(a.key, b.key)
	})
	return p
}

func (c *cli) printSimpleAccountingPreview(w io.Writer, p *simpleAccountingPlan) {
	_, _ = fmt.Fprintf(w, "簡單記帳匯入預覽（環境：%s）：\n", c.env.val)
	_, _ = fmt.Fprintf(w, "總筆數：%d 筆（支出 %d 筆，合計 %s；收入 %d 筆，合計 %s）\n",
		len(p.rows), p.expenseCount, formatMilli(p.expenseTotal), p.incomeCount, formatMilli(p.incomeTotal))
	_, _ = fmt.Fprintf(w, "交易日範圍：%s 至 %s\n", p.earliestDate, p.latestDate)
	_, _ = fmt.Fprintf(w, "「簡單記帳」期初餘額（歸零用）：%s\n", formatMilli(p.openingAmount()))
	if !p.hasMappingIssues() {
		_, _ = fmt.Fprintln(w, "分類對應檢查：全部通過，無漏對或多重對應。")
		return
	}
	writeMappingIssues(w, p)
}
