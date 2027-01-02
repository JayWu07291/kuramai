package reconcile

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"golang.org/x/text/encoding/traditionalchinese"
)

func ptr[T any](v T) *T { return &v }

func csvProfile() Profile {
	return Profile{
		ID: "sample-csv", Name: "範例銀行", Format: FormatCSV, AccountID: "bank", DateFormat: "yyy/mm/dd",
		Columns: Columns{Date: "交易日期", Description: "摘要", Debit: "支出金額", Credit: "存入金額", Balance: "餘額", Counterparty: "對方戶名", Note: "附註"},
	}
}

const sampleCSV = "範例銀行,帳戶明細查詢\r\n" +
	"交易日期,摘要,支出金額,存入金額,餘額,對方戶名,附註\r\n" +
	"115/11/05,超市,\"1,234.50\",,\"98,765.50\",,門市\r\n" +
	"115/11/06,轉帳,,\"2,000\",\"100,765.50\",王○明,\r\n" +
	"合計,,\"1,234.50\",\"2,000\",,,\r\n"

func TestParseCSVReadsUTF8BOMAndBig5WithROCDates(t *testing.T) {
	t.Parallel()
	big5, err := traditionalchinese.Big5.NewEncoder().String(sampleCSV)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		encoding Encoding
		data     string
	}{
		{"UTF-8 BOM", EncodingUTF8, "\xEF\xBB\xBF" + sampleCSV},
		{"Big5", EncodingBig5, big5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := csvProfile()
			p.Encoding, p.SkipRows, p.IgnoreRowRegex = tc.encoding, 1, "^合計"
			got, err := ParseStatement([]byte(tc.data), p, "")
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Lines) != 2 {
				t.Fatalf("得到 %d 筆明細，要 2 筆", len(got.Lines))
			}
			first, second := got.Lines[0], got.Lines[1]
			if first.Date != "2026-11-05" || first.AmountMilli != -1234500 || first.Description != "超市" || first.Note != "門市" {
				t.Errorf("第 1 筆明細 = %+v", first)
			}
			if second.AmountMilli != 2000000 || second.CounterpartyRaw != "王○明" {
				t.Errorf("第 2 筆明細 = %+v", second)
			}
			if got.EndingDate != "2026-11-06" || got.EndingBalanceMilli == nil || *got.EndingBalanceMilli != 100765500 {
				t.Errorf("期末餘額 = %s %v", got.EndingDate, got.EndingBalanceMilli)
			}
		})
	}
}

func TestParseCSVFailsInsteadOfDroppingRowsItCannotRead(t *testing.T) {
	t.Parallel()
	header := "交易日期,摘要,支出金額,存入金額,餘額,對方戶名,附註\n"
	for name, body := range map[string]string{
		"有金額但日期無效": header + "合計,,100,,,,\n",
		"有日期但金額無效": header + "115/11/05,超市,一百,,,,\n",
		"餘額無效":     header + "115/11/05,超市,100,,abc,,\n",
		"缺少欄位":     "交易日期,摘要\n115/11/05,超市\n",
		"不是 UTF-8": header + "115/11/05,\xB6\x57,100,,,,\n",
	} {
		if got, err := ParseCSV([]byte(body), csvProfile()); err == nil {
			t.Errorf("%s：沒有錯誤，得到 %+v", name, got)
		}
	}
}

func TestParseCSVUsesColumnNumbersWithoutAHeader(t *testing.T) {
	t.Parallel()
	p := Profile{ID: "p", Format: FormatCSV, AccountID: "bank", Delimiter: "\t", DateFormat: "2006/01/02", Columns: Columns{Date: "#1", Amount: "#3", Description: "#2", Balance: "#4"}}
	got, err := ParseStatement([]byte("2026/11/06\t捷運\t-20\t80\n2026/11/05\t領錢\t+100\t100\n"), p, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Lines) != 2 || got.Lines[0].AmountMilli != -20000 || got.Lines[1].AmountMilli != 100000 {
		t.Fatalf("明細 = %+v", got.Lines)
	}
	if got.EndingDate != "2026-11-06" || *got.EndingBalanceMilli != 80000 {
		t.Errorf("新的明細在前時，期末餘額 = %s %d，要 2026-11-06 80000", got.EndingDate, *got.EndingBalanceMilli)
	}
}

