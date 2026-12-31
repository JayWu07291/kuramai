package reconcile

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/JayWu07291/kuramai/rules"
)

const rocYearOffset = 1911

func ParseStatement(data []byte, p Profile, password string) (Statement, error) {
	if err := p.Validate(); err != nil {
		return Statement{}, err
	}
	switch p.Format {
	case FormatJSON:
		s, err := ParseJSON(data)
		if err == nil && s.AccountID != p.AccountID {
			return Statement{}, errors.New("對帳單的付款帳戶和設定檔的付款帳戶不同")
		}
		return s, err
	case FormatCSV:
		return ParseCSV(data, p)
	default:
		return ParsePDF(data, p, password)
	}
}

var (
	reGroupedDigits = regexp.MustCompile(`^\d{1,3}(?:,\d{3})+$`)
	reDigits        = regexp.MustCompile(`^\d+$`)
	reCurrencyMark  = regexp.MustCompile(`(?i)^(?:NT\$|NTD|TWD|\$)|(?:元|TWD)$`)
)

func halfWidth(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\u3000':
			return ' '
		case r >= '！' && r <= '～':
			return r - '！' + '!'
		case r == '\u2212':
			return '-'
		}
		return r
	}, s)
}

func parseAmount(text string) (int64, bool, error) {
	bad := errors.New("不是有效的金額")
	s := strings.Join(strings.Fields(halfWidth(text)), "")
	if strings.Trim(s, "-") == "" {
		return 0, false, nil
	}
	negative := false
	if inner, ok := strings.CutPrefix(s, "("); ok {
		if inner, ok = strings.CutSuffix(inner, ")"); !ok {
			return 0, false, bad
		}
		s, negative = inner, true
	}
	signs := 0
	for range 2 {
		s = reCurrencyMark.ReplaceAllString(s, "")
		if rest, ok := strings.CutPrefix(s, "-"); ok {
			s, signs = rest, signs+1
		} else if rest, ok := strings.CutSuffix(s, "-"); ok {
			s, signs = rest, signs+1
		} else if rest, ok := strings.CutPrefix(s, "+"); ok {
			s = rest
		}
	}
	if signs > 1 || signs == 1 && negative {
		return 0, false, bad
	}
	whole, fraction, _ := strings.Cut(s, ".")
	if !reDigits.MatchString(whole) && !reGroupedDigits.MatchString(whole) || fraction != "" && !reDigits.MatchString(fraction) {
		return 0, false, bad
	}
	fraction = strings.TrimRight(fraction, "0")
	if len(fraction) > 3 {
		return 0, false, bad
	}
	units, err := strconv.ParseInt(strings.ReplaceAll(whole, ",", ""), 10, 64)
	if err != nil || units >= math.MaxInt64/rules.AmountScale {
		return 0, false, bad
	}
	thousandths, err := strconv.ParseInt((fraction + "000")[:3], 10, 64)
	if err != nil {
		return 0, false, bad
	}
	amount := units*rules.AmountScale + thousandths
	if negative || signs == 1 {
		amount = -amount
	}
	return amount, true, nil
}

type dateParser func(string) (string, bool)

func newDateParser(format string) dateParser {
	if format == "" {
		format = time.DateOnly
	}
	lower := strings.ToLower(format)
	if !strings.Contains(lower, "yyy") || strings.Contains(lower, "yyyy") {
		layout := format
		if strings.Contains(lower, "yyyy") {
			layout = strings.NewReplacer("yyyy", "2006", "mm", "01", "dd", "02").Replace(lower)
		}
		return func(text string) (string, bool) {
			d, err := time.Parse(layout, strings.TrimSpace(halfWidth(text)))
			return d.Format(time.DateOnly), err == nil
		}
	}
	part := `(\d{1,2})`
	if strings.Contains(lower, "yyymm") {
		part = `(\d{2})`
	}
	expr := strings.NewReplacer("yyy", `(\d{2,3})`, "mm", part, "dd", part).Replace(regexp.QuoteMeta(lower))
	rx := regexp.MustCompile("^" + expr + "$")
	return func(text string) (string, bool) {
		m := rx.FindStringSubmatch(strings.TrimSpace(halfWidth(text)))
		if len(m) != 4 {
			return "", false
		}
		year, _ := strconv.Atoi(m[1])
		date := fmt.Sprintf("%04d-%02s-%02s", year+rocYearOffset, m[2], m[3])
		return date, validDate(date)
	}
}

