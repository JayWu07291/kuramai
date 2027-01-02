package reconcile

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const pdfLayoutRegex = `^(?P<date>\d{3}/\d\d/\d\d)\s+(?P<description>\S+(?: \S+)*)\s{2,}(?:(?P<debit>[\d,]+)\s{20,}|(?P<credit>[\d,]+)\s{2,19})(?P<balance>[\d,]+)(?:\s+(?P<note>\S+))?$`

var pdfHeader = []string{"交易日期", "摘要", "支出金額", "存入金額", "餘額", "附註"}

var pdfRows = [][]string{
	{"115/11/01", "承前餘額", "", "", "10,000", ""},
	{"115/11/02", "超市購物", "1,200", "", "8,800", "門市"},
	{"115/11/03", "跨行轉帳 王○明", "500", "", "8,300", ""},
	{"", "手機轉帳", "", "", "", ""},
	{"115/11/04", "薪資", "", "52,000", "60,300", ""},
	{"115/11/05", "跨行轉帳 陳○華", "300", "", "60,000", "聚餐"},
}

func pdfProfile() Profile {
	return Profile{
		ID: "sample-pdf", Name: "範例銀行", Format: FormatPDF, AccountID: "bank", DateFormat: "yyy/mm/dd",
		Columns:            Columns{Date: "交易日期", Description: "摘要", Debit: "支出金額", Credit: "存入金額", Balance: "餘額", Note: "附註"},
		EndingBalanceRegex: `期末餘額：(?P<date>[\d/]+) (?P<balance>[\d,]+) 元`,
	}
}

func checkPDFStatement(t *testing.T, got Statement) {
	t.Helper()
	if len(got.Lines) != 4 {
		t.Fatalf("得到 %d 筆明細，要 4 筆：%+v", len(got.Lines), got.Lines)
	}
	for i, want := range []StatementLine{
		{Date: "2026-11-02", Description: "超市購物", AmountMilli: -1200000, Note: "門市"},
		{Date: "2026-11-03", Description: "跨行轉帳 王○明手機轉帳", AmountMilli: -500000},
		{Date: "2026-11-04", Description: "薪資", AmountMilli: 52000000},
		{Date: "2026-11-05", Description: "跨行轉帳 陳○華", AmountMilli: -300000, Note: "聚餐"},
	} {
		line := got.Lines[i]
		if line.Date != want.Date || line.Description != want.Description || line.AmountMilli != want.AmountMilli || line.Note != want.Note {
			t.Errorf("第 %d 筆明細 = %+v，要 %+v", i+1, line, want)
		}
	}
	if got.EndingDate != "2026-11-30" || got.EndingBalanceMilli == nil || *got.EndingBalanceMilli != 60000000 {
		t.Errorf("期末餘額 = %s %v", got.EndingDate, got.EndingBalanceMilli)
	}
}

func TestParsePDFReadsEncryptedTraditionalChineseTables(t *testing.T) {
	t.Parallel()
	pages := statementPages(pdfHeader, pdfRows, "期末餘額：115/11/30 60,000 元", 3)
	for name, kind := range map[string]pdfCipher{"未加密": pdfPlain, "RC4-128": pdfRC4, "AES-128": pdfAES128, "AES-256": pdfAES256} {
		t.Run(name, func(t *testing.T) {
			data := buildPDF(t, kind, "範例密碼", pages)
			got, err := ParseStatement(data, pdfProfile(), "範例密碼")
			if err != nil {
				t.Fatal(err)
			}
			checkPDFStatement(t, got)
			if kind == pdfPlain {
				return
			}
			for _, wrong := range []string{"", "錯誤密碼"} {
				if _, err := ParseStatement(data, pdfProfile(), wrong); !errors.Is(err, ErrIncorrectPassword) {
					t.Errorf("密碼 %q 得到 %v，要 ErrIncorrectPassword", wrong, err)
				}
			}
		})
	}
}

func TestParsePDFFallsBackToTheLayoutRegex(t *testing.T) {
	t.Parallel()
	data := buildPDF(t, pdfAES256, "pw", statementPages(pdfHeader, pdfRows, "期末餘額：115/11/30 60,000 元", 10))
	p := pdfProfile()
	p.Columns.Date = "記帳日"
	if _, err := ParseStatement(data, p, "pw"); err == nil {
		t.Fatal("欄位不存在時沒有錯誤")
	}
	p.PDFLineRegex, p.IgnoreRowRegex = pdfLayoutRegex, "承前餘額"
	for _, mode := range []PDFMode{PDFModeAuto, PDFModeLayout} {
		p.PDFMode = mode
		got, err := ParseStatement(data, p, "pw")
		if err != nil {
			t.Fatal(err)
		}
		want := []StatementLine{
			{Date: "2026-11-02", Description: "超市購物", AmountMilli: -1200000, Note: "門市", BalanceAfterMilli: ptr(int64(8800000))},
			{Date: "2026-11-03", Description: "跨行轉帳 王○明", AmountMilli: -500000, BalanceAfterMilli: ptr(int64(8300000))},
			{Date: "2026-11-04", Description: "薪資", AmountMilli: 52000000, BalanceAfterMilli: ptr(int64(60300000))},
			{Date: "2026-11-05", Description: "跨行轉帳 陳○華", AmountMilli: -300000, Note: "聚餐", BalanceAfterMilli: ptr(int64(60000000))},
		}
		if !reflect.DeepEqual(got.Lines, want) {
			t.Errorf("%s 模式的明細 = %+v，要 %+v", mode, got.Lines, want)
		}
		if *got.EndingBalanceMilli != 60000000 {
			t.Errorf("%s 模式的期末餘額 = %d", mode, *got.EndingBalanceMilli)
		}
	}
}

