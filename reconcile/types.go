package reconcile

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/currency"

	"github.com/JayWu07291/kuramai/rules"
)

const (
	schemaVersion         = 1
	defaultDateWindowDays = 3
	SelfNickname          = "本人"

	MaxStatementBytes = 20 << 20
	maxPages          = 500
	maxRows           = 50_000
	maxCells          = 256
	maxCellBytes      = 4096
)

type Env string

const (
	EnvProd Env = "prod"
	EnvTest Env = "test"
)

func (e Env) Validate() error {
	if e != EnvProd && e != EnvTest {
		return errors.New("環境要是 prod 或 test")
	}
	return nil
}

type Statement struct {
	AccountID          string
	Lines              []StatementLine
	EndingDate         string
	EndingBalanceMilli *int64
}

type StatementLine struct {
	Date              string
	Description       string
	CounterpartyRaw   string
	AmountMilli       int64
	Currency          string
	ExternalID        string
	BalanceAfterMilli *int64
	Note              string
	OrigCurrency      string
	OrigAmountMilli   *int64
}

type Format string

const (
	FormatJSON Format = "json"
	FormatCSV  Format = "csv"
	FormatPDF  Format = "pdf"
)

type Encoding string

const (
	EncodingUTF8 Encoding = "utf-8"
	EncodingBig5 Encoding = "big5"
)

type PDFMode string

const (
	PDFModeAuto   PDFMode = "auto"
	PDFModeTable  PDFMode = "table"
	PDFModeLayout PDFMode = "layout"
)

type Order string

const (
	OrderAsc  Order = "asc"
	OrderDesc Order = "desc"
)

type Columns struct {
	Date         string `json:"date,omitempty"`
	Description  string `json:"description,omitempty"`
	Debit        string `json:"debit,omitempty"`
	Credit       string `json:"credit,omitempty"`
	Amount       string `json:"amount,omitempty"`
	Balance      string `json:"balance,omitempty"`
	ExternalID   string `json:"external_id,omitempty"`
	Counterparty string `json:"counterparty,omitempty"`
	Note         string `json:"note,omitempty"`
}

type Profile struct {
	ID                   string   `json:"id"`
	Name                 string   `json:"name"`
	Format               Format   `json:"format"`
	AccountID            string   `json:"account_id"`
	Encoding             Encoding `json:"encoding,omitempty"`
	Delimiter            string   `json:"delimiter,omitempty"`
	SkipRows             int      `json:"skip_rows,omitempty"`
	DateFormat           string   `json:"date_format,omitempty"`
	Columns              Columns  `json:"columns"`
	IgnoreRowRegex       string   `json:"ignore_row_regex,omitempty"`
	PDFMode              PDFMode  `json:"pdf_mode,omitempty"`
	PDFLineRegex         string   `json:"pdf_line_regex,omitempty"`
	EndingBalanceRegex   string   `json:"ending_balance_regex,omitempty"`
	OpeningBalanceRegex  string   `json:"opening_balance_regex,omitempty"`
	CounterpartyPatterns []string `json:"counterparty_patterns,omitempty"`
	DateWindowDays       *int     `json:"date_window_days,omitempty"`
	Order                Order    `json:"order,omitempty"`
	SignedDebitCredit    bool     `json:"signed_debit_credit,omitempty"`
	SingleDirection      bool     `json:"single_direction,omitempty"`
	ExpectedColumns      int      `json:"expected_columns,omitempty"`
	MultilineFields      bool     `json:"multiline_fields,omitempty"`
}

func (p Profile) dateWindowDays() int {
	if p.DateWindowDays == nil {
		return defaultDateWindowDays
	}
	return *p.DateWindowDays
}