func checkDateFormat(format string) error {
	lower := strings.ToLower(format)
	sample := "2006-01-02"
	if strings.Contains(lower, "yyyy") {
		sample = strings.NewReplacer("yyyy", "2006", "mm", "01", "dd", "02").Replace(lower)
	} else if strings.Contains(lower, "yyy") {
		sample = strings.NewReplacer("yyy", "095", "mm", "01", "dd", "02").Replace(lower)
	} else if format != "" {
		sample = format
	}
	if date, ok := newDateParser(format)(sample); !ok || date != "2006-01-02" {
		return errors.New("date_format 要有年、月、日，例如 yyyy/mm/dd 或民國年的 yyy/mm/dd")
	}
	return nil
}

func cleanCell(s string) string {
	s = strings.TrimSpace(s)
	if inner, ok := strings.CutPrefix(s, `="`); ok {
		s = strings.TrimSuffix(inner, `"`)
	}
	return strings.Join(strings.Fields(s), " ")
}

func columnKey(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(halfWidth(s)), ""))
}

type columnIndexes struct {
	date, description, debit, credit, amount, balance, externalID, counterparty, note int
}

func (c columnIndexes) last() int {
	return max(c.date, c.description, c.debit, c.credit, c.amount, c.balance, c.externalID, c.counterparty, c.note)
}

func (c Columns) names() []string {
	var out []string
	for _, name := range []string{c.Date, c.Description, c.Debit, c.Credit, c.Amount, c.Balance, c.ExternalID, c.Counterparty, c.Note} {
		if name != "" && !strings.HasPrefix(name, "#") {
			out = append(out, name)
		}
	}
	return out
}

func (c Columns) positional() bool { return len(c.names()) == 0 }

func (c Columns) resolve(header []string) (columnIndexes, error) {
	var out columnIndexes
	for _, f := range []struct {
		field string
		name  string
		at    *int
	}{
		{"date", c.Date, &out.date}, {"description", c.Description, &out.description}, {"debit", c.Debit, &out.debit}, {"credit", c.Credit, &out.credit},
		{"amount", c.Amount, &out.amount}, {"balance", c.Balance, &out.balance}, {"external_id", c.ExternalID, &out.externalID},
		{"counterparty", c.Counterparty, &out.counterparty}, {"note", c.Note, &out.note},
	} {
		*f.at = -1
		if f.name == "" {
			continue
		}
		if digits, ok := strings.CutPrefix(f.name, "#"); ok {
			n, err := strconv.Atoi(digits)
			if err != nil || n < 1 {
				return columnIndexes{}, fmt.Errorf("%s 的欄位編號無效，第 1 欄是 #1", f.field)
			}
			*f.at = n - 1
			continue
		}
		for i, h := range header {
			if columnKey(h) == columnKey(f.name) {
				*f.at = i
				break
			}
		}
		if *f.at < 0 {
			return columnIndexes{}, fmt.Errorf("對帳單裡找不到 %s 對映的欄位", f.field)
		}
	}
	return out, nil
}

func columnsOfGroups(rx *regexp.Regexp) Columns {
	named := func(name string) string {
		if rx.SubexpIndex(name) < 0 {
			return ""
		}
		return name
	}
	return Columns{
		Date: named("date"), Description: named("description"), Debit: named("debit"), Credit: named("credit"), Amount: named("amount"),
		Balance: named("balance"), ExternalID: named("external_id"), Counterparty: named("counterparty"), Note: named("note"),
	}
}

