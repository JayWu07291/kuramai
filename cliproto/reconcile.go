package cliproto

import (
	"context"
	"slices"
	"time"
)

const (
	StatementFormatJSON = "json"
	StatementFormatCSV  = "csv"
	StatementFormatPDF  = "pdf"
)

const (
	ReconcileActionMatch        = "match"
	ReconcileActionAdjustAmount = "adjust_amount"
	ReconcileActionSettleFX     = "settle_fx"
	ReconcileActionBackfill     = "backfill"
	ReconcileActionIgnore       = "ignore"
)

const (
	ReconcileStatusMatchedAuto = "matched_auto"
	ReconcileStatusPending     = "pending"
	ReconcileStatusResolved    = "resolved"
	ReconcileStatusIgnored     = "ignored"
)

type StatementPassword struct {
	Password         string
	UseSavedPassword bool
}

func (p StatementPassword) args() []string {
	var args []string
	if p.Password != "" {
		args = append(args, "--password-stdin")
	}
	if p.UseSavedPassword {
		args = append(args, "--use-saved-password")
	}
	return args
}

type ReconcileStartRequest struct {
	AccountID string
	File      string
	Format    string
	ProfileID string
	StatementPassword
	ShowUnmapped bool
	Sync         bool
}

type ReconcileShowRequest struct {
	AccountID string
}

type ReconcileRefreshRequest struct {
	AccountID string
	Sync      bool
}

type ReconcileAbortRequest struct {
	AccountID string
}

type ReconcileResolveRequest struct {
	AccountID   string                `json:"-"`
	SessionID   string                `json:"session_id"`
	RevisionID  string                `json:"revision_id"`
	Resolutions []ReconcileResolution `json:"resolutions"`
}

type ReconcileResolution struct {
	ItemID string          `json:"item_id"`
	Action string          `json:"action"`
	TxID   string          `json:"tx_id,omitempty"`
	NewTx  *ReconcileNewTx `json:"new_tx,omitempty"`
}

type ReconcileDecision struct {
	Action       string          `json:"action"`
	TxID         string          `json:"tx_id,omitempty"`
	BackfillTxID string          `json:"backfill_tx_id,omitempty"`
	NewTx        *ReconcileNewTx `json:"new_tx,omitempty"`
}

type ReconcileNewTx struct {
	Kind                string   `json:"kind"`
	Date                string   `json:"date,omitempty"`
	Item                string   `json:"item,omitempty"`
	Note                string   `json:"note,omitempty"`
	SubcategoryID       string   `json:"subcategory_id,omitempty"`
	MerchantID          string   `json:"merchant_id,omitempty"`
	PaymentMethod       string   `json:"payment_method,omitempty"`
	UseOriginalCurrency bool     `json:"use_original_currency,omitempty"`
	OtherAccountID      string   `json:"other_account_id,omitempty"`
	OtherAmountMilli    *int64   `json:"other_amount_milli,omitempty"`
	TagIDs              []string `json:"tag_ids,omitempty"`
}

type ReconcileCommitRequest struct {
	AccountID            string
	ExpectedSessionID    string
	ExpectedRevisionID   string
	AllowBalanceMismatch bool
	Sync                 bool
	RateOptions
}

type StatementLine struct {
	Date                 string  `json:"date"`
	Description          string  `json:"description"`
	CounterpartyNickname *string `json:"counterparty_nickname"`
	AmountMilli          int64   `json:"amount_milli"`
	Currency             string  `json:"currency"`
	BalanceAfterMilli    *int64  `json:"balance_after_milli"`
	Note                 *string `json:"note"`
	OrigCurrency         *string `json:"orig_currency"`
	OrigAmountMilli      *int64  `json:"orig_amount_milli"`
}

type StatementSummary struct {
	LineCount    int     `json:"line_count"`
	FirstDate    *string `json:"first_date"`
	LastDate     *string `json:"last_date"`
	InflowMilli  int64   `json:"inflow_milli"`
	OutflowMilli int64   `json:"outflow_milli"`
}

type ReconcileItem struct {
	ID             string             `json:"id"`
	Status         string             `json:"status"`
	Invalidated    bool               `json:"invalidated"`
	Line           StatementLine      `json:"line"`
	CandidateTxIDs []string           `json:"candidate_tx_ids"`
	ExactTxIDs     []string           `json:"exact_tx_ids"`
	Resolution     *ReconcileDecision `json:"resolution"`
}

type ReconcileCounts struct {
	Total            int `json:"total"`
	MatchedAuto      int `json:"matched_auto"`
	Pending          int `json:"pending"`
	Resolved         int `json:"resolved"`
	Ignored          int `json:"ignored"`
	Invalidated      int `json:"invalidated"`
	AlreadyCommitted int `json:"already_committed"`
}

