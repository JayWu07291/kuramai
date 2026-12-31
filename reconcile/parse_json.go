package reconcile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

type statementJSON struct {
	SchemaVersion      int               `json:"schema_version"`
	AccountID          string            `json:"account_id"`
	EndingDate         string            `json:"ending_date"`
	EndingBalanceMilli *int64            `json:"ending_balance_milli"`
	Lines              []json.RawMessage `json:"lines"`
}

type statementLineJSON struct {
	Date              string `json:"date"`
	Description       string `json:"description"`
	Counterparty      string `json:"counterparty"`
	AmountMilli       *int64 `json:"amount_milli"`
	Currency          string `json:"currency"`
	ExternalID        string `json:"external_id"`
	BalanceAfterMilli *int64 `json:"balance_after_milli"`
	Note              string `json:"note"`
	OrigCurrency      string `json:"orig_currency"`
	OrigAmountMilli   *int64 `json:"orig_amount_milli"`
}

var (
	errJSONSyntax  = errors.New("不是有效的 JSON")
	errJSONUnknown = errors.New("有不認得的欄位")
	errJSONType    = errors.New("有欄位的型別不對")
	errJSONExtra   = errors.New("JSON 後面還有多餘的內容")
	statementNames = []string{
		"schema_version", "account_id", "ending_date", "ending_balance_milli", "lines", "date", "description", "counterparty", "amount_milli",
		"currency", "external_id", "balance_after_milli", "note", "orig_currency", "orig_amount_milli",
	}
)

func decodeStrict(data []byte, into any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		var typed *json.UnmarshalTypeError
		switch {
		case errors.As(err, &typed) && slices.Contains(statementNames, typed.Field):
			return fmt.Errorf("%s 的型別不對", typed.Field)
		case errors.As(err, &typed):
			return errJSONType
		case strings.HasPrefix(err.Error(), "json: unknown field "):
			return errJSONUnknown
		}
		return errJSONSyntax
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return errJSONExtra
	}
	return nil
}

func ParseJSON(data []byte) (Statement, error) {
	if err := checkSize(data); err != nil {
		return Statement{}, err
	}
	var in statementJSON
	if err := decodeStrict(bytes.TrimPrefix(data, utf8BOM), &in); err != nil {
		return Statement{}, fmt.Errorf("標準化對帳單無效：%w", err)
	}
	if in.SchemaVersion != schemaVersion {
		return Statement{}, fmt.Errorf("標準化對帳單的 schema_version 要是 %d，收到 %d", schemaVersion, in.SchemaVersion)
	}
	if in.AccountID == "" {
		return Statement{}, errors.New("標準化對帳單缺少 account_id")
	}
	if len(in.Lines) > maxRows {
		return Statement{}, fmt.Errorf("%w：明細最多 %d 筆", ErrInputTooLarge, maxRows)
	}
	out := Statement{AccountID: in.AccountID, EndingDate: in.EndingDate, EndingBalanceMilli: in.EndingBalanceMilli}
	for i, raw := range in.Lines {
		var line statementLineJSON
		if err := decodeStrict(raw, &line); err != nil {
			return Statement{}, fmt.Errorf("第 %d 筆明細無效：%w", i+1, err)
		}
		if line.AmountMilli == nil {
			return Statement{}, fmt.Errorf("第 %d 筆明細缺少 amount_milli", i+1)
		}
		out.Lines = append(out.Lines, StatementLine{
			Date: line.Date, Description: line.Description, CounterpartyRaw: line.Counterparty, AmountMilli: *line.AmountMilli,
			Currency: line.Currency, ExternalID: line.ExternalID, BalanceAfterMilli: line.BalanceAfterMilli, Note: line.Note,
			OrigCurrency: line.OrigCurrency, OrigAmountMilli: line.OrigAmountMilli,
		})
	}
	return out, out.validate()
}

func checkSize(data []byte) error {
	if len(data) > maxStatementBytes {
		return fmt.Errorf("%w：檔案最多 %d MiB", ErrInputTooLarge, maxStatementBytes>>20)
	}
	return nil
}