type parsedRow struct {
	StatementLine
	number       int
	checkpoint   bool
	wantsBalance bool
	assumedSign  bool
}

type rowReader struct {
	at          columnIndexes
	dateHeader  string
	width       int
	signed      bool
	assumesSign bool
	skipsText   bool
	ignored     *regexp.Regexp
	parseDate   dateParser
}

func (p Profile) rowReader(at columnIndexes, header []string) (rowReader, error) {
	r := rowReader{at: at, signed: p.SignedDebitCredit, parseDate: newDateParser(p.DateFormat)}
	if at.date >= 0 && at.date < len(header) {
		r.dateHeader = columnKey(header[at.date])
	}
	if p.IgnoreRowRegex == "" {
		return r, nil
	}
	var err error
	r.ignored, err = compileField("ignore_row_regex", p.IgnoreRowRegex)
	return r, err
}

func (r rowReader) skips(line string) bool { return r.ignored != nil && r.ignored.MatchString(line) }

func rowError(number int, reason string) error {
	return fmt.Errorf("對帳單第 %d 列%s。不是明細時用 ignore_row_regex 略過", number, reason)
}

func (r rowReader) lines(rows [][]string) ([]parsedRow, error) {
	var out []parsedRow
	for i, row := range rows {
		if strings.TrimSpace(strings.Join(row, "")) == "" || r.skips(strings.Join(row, " ")) {
			continue
		}
		if r.width > 0 && len(row) != r.width {
			return nil, rowError(i+1, fmt.Sprintf("有 %d 欄，應該有 %d 欄（可以用 expected_columns 指定）", len(row), r.width))
		}
		next, continued, err := r.line(i+1, row)
		if err != nil {
			return nil, err
		}
		if next != nil {
			out = append(out, *next)
			continue
		}
		if !continued || len(out) == 0 || out[len(out)-1].checkpoint {
			continue
		}
		last := &out[len(out)-1]
		last.Description = joinText(last.Description, r.cell(row, r.at.description))
		last.CounterpartyRaw = joinText(last.CounterpartyRaw, r.cell(row, r.at.counterparty))
		last.Note = joinText(last.Note, r.cell(row, r.at.note))
		if max(len(last.Description), len(last.CounterpartyRaw), len(last.Note)) > maxCellBytes {
			return nil, fmt.Errorf("%w：第 %d 列的續行太長", ErrInputTooLarge, i+1)
		}
	}
	return out, nil
}

func (r rowReader) cell(row []string, at int) string {
	if at < 0 || at >= len(row) {
		return ""
	}
	return cleanCell(row[at])
}

func (r rowReader) line(number int, row []string) (line *parsedRow, continued bool, err error) {
	dateText := r.cell(row, r.at.date)
	if r.dateHeader != "" && columnKey(dateText) == r.dateHeader {
		return nil, false, nil
	}
	amount, moved, err := r.amount(row)
	if err != nil {
		return nil, false, rowError(number, err.Error())
	}
	balance, hasBalance, err := parseAmount(r.cell(row, r.at.balance))
	if err != nil {
		return nil, false, rowError(number, "的餘額無法解讀")
	}
	date, dated := r.parseDate(dateText)
	out := parsedRow{number: number, checkpoint: !moved, wantsBalance: r.at.balance >= 0, assumedSign: r.assumesSign, StatementLine: StatementLine{Date: date}}
	if hasBalance {
		out.BalanceAfterMilli = &balance
	}
	switch {
	case moved && !dated:
		return nil, false, rowError(number, "有金額，但是日期無法解讀")
	case moved:
		out.AmountMilli, out.Description, out.CounterpartyRaw = amount, r.cell(row, r.at.description), r.cell(row, r.at.counterparty)
		out.ExternalID, out.Note = r.cell(row, r.at.externalID), r.cell(row, r.at.note)
		return &out, false, nil
	case hasBalance:
		return &out, false, nil
	case dated:
		return nil, false, rowError(number, "有日期，但是沒有金額")
	case r.skipsText && strings.IndexFunc(dateText, unicode.IsDigit) != 0 && dateText != "":
		return nil, false, nil
	case dateText != "":
		return nil, false, rowError(number, "的日期無法解讀")
	}
	return nil, true, nil
}