func (p Profile) Validate() error {
	var errs []error
	if p.ID == "" {
		errs = append(errs, errors.New("設定檔缺少 id"))
	}
	if p.AccountID == "" {
		errs = append(errs, errors.New("設定檔缺少 account_id"))
	}
	if !slices.Contains([]Format{FormatJSON, FormatCSV, FormatPDF}, p.Format) {
		errs = append(errs, errors.New("format 要是 json、csv 或 pdf"))
	}
	if !slices.Contains([]Encoding{"", EncodingUTF8, EncodingBig5}, p.Encoding) {
		errs = append(errs, errors.New("encoding 要是 utf-8 或 big5"))
	}
	if !slices.Contains([]PDFMode{"", PDFModeAuto, PDFModeTable, PDFModeLayout}, p.PDFMode) {
		errs = append(errs, errors.New("pdf_mode 要是 auto、table 或 layout"))
	}
	if !slices.Contains([]Order{"", OrderAsc, OrderDesc}, p.Order) {
		errs = append(errs, errors.New("order 要是 asc 或 desc"))
	}
	if _, err := p.comma(); err != nil {
		errs = append(errs, err)
	}
	if err := checkDateFormat(p.DateFormat); err != nil {
		errs = append(errs, err)
	}
	if p.SkipRows < 0 {
		errs = append(errs, fmt.Errorf("skip_rows 不得是負數，收到 %d", p.SkipRows))
	}
	if p.ExpectedColumns < 0 || p.ExpectedColumns > maxCells {
		errs = append(errs, fmt.Errorf("expected_columns 要在 0 到 %d 之間，收到 %d", maxCells, p.ExpectedColumns))
	}
	if p.dateWindowDays() < 0 {
		errs = append(errs, fmt.Errorf("date_window_days 不得是負數，收到 %d", p.dateWindowDays()))
	}
	if p.Format == FormatPDF && p.PDFMode == PDFModeLayout && p.PDFLineRegex == "" {
		errs = append(errs, errors.New("pdf_mode 是 layout 時要有 pdf_line_regex"))
	}
	readsColumns := p.Format == FormatCSV || p.Format == FormatPDF && (p.PDFMode == PDFModeTable || p.PDFLineRegex == "")
	if readsColumns {
		errs = append(errs, p.Columns.validate())
	}
	for _, field := range []struct{ name, expr string }{{"ignore_row_regex", p.IgnoreRowRegex}, {"ending_balance_regex", p.EndingBalanceRegex}, {"opening_balance_regex", p.OpeningBalanceRegex}} {
		if _, err := compileField(field.name, field.expr); err != nil {
			errs = append(errs, err)
		}
	}
	if rx, err := compileField("pdf_line_regex", p.PDFLineRegex); err != nil {
		errs = append(errs, err)
	} else if p.PDFLineRegex != "" {
		errs = append(errs, columnsOfGroups(rx).validate())
	}
	if _, err := compilePatterns(p.CounterpartyPatterns); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func compileField(name, expr string) (*regexp.Regexp, error) {
	rx, err := regexp.Compile(expr)
	if err != nil {
		return nil, fmt.Errorf("%s 不是有效的正規表示式", name)
	}
	return rx, nil
}

func (c Columns) validate() error {
	if c.Date == "" {
		return errors.New("欄位對映缺少 date")
	}
	if c.Amount == "" && c.Debit == "" && c.Credit == "" {
		return errors.New("欄位對映缺少 amount，或 debit 和 credit")
	}
	if c.Amount != "" && (c.Debit != "" || c.Credit != "") {
		return errors.New("欄位對映的 amount 不得和 debit、credit 同時使用")
	}
	return nil
}

func compilePatterns(exprs []string) ([]*regexp.Regexp, error) {
	out := make([]*regexp.Regexp, len(exprs))
	for i, expr := range exprs {
		rx, err := compileField(fmt.Sprintf("counterparty_patterns 第 %d 個", i+1), expr)
		if err != nil {
			return nil, err
		}
		out[i] = rx
	}
	return out, nil
}

type NicknameRule struct {
	ID       string   `json:"id,omitempty"`
	Nickname string   `json:"nickname"`
	Patterns []string `json:"patterns"`
}

type NicknameConfig struct {
	SelfNames      []string       `json:"self_names"`
	Counterparties []NicknameRule `json:"counterparties"`
}

type SanitizedLine struct {
	Date                 string `json:"date"`
	Description          string `json:"description"`
	CounterpartyNickname string `json:"counterparty_nickname,omitempty"`
	AmountMilli          int64  `json:"amount_milli"`
	Currency             string `json:"currency"`
	BalanceAfterMilli    *int64 `json:"balance_after_milli,omitempty"`
	Note                 string `json:"note,omitempty"`
	OrigCurrency         string `json:"orig_currency,omitempty"`
	OrigAmountMilli      *int64 `json:"orig_amount_milli,omitempty"`
	Fingerprint          string `json:"fingerprint"`
}

type ItemStatus string

const (
	StatusMatchedAuto ItemStatus = "matched_auto"
	StatusPending     ItemStatus = "pending"
	StatusResolved    ItemStatus = "resolved"
	StatusIgnored     ItemStatus = "ignored"
)

type Action string

const (
	ActionMatch        Action = "match"
	ActionAdjustAmount Action = "adjust_amount"
	ActionSettleFX     Action = "settle_fx"
	ActionAddTx        Action = "add_tx"
	ActionIgnore       Action = "ignore"
)

type NewTx struct {
	Kind                rules.Kind          `json:"kind"`
	Date                string              `json:"date,omitempty"`
	Item                string              `json:"item,omitempty"`
	Note                string              `json:"note,omitempty"`
	SubcategoryID       string              `json:"subcategory_id,omitempty"`
	MerchantID          string              `json:"merchant_id,omitempty"`
	PaymentMethod       rules.PaymentMethod `json:"payment_method,omitempty"`
	UseOriginalCurrency bool                `json:"use_original_currency,omitempty"`
	OtherAccountID      string              `json:"other_account_id,omitempty"`
	OtherAmountMilli    *int64              `json:"other_amount_milli,omitempty"`
	TagIDs              []string            `json:"tag_ids,omitempty"`
}

type Resolution struct {
	Action Action `json:"action"`
	TxID   string `json:"tx_id,omitempty"`
	NewTx  *NewTx `json:"new_tx,omitempty"`
}

type ResolutionInput struct {
	Action             Action `json:"action"`
	TxID               string `json:"tx_id,omitempty"`
	NewTx              *NewTx `json:"new_tx,omitempty"`
	ExpectedSessionID  string `json:"expected_session_id"`
	ExpectedRevisionID string `json:"expected_revision_id"`
}

type TxSnapshot struct {
	Kind          rules.Kind `json:"kind"`
	Date          string     `json:"date"`
	AccountDelta  int64      `json:"account_delta"`
	Currency      string     `json:"currency"`
	Amount        int64      `json:"amount"`
	SubcategoryID string     `json:"subcategory_id,omitempty"`
	PeerAccountID string     `json:"peer_account_id,omitempty"`
	PeerDelta     int64      `json:"peer_delta,omitempty"`
	IsEstimate    bool       `json:"is_estimate,omitempty"`
	PendingFill   bool       `json:"pending_fill,omitempty"`
	MerchantID    string     `json:"merchant_id,omitempty"`
	ItemDigest    string     `json:"item_digest"`
	NoteDigest    string     `json:"note_digest"`
	UpdatedAt     string     `json:"updated_at"`
}

type SessionItem struct {
	ID             string        `json:"id"`
	Line           SanitizedLine `json:"line"`
	Status         ItemStatus    `json:"status"`
	CandidateTxIDs []string      `json:"candidate_tx_ids"`
	ExactTxIDs     []string      `json:"exact_tx_ids"`
	Resolution     *Resolution   `json:"resolution,omitempty"`
	Target         *TxSnapshot   `json:"target,omitempty"`
	Expected       *TxSnapshot   `json:"expected,omitempty"`
	Invalidated    bool          `json:"invalidated,omitempty"`
}

type Session struct {
	SchemaVersion        int           `json:"schema_version"`
	Env                  Env           `json:"env"`
	SessionID            string        `json:"session_id"`
	Revision             int64         `json:"revision"`
	RevisionID           string        `json:"revision_id"`
	DecisionDigest       string        `json:"decision_digest"`
	AccountID            string        `json:"account_id"`
	ProfileID            string        `json:"profile_id,omitempty"`
	CounterpartyPatterns []string      `json:"counterparty_patterns,omitempty"`
	LedgerVersion        int64         `json:"ledger_version"`
	LedgerDigest         string        `json:"ledger_digest"`
	CreatedAt            time.Time     `json:"created_at"`
	DateWindowDays       int           `json:"date_window_days"`
	EndingDate           string        `json:"ending_date,omitempty"`
	EndingBalanceMilli   *int64        `json:"ending_balance_milli,omitempty"`
	AlreadyCommitted     int           `json:"already_committed"`
	Items                []SessionItem `json:"items"`
}

type BalanceAssertion struct {
	EndingDate          string `json:"ending_date"`
	ExpectedEndingMilli int64  `json:"expected_ending_milli"`
	ComputedEndingMilli int64  `json:"computed_ending_milli"`
	DiffMilli           int64  `json:"diff_milli"`
	Matched             bool   `json:"matched"`
}

type LedgerState struct {
	Version  int64
	Account  rules.PaymentAccount
	Accounts map[string]rules.PaymentAccount
	Rows     []rules.TransactionRow
}

var (
	ErrUnmappedCounterparty = errors.New("對帳單上有還沒設定對象暱稱的對象")
	ErrBalanceMismatch      = errors.New("餘額斷言不符")
	ErrSessionExists        = errors.New("這個付款帳戶已經有進行中的對帳")
	ErrSessionNotFound      = errors.New("這個付款帳戶沒有進行中的對帳")
	ErrIncorrectPassword    = errors.New("密碼不正確")
	ErrProfileNotFound      = errors.New("找不到這個設定檔")
	ErrPasswordNotFound     = errors.New("這個設定檔沒有保存的密碼")
	ErrNicknameNotFound     = errors.New("找不到這個對象暱稱")
	ErrInvalidNickname      = errors.New("對象暱稱設定無效")
	ErrAccountMismatch      = errors.New("設定檔屬於別的付款帳戶")
	ErrItemNotFound         = errors.New("找不到這筆明細")
	ErrStaleSession         = errors.New("帳本版本已經改變，要先重新整理對帳")
	ErrPendingItems         = errors.New("還有待確認的明細")
	ErrInvalidResolution    = errors.New("這個決定不能用在這筆明細")
	ErrSettleUnsupported    = errors.New("呼叫端沒有提供估算金額的核銷方式")
	ErrEnvMismatch          = errors.New("環境不符")
	ErrStoreNotEmpty        = errors.New("這個環境已經有對帳資料")
	ErrSessionConflict      = errors.New("對帳草稿已經被別的操作改過，要重新讀取")
	ErrExternalIDConflict   = errors.New("同一個外部序號對應到內容不同的明細")
	ErrUnsafePath           = errors.New("本機對帳資料夾裡有連結或不是一般檔案的項目")
	ErrInputTooLarge        = errors.New("檔案超過可以處理的大小")
)

type UnmappedCounterpartyError struct {
	Names []string
}

func (e *UnmappedCounterpartyError) Error() string {
	return fmt.Sprintf("%v（%d 個）", ErrUnmappedCounterparty, len(e.Names))
}

func (e *UnmappedCounterpartyError) Unwrap() error { return ErrUnmappedCounterparty }

type BalanceMismatchError struct {
	BalanceAssertion
}

func (e *BalanceMismatchError) Error() string {
	return fmt.Sprintf("%v：%s 的期末餘額是 %d，帳上餘額是 %d，差 %d（千分之一單位）", ErrBalanceMismatch, e.EndingDate, e.ExpectedEndingMilli, e.ComputedEndingMilli, e.DiffMilli)
}

func (e *BalanceMismatchError) Unwrap() error { return ErrBalanceMismatch }

func invalidResolution(reason string) error {
	return fmt.Errorf("%w：%s", ErrInvalidResolution, reason)
}

func validDate(date string) bool {
	d, err := time.Parse(time.DateOnly, date)
	return err == nil && d.Year() > 0
}

func validCurrency(code string) bool {
	if len(code) != 3 || strings.Trim(code, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
		return false
	}
	_, err := currency.ParseISO(code)
	return err == nil
}

func (s Statement) validate() error {
	if len(s.Lines) > maxRows {
		return fmt.Errorf("%w：明細最多 %d 筆", ErrInputTooLarge, maxRows)
	}
	if (s.EndingBalanceMilli == nil) != (s.EndingDate == "") {
		return errors.New("期末餘額和它的日期要一起給")
	}
	if s.EndingDate != "" && !validDate(s.EndingDate) {
		return errors.New("期末餘額的日期必須是 YYYY-MM-DD 格式")
	}
	for i, line := range s.Lines {
		if !validDate(line.Date) {
			return fmt.Errorf("第 %d 筆明細的 date 必須是 YYYY-MM-DD 格式的日期", i+1)
		}
		if (line.OrigCurrency == "") != (line.OrigAmountMilli == nil) {
			return fmt.Errorf("第 %d 筆明細的原幣幣別和原幣金額要一起給", i+1)
		}
		for _, field := range []struct{ name, code string }{{"currency", line.Currency}, {"orig_currency", line.OrigCurrency}} {
			if field.code != "" && !validCurrency(strings.ToUpper(field.code)) {
				return fmt.Errorf("第 %d 筆明細的 %s 不是有效的幣別代碼", i+1, field.name)
			}
		}
		for _, field := range []struct{ name, text string }{
			{"description", line.Description}, {"counterparty", line.CounterpartyRaw}, {"note", line.Note}, {"external_id", line.ExternalID},
		} {
			if len(field.text) > maxCellBytes {
				return fmt.Errorf("%w：第 %d 筆明細的 %s 太長", ErrInputTooLarge, i+1, field.name)
			}
		}
		if s.EndingDate != "" && line.Date > s.EndingDate {
			return fmt.Errorf("第 %d 筆明細的日期晚於期末餘額的日期", i+1)
		}
	}
	return nil
}

func (s Statement) forAccount(account rules.PaymentAccount) (Statement, error) {
	if s.AccountID != "" && s.AccountID != account.ID {
		return Statement{}, errors.New("對帳單的付款帳戶和要對帳的付款帳戶不同")
	}
	if account.Kind == rules.AccountInvestment {
		return Statement{}, errors.New("投資帳戶沒有餘額斷言，不能對帳")
	}
	if err := s.validate(); err != nil {
		return Statement{}, err
	}
	s.AccountID, s.Lines = account.ID, slices.Clone(s.Lines)
	for i := range s.Lines {
		line := &s.Lines[i]
		line.Currency, line.OrigCurrency = strings.ToUpper(line.Currency), strings.ToUpper(line.OrigCurrency)
		if line.Currency == "" {
			line.Currency = account.Currency
		}
		if line.Currency != account.Currency {
			return Statement{}, fmt.Errorf("第 %d 筆明細的 currency 和付款帳戶的幣別 %s 不同", i+1, account.Currency)
		}
	}
	return s, nil
}