func TestParseAmount(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]int64{
		"1,234": 1234000, "1,234.56": 1234560, "NT$1,000": 1000000, "-100": -100000, "(100)": -100000, "100-": -100000,
		"－１００": -100000, "+5": 5000, "0.001": 1, "1.5000": 1500, "300元": 300000, "$-20": -20000,
	} {
		if got, ok, err := parseAmount(text); err != nil || !ok || got != want {
			t.Errorf("parseAmount(%q) = %d, %v, %v，要 %d", text, got, ok, err, want)
		}
	}
	for _, text := range []string{"", " ", "-", "--"} {
		if _, ok, err := parseAmount(text); ok || err != nil {
			t.Errorf("parseAmount(%q) 要是沒有金額，得到 %v %v", text, ok, err)
		}
	}
	for _, text := range []string{"abc", "1,23", "0.0001", "99999999999999999999", "9223372036854775", "--5", "(-5)", "1.2.3"} {
		if got, _, err := parseAmount(text); err == nil {
			t.Errorf("parseAmount(%q) = %d，要錯誤", text, got)
		}
	}
}

func TestDateFormats(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ format, text, want string }{
		{"", "2026-11-05", "2026-11-05"},
		{"2006/01/02", "2026/11/05", "2026-11-05"},
		{"yyyy/mm/dd", "2026/11/05", "2026-11-05"},
		{"yyy/mm/dd", "115/11/05", "2026-11-05"},
		{"yyy/mm/dd", "99/1/5", "2010-01-05"},
		{"yyymmdd", "1151105", "2026-11-05"},
		{"yyy年mm月dd日", "115年11月5日", "2026-11-05"},
		{"yyy/mm/dd", "115/02/30", ""},
		{"yyy/mm/dd", "2026/11/05", ""},
	} {
		if err := checkDateFormat(tc.format); err != nil {
			t.Errorf("checkDateFormat(%q) = %v", tc.format, err)
		}
		if got, ok := newDateParser(tc.format)(tc.text); ok != (tc.want != "") || ok && got != tc.want {
			t.Errorf("%q 用 %q 解讀得到 %q %v，要 %q", tc.text, tc.format, got, ok, tc.want)
		}
	}
	for _, format := range []string{"yyy/mm", "mm/dd", "2006/01", "日期"} {
		if checkDateFormat(format) == nil {
			t.Errorf("checkDateFormat(%q) 沒有錯誤", format)
		}
	}
}

func TestParseJSONReadsTheStandardStatement(t *testing.T) {
	t.Parallel()
	const valid = `{"schema_version":1,"account_id":"bank","ending_date":"2026-11-30","ending_balance_milli":900000,"lines":[
		{"date":"2026-11-05","description":"JR EAST","amount_milli":-210000,"currency":"TWD","external_id":"A1","orig_currency":"JPY","orig_amount_milli":-1000000}]}`
	got, err := ParseJSON([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Lines) != 1 || got.Lines[0].ExternalID != "A1" || *got.Lines[0].OrigAmountMilli != -1000000 || *got.EndingBalanceMilli != 900000 {
		t.Errorf("ParseJSON() = %+v", got)
	}
	for name, edit := range map[string][2]string{
		"版本不同":     {`"schema_version":1`, `"schema_version":2`},
		"缺少帳戶":     {`"account_id":"bank"`, `"account_id":""`},
		"缺少金額":     {`"amount_milli":-210000,`, ``},
		"不認得的欄位":   {`"external_id"`, `"externalId"`},
		"期末餘額沒有日期": {`"ending_date":"2026-11-30",`, ``},
		"明細晚於期末":   {`"date":"2026-11-05"`, `"date":"2026-12-05"`},
		"原幣缺少金額":   {`,"orig_amount_milli":-1000000`, ``},
	} {
		if _, err := ParseJSON([]byte(strings.Replace(valid, edit[0], edit[1], 1))); err == nil {
			t.Errorf("%s：沒有錯誤", name)
		}
	}
}

func TestProfileValidationListsEveryProblem(t *testing.T) {
	t.Parallel()
	if err := csvProfile().Validate(); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*Profile){
		"沒有 id":     func(p *Profile) { p.ID = "" },
		"格式不認得":     func(p *Profile) { p.Format = "xls" },
		"編碼不認得":     func(p *Profile) { p.Encoding = "gbk" },
		"沒有日期欄位":    func(p *Profile) { p.Columns.Date = "" },
		"沒有金額欄位":    func(p *Profile) { p.Columns.Debit, p.Columns.Credit = "", "" },
		"正規表示式無效":   func(p *Profile) { p.CounterpartyPatterns = []string{"("} },
		"分隔字元太長":    func(p *Profile) { p.Delimiter = "||" },
		"欄數是負數":     func(p *Profile) { p.ExpectedColumns = -1 },
		"期初規則無效":    func(p *Profile) { p.OpeningBalanceRegex = "(" },
		"日期視窗是負數":   func(p *Profile) { p.DateWindowDays = ptr(-1) },
		"版面模式沒有規則":  func(p *Profile) { p.Format, p.PDFMode = FormatPDF, PDFModeLayout },
		"版面規則沒有日期組": func(p *Profile) { p.Format, p.PDFLineRegex = FormatPDF, `(?P<amount>\d+)` },
	} {
		p := csvProfile()
		p.CounterpartyPatterns = slices.Clone(p.CounterpartyPatterns)
		edit(&p)
		if p.Validate() == nil {
			t.Errorf("%s：沒有錯誤", name)
		}
	}
}