type ReconcileSessionResult struct {
	LedgerVersion      int64            `json:"ledger_version"`
	SessionID          string           `json:"session_id"`
	Revision           int64            `json:"revision"`
	RevisionID         string           `json:"revision_id"`
	AccountID          string           `json:"account_id"`
	ProfileID          *string          `json:"profile_id"`
	CreatedAt          time.Time        `json:"created_at,omitzero"`
	StatementSummary   StatementSummary `json:"statement_summary"`
	EndingDate         *string          `json:"ending_date"`
	EndingBalanceMilli *int64           `json:"ending_balance_milli"`
	Counts             ReconcileCounts  `json:"counts"`
	Items              []ReconcileItem  `json:"items"`
}

type ReconcileCommitResult struct {
	LedgerVersion         int64            `json:"ledger_version"`
	AccountID             string           `json:"account_id"`
	SessionID             string           `json:"session_id"`
	SessionClosed         bool             `json:"session_closed"`
	ChangedTransactionIDs []string         `json:"changed_transaction_ids"`
	Counts                ReconcileCounts  `json:"counts"`
	BalanceMismatch       *BalanceMismatch `json:"balance_mismatch"`
}

type ReconcileAbortResult struct {
	AccountID string `json:"account_id"`
}

type NicknameRule struct {
	ID       string   `json:"id,omitempty"`
	Nickname string   `json:"nickname,omitempty"`
	Patterns []string `json:"patterns,omitempty"`
}

type NicknameListResult struct {
	SelfNames []string       `json:"self_names"`
	Nicknames []NicknameRule `json:"nicknames"`
}

type NicknameSetRequest struct {
	NicknameRule
	SelfNames []string `json:"self_names,omitzero"`
}

type NicknameSetResult struct {
	Nickname  *NicknameRule `json:"nickname,omitempty"`
	SelfNames []string      `json:"self_names,omitzero"`
}

type NicknameDeleteRequest struct {
	ID string
}

type NicknameDeleteResult struct {
	ID string `json:"id"`
}

type NicknameTestRequest struct {
	Text string `json:"text"`
}

type NicknameTestResult struct {
	SanitizedText *string  `json:"sanitized_text"`
	UnmappedNames []string `json:"unmapped_names"`
}

