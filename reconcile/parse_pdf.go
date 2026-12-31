package reconcile

import (
	"errors"
	"fmt"
	"strings"

	"github.com/razvandimescu/gopdf/pdf"
)

func ParsePDF(data []byte, p Profile, password string) (out Statement, err error) {
	defer func() {
		if recover() != nil {
			out, err = Statement{}, errors.New("PDF 的內容損壞，無法讀取")
		}
	}()
	if err := p.Validate(); err != nil {
		return Statement{}, err
	}
	if err := checkSize(data); err != nil {
		return Statement{}, err
	}
	doc, err := pdf.OpenBytes(data, pdf.WithPassword(password))
	if errors.Is(err, pdf.ErrWrongPassword) || errors.Is(err, pdf.ErrEncrypted) {
		return Statement{}, ErrIncorrectPassword
	}
	if err != nil {
		return Statement{}, errors.New("打不開 PDF 對帳單，檔案可能損壞")
	}
	text, err := layoutText(doc)
	if err != nil {
		return Statement{}, err
	}
	parsed, err := pdfLines(doc, text, p)
	if err != nil {
		return Statement{}, err
	}
	return p.statement(text, parsed)
}

var (
	errPDFText  = errors.New("讀不出 PDF 的文字")
	errPDFTable = errors.New("讀不出 PDF 的表格")
	errNoTable  = errors.New("PDF 裡找不到明細表格")
)

func layoutText(doc *pdf.Document) (string, error) {
	if doc.NumPages() > maxPages {
		return "", fmt.Errorf("%w：PDF 最多 %d 頁", ErrInputTooLarge, maxPages)
	}
	var out strings.Builder
	for i := range doc.NumPages() {
		page, err := doc.Page(i).LayoutText()
		if err != nil {
			return "", errPDFText
		}
		if out.Len()+len(page) > maxStatementBytes {
			return "", fmt.Errorf("%w：PDF 的文字太多", ErrInputTooLarge)
		}
		out.WriteString(page + "\n")
	}
	return out.String(), nil
}

func pdfLines(doc *pdf.Document, text string, p Profile) ([]parsedRow, error) {
	if p.PDFMode == PDFModeLayout {
		return layoutLines(text, p)
	}
	lines, err := tableLines(doc, p)
	if !errors.Is(err, errNoTable) || p.PDFMode == PDFModeTable || p.PDFLineRegex == "" {
		return lines, err
	}
	fallback, layoutErr := layoutLines(text, p)
	if layoutErr != nil {
		return nil, errors.Join(err, layoutErr)
	}
	return fallback, nil
}

func tableLines(doc *pdf.Document, p Profile) ([]parsedRow, error) {
	if err := p.Columns.validate(); err != nil {
		return nil, fmt.Errorf("%w：%w", errNoTable, err)
	}
	tables, err := doc.Tables()
	if err != nil {
		return nil, errPDFTable
	}
	lines, err := linesFromTables(tables, p)
	if !errors.Is(err, errNoTable) || p.Columns.positional() {
		return lines, err
	}
	pages := make([][]pdf.TextSpan, doc.NumPages())
	for i := range pages {
		spans, spanErr := doc.Page(i).TextSpans()
		if spanErr != nil {
			return nil, errPDFTable
		}
		pages[i] = spans
	}
	table := pdf.FindTableAcrossPages(pages, &pdf.TableOpts{Headers: p.Columns.names()})
	if table == nil {
		return nil, err
	}
	return linesFromTables([]pdf.Table{*table}, p)
}

func linesFromTables(tables []pdf.Table, p Profile) ([]parsedRow, error) {
	var rows [][]string
	var names []string
	var at columnIndexes
	missing := errNoTable
	found := false
	for _, table := range tables {
		header := make([]string, len(table.Columns))
		for i, c := range table.Columns {
			header[i] = c.Name
		}
		resolved, err := p.Columns.resolve(header)
		if err == nil && resolved.last() >= len(header) {
			err = errors.New("表格的欄位比設定檔的欄位編號少")
		}
		if err != nil {
			missing = fmt.Errorf("%w：%w", errNoTable, err)
			continue
		}
		if found && resolved != at {
			return nil, errors.New("PDF 裡有 2 個欄位順序不同的明細表格")
		}
		found, at, names = true, resolved, header
		for i := range table.Rows {
			row := make([]string, len(header))
			for j := range header {
				row[j] = table.CellText(i, j)
			}
			rows = append(rows, row)
			if err := checkRow(len(rows), row); err != nil {
				return nil, err
			}
		}
	}
	if !found {
		return nil, missing
	}
	reader, err := p.rowReader(at, names)
	if err != nil {
		return nil, err
	}
	reader.skipsText = true
	return reader.lines(rows)
}

func layoutLines(text string, p Profile) ([]parsedRow, error) {
	rx, err := compileField("pdf_line_regex", p.PDFLineRegex)
	if err != nil {
		return nil, err
	}
	at, err := columnsOfGroups(rx).resolve(rx.SubexpNames())
	if err != nil {
		return nil, err
	}
	reader, err := p.rowReader(at, nil)
	if err != nil {
		return nil, err
	}
	reader.assumesSign = !p.SingleDirection && at.amount < 0 && (at.debit < 0 || at.credit < 0)
	var rows [][]string
	number := 0
	for line := range strings.Lines(text) {
		number++
		line = strings.TrimRight(line, "\r\n")
		if m := rx.FindStringSubmatch(line); m != nil {
			rows = append(rows, m)
			if err := checkRow(len(rows), m); err != nil {
				return nil, err
			}
			continue
		}
		words := strings.Fields(line)
		if len(words) == 0 || reader.skips(line) {
			continue
		}
		if _, dated := reader.parseDate(words[0]); dated {
			return nil, fmt.Errorf("PDF 第 %d 行以日期開頭，但是不符合 pdf_line_regex。不是明細時用 ignore_row_regex 略過", number)
		}
	}
	if len(rows) == 0 {
		return nil, errors.New("PDF 裡沒有符合 pdf_line_regex 的明細")
	}
	return reader.lines(rows)
}