func shortProfile() Profile {
	return Profile{ID: "p", Format: FormatCSV, AccountID: "bank", Columns: Columns{Date: "D", Amount: "A", Balance: "B"}}
}

func splitProfile() Profile {
	return Profile{ID: "p", Format: FormatCSV, AccountID: "bank", Columns: Columns{Date: "D", Debit: "借", Credit: "貸"}}
}

func TestParseCSVRejectsMalformedRows(t *testing.T) {
	t.Parallel()
	positional := shortProfile()
	positional.Columns = Columns{Date: "#1", Amount: "#2", Balance: "#3"}
	for name, tc := range map[string]struct {
		p    Profile
		body string
		want string
	}{
		"沒有引號的千分位":     {shortProfile(), "D,A,B\n2026-11-02,-1,234,666\n", "第 1 列有 4 欄"},
		"只有日期的最後一列":    {shortProfile(), "D,A,B\n2026-11-01,-1,665\n2026-11-02\n", "第 2 列有 1 欄"},
		"有日期但沒有金額":     {shortProfile(), "D,A,B\n2026-11-01,-1,665\n2026-11-02,,\n", "第 2 列有日期，但是沒有金額"},
		"最後一筆沒有餘額":     {shortProfile(), "D,A,B\n2026-11-01,-1,665\n2026-11-02,-1,\n", "第 2 列是最後一筆明細，但是沒有餘額"},
		"餘額接不上":        {shortProfile(), "D,A,B\n2026-11-01,-1,665\n2026-11-02,-1,600\n", "第 2 列的餘額和前一筆"},
		"中間少了金額":       {shortProfile(), "D,A,B\n2026-11-01,-1,665\n2026-11-02,,600\n2026-11-03,-1,599\n", "第 2 列的餘額和前一筆"},
		"日期壞掉":         {shortProfile(), "D,A,B\n2026-13-45,,\n", "第 1 列的日期無法解讀"},
		"沒有欄名時後面多 1 欄": {positional, "2026-11-01,-1,665\n2026-11-02,-1,234,666\n", "第 2 列有 4 欄"},
		"沒有欄名的首列多 1 欄": {positional, "2026-11-02,-1,234,666\n", "第 1 列有 4 欄，應該有 3 欄"},
		"沒有閉合的引號":      {shortProfile(), "D,A,B\n2026-11-02,-1,\"oops\n2026-11-03,-5,coffee\n", "沒閉合的引號"},
		"跨行欄位吞掉下一筆":    {shortProfile(), "D,A,B\n2026-11-02,-1,\"9\n2026-11-03,-5,4\"\n", "第 2 列有跨行的欄位"},
		"沒有欄名時欄位太少":    {positional, "2026-11-01,-1\n", "第 1 列有 2 欄"},
		"負數的支出":        {splitProfile(), "D,借,貸\n2026-11-02,-100,\n", "負數"},
		"負數的存入":        {splitProfile(), "D,借,貸\n2026-11-02,,-100\n", "負數"},
		"支出和存入都有":      {splitProfile(), "D,借,貸\n2026-11-02,100,80\n", "同時有支出和存入金額"},
	} {
		if got, err := ParseCSV([]byte(tc.body), tc.p); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s：得到 %+v（%v），錯誤要含有「%s」", name, got, err, tc.want)
		}
	}
}