func TestLayoutModeRejectsRowsItReadsWrong(t *testing.T) {
	t.Parallel()
	data := buildPDF(t, pdfPlain, "", statementPages(pdfHeader, pdfRows, "期末餘額：115/11/30 60,000 元", 10))
	for name, edit := range map[string]func(*Profile){
		"存入金額讀成支出": func(p *Profile) {
			p.PDFLineRegex = `^(?P<date>\d{3}/\d\d/\d\d)\s+(?P<description>\S+(?: \S+)*)\s{2,}(?P<debit>[\d,]+)\s+(?P<balance>[\d,]+)(?:\s+(?P<note>\S+))?$`
		},
		"漏掉中間的明細":    func(p *Profile) { p.IgnoreRowRegex = "承前餘額|薪資" },
		"漏掉最後的明細":    func(p *Profile) { p.IgnoreRowRegex = "承前餘額|聚餐" },
		"有日期的行不符合規則": func(p *Profile) { p.IgnoreRowRegex = "" },
	} {
		p := pdfProfile()
		p.PDFMode, p.PDFLineRegex, p.IgnoreRowRegex = PDFModeLayout, pdfLayoutRegex, "承前餘額"
		edit(&p)
		if got, err := ParseStatement(data, p, ""); err == nil {
			t.Errorf("%s：沒有錯誤，得到 %+v", name, got.Lines)
		}
	}
}

func TestAutoModeKeepsTheTableErrorInsteadOfAPartialLayoutMatch(t *testing.T) {
	t.Parallel()
	rows := slices.Clone(pdfRows)
	rows[4] = []string{"115/11/04", "薪資", "", "五萬二", "60,300", ""}
	data := buildPDF(t, pdfPlain, "", statementPages(pdfHeader, rows, "", 10))
	p := pdfProfile()
	p.EndingBalanceRegex, p.PDFLineRegex, p.IgnoreRowRegex = "", pdfLayoutRegex, "承前餘額"
	_, err := ParseStatement(data, p, "")
	if err == nil || !strings.Contains(err.Error(), "金額無法解讀") {
		t.Errorf("得到 %v，要表格的金額錯誤", err)
	}
}

func TestParsePDFReportsDamagedFiles(t *testing.T) {
	t.Parallel()
	data := buildPDF(t, pdfAES256, "pw", statementPages(pdfHeader, pdfRows, "", 10))
	for name, broken := range map[string][]byte{"空檔案": nil, "不是 PDF": []byte("date,amount"), "截斷": data[:len(data)/4]} {
		if got, err := ParsePDF(broken, pdfProfile(), "pw"); err == nil {
			t.Errorf("%s：沒有錯誤，得到 %+v", name, got)
		}
	}
}

func TestLayoutModeProvesTheDirectionOfTheFirstRow(t *testing.T) {
	t.Parallel()
	rows := [][]string{
		{"115/11/01", "承前餘額", "", "", "8,300", ""},
		{"115/11/04", "薪資", "", "52,000", "60,300", ""},
		{"115/11/05", "提款", "300", "", "60,000", ""},
	}
	const debitOnly = `^(?P<date>\d{3}/\d\d/\d\d)\s+(?P<description>\S+(?: \S+)*)\s{2,}(?P<debit>[\d,]+)\s+(?P<balance>[\d,]+)(?:\s+(?P<note>\S+))?$`
	const carried = `承前餘額\s+(?P<balance>[\d,]+)`
	data := buildPDF(t, pdfAES256, "pw", statementPages(pdfHeader, rows, "期末餘額：115/11/30 60,000 元", 10))
	spent := buildPDF(t, pdfPlain, "", statementPages(pdfHeader, [][]string{rows[0], {"115/11/05", "提款", "300", "", "8,000", ""}}, "期末餘額：115/11/30 8,000 元", 10))
	for _, tc := range []struct {
		name    string
		data    []byte
		regex   string
		opening string
		single  bool
		want    []int64
	}{
		{"只讀支出而且沒有期初餘額", data, debitOnly, "", false, nil},
		{"只讀支出但期初餘額接不上", data, debitOnly, carried, false, nil},
		{"宣告單一方向但期初餘額接不上", data, debitOnly, carried, true, nil},
		{"兩種方向都讀", data, pdfLayoutRegex, carried, false, []int64{52000000, -300000}},
		{"只有支出而且沒有期初餘額", spent, debitOnly, "", false, nil},
		{"只有支出而且期初餘額接得上", spent, debitOnly, carried, false, []int64{-300000}},
		{"只有支出而且宣告單一方向", spent, debitOnly, "", true, []int64{-300000}},
	} {
		p := pdfProfile()
		p.PDFMode, p.PDFLineRegex, p.IgnoreRowRegex = PDFModeLayout, tc.regex, "承前餘額"
		p.OpeningBalanceRegex, p.SingleDirection = tc.opening, tc.single
		got, err := ParseStatement(tc.data, p, "pw")
		var amounts []int64
		for _, line := range got.Lines {
			amounts = append(amounts, line.AmountMilli)
		}
		if (err == nil) != (tc.want != nil) || err == nil && !slices.Equal(amounts, tc.want) {
			t.Errorf("%s：得到 %v（%v），要 %v", tc.name, amounts, err, tc.want)
		}
	}
}