func (r rowReader) amount(row []string) (amount int64, found bool, err error) {
	invalid := errors.New("的金額無法解讀")
	if r.at.amount >= 0 {
		if amount, found, err = parseAmount(r.cell(row, r.at.amount)); err != nil {
			return 0, false, invalid
		}
		return amount, found, nil
	}
	debit, hasDebit, err := parseAmount(r.cell(row, r.at.debit))
	if err != nil {
		return 0, false, invalid
	}
	credit, hasCredit, err := parseAmount(r.cell(row, r.at.credit))
	if err != nil {
		return 0, false, invalid
	}
	if !r.signed && (debit < 0 || credit < 0) {
		return 0, false, errors.New("的支出或存入金額是負數。銀行用負數表示沖正時，設定檔要開啟 signed_debit_credit")
	}
	if !r.signed && debit != 0 && credit != 0 {
		return 0, false, errors.New("同時有支出和存入金額，無法判斷方向")
	}
	return credit - debit, hasDebit || hasCredit, nil
}

func joinText(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	last, _ := lastRune(a)
	if unicode.Is(unicode.Han, last) && unicode.Is(unicode.Han, []rune(b)[0]) {
		return a + b
	}
	return a + " " + b
}

func lastRune(s string) (rune, bool) {
	r := []rune(s)
	if len(r) == 0 {
		return 0, false
	}
	return r[len(r)-1], true
}

func runningBalanceBreak(rows []parsedRow, opening *int64) int {
	var running int64
	known := opening != nil
	if known {
		running = *opening
	}
	for _, row := range rows {
		running += row.AmountMilli
		if row.BalanceAfterMilli == nil {
			continue
		}
		if known && running != *row.BalanceAfterMilli {
			return row.number
		}
		running, known = *row.BalanceAfterMilli, true
	}
	return 0
}

func transactions(rows []parsedRow) []parsedRow {
	return slices.DeleteFunc(slices.Clone(rows), func(r parsedRow) bool { return r.checkpoint })
}

func lastRows(rows []parsedRow, order Order, opening *int64) ([]parsedRow, error) {
	lines := transactions(rows)
	oldest, newest := lines[0], lines[len(lines)-1]
	reversed := slices.Clone(rows)
	slices.Reverse(reversed)
	forward, backward := runningBalanceBreak(rows, opening), runningBalanceBreak(reversed, opening)
	broken := func(number int) error {
		return rowError(number, "的餘額和前一筆明細的餘額加上金額不同")
	}
	switch {
	case order == OrderAsc || order == "" && oldest.Date < newest.Date:
		if forward > 0 {
			return nil, broken(forward)
		}
		return []parsedRow{newest}, nil
	case order == OrderDesc || order == "" && oldest.Date > newest.Date:
		if backward > 0 {
			return nil, broken(backward)
		}
		return []parsedRow{oldest}, nil
	case forward > 0 && backward > 0:
		return nil, broken(forward)
	case forward > 0:
		return []parsedRow{oldest}, nil
	case backward > 0:
		return []parsedRow{newest}, nil
	}
	return []parsedRow{newest, oldest}, nil
}

func (p Profile) statement(text string, rows []parsedRow) (Statement, error) {
	out := Statement{AccountID: p.AccountID}
	for _, row := range transactions(rows) {
		out.Lines = append(out.Lines, row.StatementLine)
	}
	if err := out.setEnding(text, rows, p); err != nil {
		return Statement{}, err
	}
	return out, out.validate()
}