func TestParseCSVKeepsExplicitZeroAmounts(t *testing.T) {
	t.Parallel()
	got, err := ParseCSV([]byte("D,A,B\n2026-11-01,,665\n2026-11-02,0,665\n2026-11-03,-5,660\n"), shortProfile())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Lines) != 2 || got.Lines[0].AmountMilli != 0 || got.Lines[0].Date != "2026-11-02" || *got.EndingBalanceMilli != 660000 {
		t.Errorf("明細 = %+v", got)
	}
	split, err := ParseCSV([]byte("D,借,貸\n2026-11-02,100,0\n2026-11-03,0,80\n2026-11-04,0,0\n2026-11-05,,0.00\n"), splitProfile())
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []int64{-100000, 80000, 0, 0} {
		if split.Lines[i].AmountMilli != want {
			t.Errorf("第 %d 筆 = %d，要 %d", i+1, split.Lines[i].AmountMilli, want)
		}
	}
	signed := splitProfile()
	signed.SignedDebitCredit = true
	reversal, err := ParseCSV([]byte("D,借,貸\n2026-11-02,-100,\n2026-11-02,100,80\n"), signed)
	if err != nil || reversal.Lines[0].AmountMilli != 100000 || reversal.Lines[1].AmountMilli != -20000 {
		t.Errorf("signed_debit_credit = %+v（%v）", reversal.Lines, err)
	}
}

func TestEndingBalanceSkipsAmbiguousPairs(t *testing.T) {
	t.Parallel()
	const reversed = "D,A,B\n2026-11-02,100,1000\n2026-11-02,-100,900\n2026-11-02,-50,1000\n2026-11-02,-200,1050\n"
	const forward = "D,A,B\n2026-11-02,100,1000\n2026-11-02,-100,900\n2026-11-02,-50,850\n"
	const ambiguous = "D,A,B\n2026-11-02,100,1000\n2026-11-02,-100,900\n"
	for _, tc := range []struct {
		name  string
		body  string
		order Order
		want  int64
	}{
		{"由新到舊", reversed, "", 1000000},
		{"由新到舊而且有指定", reversed, OrderDesc, 1000000},
		{"指定的順序不對", reversed, OrderAsc, -1},
		{"由舊到新", forward, "", 850000},
		{"無法判斷", ambiguous, "", -1},
		{"指定由舊到新", ambiguous, OrderAsc, 900000},
		{"指定由新到舊", ambiguous, OrderDesc, 1000000},
		{"順序不影響結果", "D,A,B\n2026-11-02,0,1000\n2026-11-02,0,1000\n", "", 1000000},
	} {
		p := shortProfile()
		p.Order = tc.order
		got, err := ParseCSV([]byte(tc.body), p)
		switch {
		case tc.want < 0 && err == nil:
			t.Errorf("%s：得到 %d，要錯誤", tc.name, *got.EndingBalanceMilli)
		case tc.want >= 0 && (err != nil || *got.EndingBalanceMilli != tc.want):
			t.Errorf("%s：得到 %+v（%v），要 %d", tc.name, got, err, tc.want)
		}
	}
}

func TestInvalidRegexesAreErrorsAndNotPanics(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string]func(*Profile){
		"ignore_row_regex":      func(p *Profile) { p.IgnoreRowRegex = "(王大明" },
		"ending_balance_regex":  func(p *Profile) { p.EndingBalanceRegex = "(王大明" },
		"counterparty_patterns": func(p *Profile) { p.CounterpartyPatterns = []string{"(王大明"} },
	} {
		p := shortProfile()
		edit(&p)
		for kind, parse := range map[string]func() (Statement, error){
			"CSV": func() (Statement, error) { return ParseCSV([]byte("D,A,B\n2026-11-02,1,1\n"), p) },
			"PDF": func() (Statement, error) { return ParsePDF([]byte("%PDF"), p, "") },
		} {
			if _, err := parse(); err == nil || !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), "王大明") {
				t.Errorf("%s 的 %s 得到 %v", kind, name, err)
			}
		}
	}
}