type StatementColumns struct {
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

type StatementProfile struct {
	ID                   string           `json:"id,omitempty"`
	Name                 string           `json:"name"`
	Format               string           `json:"format"`
	AccountID            string           `json:"account_id"`
	Encoding             string           `json:"encoding,omitempty"`
	Delimiter            string           `json:"delimiter,omitempty"`
	SkipRows             int              `json:"skip_rows,omitempty"`
	DateFormat           string           `json:"date_format,omitempty"`
	Columns              StatementColumns `json:"columns"`
	IgnoreRowRegex       string           `json:"ignore_row_regex,omitempty"`
	PDFMode              string           `json:"pdf_mode,omitempty"`
	PDFLineRegex         string           `json:"pdf_line_regex,omitempty"`
	EndingBalanceRegex   string           `json:"ending_balance_regex,omitempty"`
	OpeningBalanceRegex  string           `json:"opening_balance_regex,omitempty"`
	CounterpartyPatterns []string         `json:"counterparty_patterns,omitempty"`
	DateWindowDays       *int             `json:"date_window_days,omitempty"`
	Order                string           `json:"order,omitempty"`
	SignedDebitCredit    bool             `json:"signed_debit_credit,omitempty"`
	SingleDirection      bool             `json:"single_direction,omitempty"`
	ExpectedColumns      int              `json:"expected_columns,omitempty"`
	MultilineFields      bool             `json:"multiline_fields,omitempty"`
}

type ProfileListResult struct {
	Profiles []StatementProfile `json:"profiles"`
}

type ProfileSetResult struct {
	Profile StatementProfile `json:"profile"`
}

type ProfileDeleteRequest struct {
	ID string
}

type ProfileDeleteResult struct {
	ID string `json:"id"`
}

type ProfileTestRequest struct {
	ProfileID string
	File      string
	StatementPassword
}

type ProfileTestResult struct {
	ProfileID          string           `json:"profile_id"`
	AccountID          string           `json:"account_id"`
	StatementSummary   StatementSummary `json:"statement_summary"`
	EndingDate         *string          `json:"ending_date"`
	EndingBalanceMilli *int64           `json:"ending_balance_milli"`
	Lines              []StatementLine  `json:"lines"`
	UnmappedNames      []string         `json:"unmapped_names"`
}

type SavedPassword struct {
	ProfileID string `json:"profile_id"`
	AccountID string `json:"account_id"`
	Usable    bool   `json:"usable"`
}

type PasswordListResult struct {
	Passwords []SavedPassword `json:"passwords"`
}

type PasswordSetRequest struct {
	ProfileID string
	AccountID string
	Password  string
}

type PasswordDeleteRequest struct {
	ProfileID string
}

type PasswordDeleteResult struct {
	ProfileID string `json:"profile_id"`
}

func (c *Client) ReconcileStart(ctx context.Context, req ReconcileStartRequest) (Result[ReconcileSessionResult], error) {
	args := slices.Concat(
		[]string{"reconcile", "start", "--account=" + req.AccountID, "--file=" + req.File},
		textArg("format", req.Format), textArg("profile", req.ProfileID), req.args(),
	)
	if req.ShowUnmapped {
		args = append(args, "--show-unmapped")
	}
	args = append(args, syncArgs(req.Sync)...)
	return call[ReconcileSessionResult](ctx, c, invocation{args: args, secret: req.Password})
}

func (c *Client) ReconcileShow(ctx context.Context, req ReconcileShowRequest) (Result[ReconcileSessionResult], error) {
	return call[ReconcileSessionResult](ctx, c, invocation{args: []string{"reconcile", "show", "--account=" + req.AccountID}})
}

func (c *Client) ReconcileResolve(ctx context.Context, req ReconcileResolveRequest) (Result[ReconcileSessionResult], error) {
	return call[ReconcileSessionResult](ctx, c, invocation{args: []string{"reconcile", "resolve", "--account=" + req.AccountID}, input: req})
}

func (c *Client) ReconcileRefresh(ctx context.Context, req ReconcileRefreshRequest) (Result[ReconcileSessionResult], error) {
	args := append([]string{"reconcile", "refresh", "--account=" + req.AccountID}, syncArgs(req.Sync)...)
	return call[ReconcileSessionResult](ctx, c, invocation{args: args})
}

func (c *Client) ReconcileCommit(ctx context.Context, req ReconcileCommitRequest) (Result[ReconcileCommitResult], error) {
	args := slices.Concat(
		[]string{"reconcile", "commit", "--account=" + req.AccountID},
		textArg("expected-session", req.ExpectedSessionID), textArg("expected-revision", req.ExpectedRevisionID),
	)
	if req.AllowBalanceMismatch {
		args = append(args, "--allow-balance-mismatch")
	}
	return call[ReconcileCommitResult](ctx, c, invocation{args: slices.Concat(args, syncArgs(req.Sync), req.args())})
}

func (c *Client) ReconcileAbort(ctx context.Context, req ReconcileAbortRequest) (Result[ReconcileAbortResult], error) {
	return call[ReconcileAbortResult](ctx, c, invocation{args: []string{"reconcile", "abort", "--account=" + req.AccountID}})
}

func (c *Client) ReconcileNicknameList(ctx context.Context) (Result[NicknameListResult], error) {
	return call[NicknameListResult](ctx, c, invocation{args: []string{"reconcile", "nickname", "list"}})
}

func (c *Client) ReconcileNicknameSet(ctx context.Context, req NicknameSetRequest) (Result[NicknameSetResult], error) {
	return call[NicknameSetResult](ctx, c, invocation{args: []string{"reconcile", "nickname", "set"}, input: req})
}

func (c *Client) ReconcileNicknameDelete(ctx context.Context, req NicknameDeleteRequest) (Result[NicknameDeleteResult], error) {
	return call[NicknameDeleteResult](ctx, c, invocation{args: []string{"reconcile", "nickname", "delete", "--id=" + req.ID}})
}

func (c *Client) ReconcileNicknameTest(ctx context.Context, req NicknameTestRequest) (Result[NicknameTestResult], error) {
	return call[NicknameTestResult](ctx, c, invocation{args: []string{"reconcile", "nickname", "test"}, input: req})
}

func (c *Client) ReconcileProfileList(ctx context.Context) (Result[ProfileListResult], error) {
	return call[ProfileListResult](ctx, c, invocation{args: []string{"reconcile", "profile", "list"}})
}

func (c *Client) ReconcileProfileSet(ctx context.Context, req StatementProfile) (Result[ProfileSetResult], error) {
	return call[ProfileSetResult](ctx, c, invocation{args: []string{"reconcile", "profile", "set"}, input: req})
}

func (c *Client) ReconcileProfileDelete(ctx context.Context, req ProfileDeleteRequest) (Result[ProfileDeleteResult], error) {
	return call[ProfileDeleteResult](ctx, c, invocation{args: []string{"reconcile", "profile", "delete", "--id=" + req.ID}})
}

func (c *Client) ReconcileProfileTest(ctx context.Context, req ProfileTestRequest) (Result[ProfileTestResult], error) {
	args := append([]string{"reconcile", "profile", "test", "--profile=" + req.ProfileID, "--file=" + req.File}, req.args()...)
	return call[ProfileTestResult](ctx, c, invocation{args: args, secret: req.Password})
}

func (c *Client) ReconcilePasswordList(ctx context.Context) (Result[PasswordListResult], error) {
	return call[PasswordListResult](ctx, c, invocation{args: []string{"reconcile", "password", "list"}})
}

func (c *Client) ReconcilePasswordSet(ctx context.Context, req PasswordSetRequest) (Result[SavedPassword], error) {
	args := []string{"reconcile", "password", "set", "--profile=" + req.ProfileID, "--account=" + req.AccountID, "--password-stdin"}
	return call[SavedPassword](ctx, c, invocation{args: args, secret: req.Password})
}

func (c *Client) ReconcilePasswordDelete(ctx context.Context, req PasswordDeleteRequest) (Result[PasswordDeleteResult], error) {
	return call[PasswordDeleteResult](ctx, c, invocation{args: []string{"reconcile", "password", "delete", "--profile=" + req.ProfileID}})
}