func (s *Statement) setEnding(text string, rows []parsedRow, p Profile) error {
	if err := s.readEnding(text, p); err != nil {
		return err
	}
	opening, _, err := p.readBalance(text, "opening_balance_regex", p.OpeningBalanceRegex)
	if err != nil {
		return err
	}
	if len(s.Lines) > 0 {
		if err := s.checkLastRow(rows, p.Order, opening); err != nil {
			return err
		}
	}
	return s.checkTotal(rows, opening)
}

func (s *Statement) checkLastRow(rows []parsedRow, order Order, opening *int64) error {
	last, err := lastRows(rows, order, opening)
	if err != nil {
		return err
	}
	if s.EndingDate == "" {
		s.EndingDate = last[0].Date
	}
	if s.EndingBalanceMilli != nil {
		known := slices.ContainsFunc(last, func(r parsedRow) bool {
			return r.BalanceAfterMilli == nil || *r.BalanceAfterMilli == *s.EndingBalanceMilli
		})
		if !known {
			return errors.New("對帳單的期末餘額和最後一筆明細的餘額不同，可能有明細沒有讀到")
		}
		return nil
	}
	if !last[0].wantsBalance {
		s.EndingDate = ""
		return nil
	}
	for _, row := range last {
		if row.BalanceAfterMilli == nil {
			return rowError(row.number, "是最後一筆明細，但是沒有餘額")
		}
		if *row.BalanceAfterMilli != *last[0].BalanceAfterMilli {
			return errors.New("無法判斷明細由舊到新還是由新到舊，設定檔要用 order 指定 asc 或 desc")
		}
	}
	s.EndingBalanceMilli = last[0].BalanceAfterMilli
	return nil
}

func (s *Statement) checkTotal(rows []parsedRow, opening *int64) error {
	if opening == nil || s.EndingBalanceMilli == nil {
		if slices.ContainsFunc(rows, func(r parsedRow) bool { return r.assumedSign && !r.checkpoint }) {
			return errors.New("pdf_line_regex 只讀支出或只讀存入，無法確認每筆明細的方向。設定檔要用 opening_balance_regex 核對期初餘額；對帳單真的只有一種方向時，開啟 single_direction")
		}
		return nil
	}
	total := *opening
	for _, line := range s.Lines {
		total += line.AmountMilli
	}
	if total != *s.EndingBalanceMilli {
		return errors.New("期初餘額加上全部明細的金額和期末餘額不同，可能有明細沒有讀到，或支出和存入讀反了")
	}
	return nil
}

func (p Profile) readBalance(text, field, expr string) (*int64, string, error) {
	if expr == "" {
		return nil, "", nil
	}
	rx, err := compileField(field, expr)
	if err != nil {
		return nil, "", err
	}
	m := rx.FindStringSubmatch(text)
	if m == nil {
		return nil, "", fmt.Errorf("對帳單裡找不到 %s 要的餘額", field)
	}
	group := rx.SubexpIndex("balance")
	if group < 0 {
		group = min(1, len(m)-1)
	}
	balance, ok, err := parseAmount(m[group])
	if err != nil || !ok {
		return nil, "", fmt.Errorf("%s 讀到的餘額無法解讀", field)
	}
	at := rx.SubexpIndex("date")
	if at < 0 {
		return &balance, "", nil
	}
	date, ok := newDateParser(p.DateFormat)(m[at])
	if !ok {
		return nil, "", fmt.Errorf("%s 讀到的日期無法解讀", field)
	}
	return &balance, date, nil
}

func (s *Statement) readEnding(text string, p Profile) error {
	balance, date, err := p.readBalance(text, "ending_balance_regex", p.EndingBalanceRegex)
	if err != nil || balance == nil {
		return err
	}
	if date == "" && len(s.Lines) == 0 {
		return errors.New("對帳單沒有明細，ending_balance_regex 要用 (?P<date>…) 讀出期末餘額的日期")
	}
	s.EndingBalanceMilli, s.EndingDate = balance, date
	return nil
}