func TestInputLimits(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("字", maxCellBytes)
	rows := func(n int) string { return "D,A,B\n" + strings.Repeat("2026-11-02,0,1\n", n) }
	for name, body := range map[string]string{
		"檔案太大": strings.Repeat("x", MaxStatementBytes+1),
		"列數太多": rows(maxRows + 1),
		"欄數太多": strings.Repeat(",", maxCells) + "\n",
		"欄位太長": "D,A,B\n2026-11-02,0," + long + "\n",
	} {
		if _, err := ParseCSV([]byte(body), shortProfile()); !errors.Is(err, ErrInputTooLarge) {
			t.Errorf("CSV %s得到 %v，要 ErrInputTooLarge", name, err)
		}
	}
	if got, err := ParseCSV([]byte(rows(maxRows-1)), shortProfile()); err != nil || len(got.Lines) != maxRows-1 {
		t.Errorf("上限內得到 %d 筆（%v）", len(got.Lines), err)
	}
	item := `{"date":"2026-11-05","amount_milli":0}`
	for name, body := range map[string]string{
		"檔案太大": strings.Repeat(" ", MaxStatementBytes+1),
		"明細太多": `{"schema_version":1,"account_id":"bank","lines":[` + strings.Repeat(item+",", maxRows) + item + `]}`,
		"摘要太長": `{"schema_version":1,"account_id":"bank","lines":[{"date":"2026-11-05","amount_milli":0,"description":"` + long + `"}]}`,
	} {
		if _, err := ParseJSON([]byte(body)); !errors.Is(err, ErrInputTooLarge) {
			t.Errorf("JSON %s得到 %v，要 ErrInputTooLarge", name, err)
		}
	}
	if _, err := ParsePDF(make([]byte, MaxStatementBytes+1), pdfProfile(), ""); !errors.Is(err, ErrInputTooLarge) {
		t.Errorf("PDF 檔案太大得到 %v", err)
	}
	pages := make([]pdfPage, maxPages+1)
	for i := range pages {
		pages[i] = pdfPage{{x: 40, y: 800, text: "頁"}}
	}
	if _, err := ParsePDF(buildPDF(t, pdfPlain, "", pages), pdfProfile(), ""); !errors.Is(err, ErrInputTooLarge) {
		t.Errorf("PDF 頁數太多得到 %v", err)
	}
}

func TestStatementErrorsAndDraftsNeverCarryRawValues(t *testing.T) {
	t.Parallel()
	const secret = "王○明"
	const valid = `{"schema_version":1,"account_id":"bank","lines":[{"date":"2026-11-05","amount_milli":-1000,"currency":"TWD","orig_currency":"JPY","orig_amount_milli":-5000}]}`
	for name, edit := range map[string][2]string{
		"原幣幣別":  {`"JPY"`, `"` + secret + `"`},
		"像幣別的姓": {`"JPY"`, `"LEE"`},
		"幣別":    {`"TWD"`, `"` + secret + `"`},
		"明細的鍵":  {`"currency"`, `"` + secret + `"`},
		"最外層的鍵": {`"account_id"`, `"` + secret + `"`},
		"金額型別":  {`-1000`, `"` + secret + `"`},
		"日期":    {`2026-11-05`, secret},
		"版本型別":  {`"schema_version":1`, `"schema_version":"` + secret + `"`},
		"語法":    {`"lines"`, secret},
	} {
		_, err := ParseJSON([]byte(strings.Replace(valid, edit[0], edit[1], 1)))
		if err == nil || strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "LEE") {
			t.Errorf("%s得到 %v，要不含原文的錯誤", name, err)
		}
	}
	if _, err := ParseJSON([]byte(strings.Replace(valid, `-1000`, `"x"`, 1))); err == nil || !strings.Contains(err.Error(), "第 1 筆明細") || !strings.Contains(err.Error(), "amount_milli") {
		t.Errorf("型別錯誤 = %v，要指出列號和欄位", err)
	}
	s, dir := openTestStore(t)
	in := line("2026-11-05", "午餐", -1000)
	in.OrigCurrency, in.OrigAmountMilli = secret, ptr(int64(1))
	if _, err := startStatement(s, ledgerOf(1), in); err == nil || strings.Contains(err.Error(), secret) {
		t.Errorf("StartSession 得到 %v", err)
	}
	if files := storedFiles(t, dir); len(files) != 0 {
		t.Errorf("寫了檔案：%v", files)
	}
	broken := csvProfile()
	broken.Format, broken.Encoding, broken.PDFMode, broken.Order, broken.Delimiter, broken.DateFormat = secret, secret, secret, secret, secret, secret
	broken.Columns.Date = "#" + secret
	if err := broken.Validate(); err == nil || strings.Contains(err.Error(), secret) {
		t.Errorf("Validate() = %v", err)
	}
	if _, err := broken.Columns.resolve(nil); err == nil || strings.Contains(err.Error(), secret) {
		t.Errorf("resolve() = %v", err)
	}
}

