package reconcile

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/traditionalchinese"
)

var utf8BOM = []byte("\xEF\xBB\xBF")

func (p Profile) comma() (rune, error) {
	if p.Delimiter == "" {
		return ',', nil
	}
	r, size := utf8.DecodeRuneInString(p.Delimiter)
	if size != len(p.Delimiter) || r == utf8.RuneError || r == '"' || r == '\r' || r == '\n' {
		return 0, errors.New("delimiter 要是 1 個字元")
	}
	return r, nil
}

func (p Profile) decodeText(data []byte) (string, error) {
	if p.Encoding == EncodingBig5 {
		out, err := traditionalchinese.Big5.NewDecoder().Bytes(data)
		if err != nil || bytes.ContainsRune(out, utf8.RuneError) {
			return "", errors.New("對帳單不是有效的 Big5 文字")
		}
		return string(out), nil
	}
	data = bytes.TrimPrefix(data, utf8BOM)
	if !utf8.Valid(data) {
		return "", errors.New("對帳單不是有效的 UTF-8 文字，設定檔的 encoding 可能要改成 big5")
	}
	return string(data), nil
}

func ParseCSV(data []byte, p Profile) (Statement, error) {
	if err := p.Validate(); err != nil {
		return Statement{}, err
	}
	if err := checkSize(data); err != nil {
		return Statement{}, err
	}
	text, err := p.decodeText(data)
	if err != nil {
		return Statement{}, err
	}
	rows, err := p.csvRows(text)
	if err != nil {
		return Statement{}, err
	}
	var header []string
	if !p.Columns.positional() {
		if len(rows) == 0 {
			return Statement{}, errors.New("對帳單沒有欄名")
		}
		header, rows = rows[0], rows[1:]
	}
	at, err := p.Columns.resolve(header)
	if err != nil {
		return Statement{}, err
	}
	reader, err := p.rowReader(at, header)
	if err != nil {
		return Statement{}, err
	}
	reader.width = max(len(header), at.last()+1)
	if p.ExpectedColumns > 0 {
		reader.width = p.ExpectedColumns
	}
	if at.last() >= reader.width {
		return Statement{}, errors.New("欄位對映的編號超過 expected_columns")
	}
	parsed, err := reader.lines(rows)
	if err != nil {
		return Statement{}, err
	}
	return p.statement(text, parsed)
}

func withoutFormulaQuotes(text string, comma rune) string {
	rx := regexp.MustCompile(`(?m)(^|` + regexp.QuoteMeta(string(comma)) + `)="([^"\r\n]*)"`)
	return rx.ReplaceAllString(text, `$1"$2"`)
}

func (p Profile) csvRows(text string) ([][]string, error) {
	comma, err := p.comma()
	if err != nil {
		return nil, err
	}
	for range p.SkipRows {
		_, rest, found := strings.Cut(text, "\n")
		if !found {
			return nil, fmt.Errorf("對帳單不到 %d 列，skip_rows 太大", p.SkipRows)
		}
		text = rest
	}
	r := csv.NewReader(strings.NewReader(withoutFormulaQuotes(text, comma)))
	r.Comma, r.FieldsPerRecord = comma, -1
	var rows [][]string
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			return rows, nil
		}
		if err != nil {
			return nil, errors.New("對帳單不是有效的 CSV，可能有沒閉合的引號")
		}
		if !p.MultilineFields && slices.ContainsFunc(row, func(cell string) bool { return strings.Contains(cell, "\n") }) {
			return nil, fmt.Errorf("對帳單第 %d 列有跨行的欄位，可能吞掉了下一筆明細。銀行本來就這樣輸出時，設定檔要開啟 multiline_fields", len(rows)+1)
		}
		rows = append(rows, row)
		if err := checkRow(len(rows), row); err != nil {
			return nil, err
		}
	}
}

func checkRow(number int, row []string) error {
	if number > maxRows {
		return fmt.Errorf("%w：最多 %d 列", ErrInputTooLarge, maxRows)
	}
	if len(row) > maxCells {
		return fmt.Errorf("%w：第 %d 列超過 %d 欄", ErrInputTooLarge, number, maxCells)
	}
	for _, cell := range row {
		if len(cell) > maxCellBytes {
			return fmt.Errorf("%w：第 %d 列有太長的欄位", ErrInputTooLarge, number)
		}
	}
	return nil
}