func TestExpectedColumnsAndMultilineFieldsAreExplicit(t *testing.T) {
	t.Parallel()
	p := shortProfile()
	p.Columns = Columns{Date: "#1", Amount: "#2", Balance: "#3"}
	const wide = "2026-11-01,-1,665,備用\n2026-11-02,-1,664,\n"
	if got, err := ParseCSV([]byte(wide), p); err == nil {
		t.Errorf("沒有指定欄數卻讀了 4 欄：%+v", got)
	}
	p.ExpectedColumns = 4
	if got, err := ParseCSV([]byte(wide), p); err != nil || len(got.Lines) != 2 {
		t.Errorf("指定 4 欄得到 %+v（%v）", got, err)
	}
	p.ExpectedColumns = 2
	if got, err := ParseCSV([]byte("2026-11-01,-1\n"), p); err == nil {
		t.Errorf("指定的欄數比對映的少，得到 %+v", got)
	}

	noted := Profile{ID: "p", Format: FormatCSV, AccountID: "bank", Columns: Columns{Date: "D", Amount: "A", Note: "N"}}
	const multiline = "D,A,N\n2026-11-02,-1,\"第一行\n第二行\"\n2026-11-03,-5,=\"0012\"\n"
	if got, err := ParseCSV([]byte(multiline), noted); err == nil {
		t.Errorf("跨行的欄位得到 %+v", got)
	}
	noted.MultilineFields = true
	got, err := ParseCSV([]byte(multiline), noted)
	if err != nil {
		t.Fatal(err)
	}
	if got.Lines[0].Note != "第一行 第二行" || got.Lines[1].Note != "0012" {
		t.Errorf("附註 = %q 和 %q", got.Lines[0].Note, got.Lines[1].Note)
	}
}

func TestOpeningBalanceChecksTheFirstRowAndTheTotal(t *testing.T) {
	t.Parallel()
	const opening = "期初餘額：1000 元\n"
	for _, tc := range []struct {
		name string
		p    Profile
		body string
		ok   bool
	}{
		{"由舊到新", shortProfile(), "D,A,B\n2026-11-02,100,1100\n2026-11-03,-50,1050\n", true},
		{"由新到舊", shortProfile(), "D,A,B\n2026-11-03,-50,1050\n2026-11-02,100,1100\n", true},
		{"首筆方向相反", shortProfile(), "D,A,B\n2026-11-02,-100,1100\n2026-11-03,-50,1050\n", false},
		{"最舊那筆方向相反", shortProfile(), "D,A,B\n2026-11-03,-50,1050\n2026-11-02,-100,1100\n", false},
	} {
		tc.p.SkipRows, tc.p.OpeningBalanceRegex = 1, `期初餘額：(\d+)`
		if got, err := ParseCSV([]byte(opening+tc.body), tc.p); (err == nil) != tc.ok {
			t.Errorf("%s：得到 %+v（%v）", tc.name, got, err)
		}
	}
	sameDay := shortProfile()
	sameDay.SkipRows, sameDay.OpeningBalanceRegex = 1, `期初餘額：(\d+)`
	if got, err := ParseCSV([]byte("期初餘額：900 元\nD,A,B\n2026-11-02,100,1000\n2026-11-02,-100,900\n"), sameDay); err != nil || *got.EndingBalanceMilli != 900000 {
		t.Errorf("期初餘額能判斷同日順序時得到 %+v（%v）", got, err)
	}
	p := splitProfile()
	p.SkipRows, p.OpeningBalanceRegex, p.EndingBalanceRegex = 1, `期初餘額：(\d+)`, `合計餘額 (\d+)`
	p.IgnoreRowRegex = "^合計"
	for ending, ok := range map[string]bool{"1080": true, "1000": false} {
		if got, err := ParseCSV([]byte(opening+"D,借,貸\n2026-11-02,,100\n2026-11-03,20,\n合計餘額 "+ending+",,\n"), p); (err == nil) != ok {
			t.Errorf("期末 %s：得到 %+v（%v）", ending, got, err)
		}
	}
}
