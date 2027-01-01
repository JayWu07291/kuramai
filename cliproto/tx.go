package cliproto

import (
	"context"
	"encoding/json"
	"slices"
)

const (
	TxKindExpense        = "expense"
	TxKindIncome         = "income"
	TxKindTransfer       = "transfer"
	TxKindExchange       = "exchange"
	TxKindInvestmentSale = "investment_sale"
	TxKindCashCount      = "cash_count"
	TxKindOpeningBalance = "opening_balance"
)

type TxGetRequest struct {
	ID   string
	Sync bool
}

type TxGetResult struct {
	LedgerVersion int64        `json:"ledger_version"`
	Transaction   *Transaction `json:"transaction"`
}

type TxListRequest struct {
	Sync           bool
	Month          string
	From           string
	To             string
	Kind           string
	AccountID      string
	CategoryID     string
	SubcategoryID  string
	MerchantID     string
	TagID          string
	PendingFill    *bool
	IsEstimate     *bool
	IncludeOpening bool
	Limit          int
	Offset         int
}

func (r TxListRequest) args() []string {
	args := slices.Concat(
		syncArgs(r.Sync),
		textArg("month", r.Month),
		textArg("from", r.From),
		textArg("to", r.To),
		textArg("kind", r.Kind),
		textArg("account", r.AccountID),
		textArg("category", r.CategoryID),
		textArg("subcategory", r.SubcategoryID),
		textArg("merchant", r.MerchantID),
		textArg("tag", r.TagID),
		boolArg("pending-fill", r.PendingFill),
		boolArg("is-estimate", r.IsEstimate),
	)
	if r.IncludeOpening {
		args = append(args, "--include-opening")
	}
	return slices.Concat(args, countArg("limit", r.Limit), countArg("offset", r.Offset))
}

type TxListResult struct {
	LedgerVersion int64         `json:"ledger_version"`
	Transactions  []Transaction `json:"transactions"`
}

type TxSearchRequest struct {
	Query string
	Limit int
	Sync  bool
}

type TxSearchResult struct {
	LedgerVersion int64         `json:"ledger_version"`
	Query         string        `json:"query"`
	Transactions  []Transaction `json:"transactions"`
}

type TxInput struct {
	Kind            string   `json:"kind"`
	Date            string   `json:"date"`
	Item            string   `json:"item,omitempty"`
	Note            string   `json:"note,omitempty"`
	AccountID       string   `json:"account_id"`
	ToAccountID     string   `json:"to_account_id,omitempty"`
	SubcategoryID   string   `json:"subcategory_id,omitempty"`
	MerchantID      string   `json:"merchant_id,omitempty"`
	PaymentMethod   string   `json:"payment_method,omitempty"`
	Currency        *string  `json:"currency,omitempty"`
	AmountMilli     *int64   `json:"amount_milli"`
	ToAmountMilli   *int64   `json:"to_amount_milli,omitempty"`
	HomeAmountMilli *int64   `json:"home_amount_milli,omitempty"`
	TagIDs          []string `json:"tag_ids,omitempty"`
}

type OptionalInt64 struct {
	Set   bool
	Value *int64
}

func SetInt64(v int64) OptionalInt64 { return OptionalInt64{Set: true, Value: &v} }

func ClearInt64() OptionalInt64 { return OptionalInt64{Set: true} }

func (o OptionalInt64) MarshalJSON() ([]byte, error) { return json.Marshal(o.Value) }

func (o *OptionalInt64) UnmarshalJSON(raw []byte) error {
	var v *int64
	if err := json.Unmarshal(raw, &v); err != nil {
		return err
	}
	*o = OptionalInt64{Set: true, Value: v}
	return nil
}

type TxAddRequest struct {
	ID *string `json:"id,omitempty"`
	TxInput
	SettledHomeAmountMilli *int64 `json:"settled_home_amount_milli,omitempty"`
}

type TxEditRequest struct {
	ID string `json:"id,omitempty"`
	TxInput
	SettledHomeAmountMilli OptionalInt64 `json:"settled_home_amount_milli,omitzero"`
}

type TxDeleteRequest struct {
	ID string `json:"id"`
}

type TxWriteResult struct {
	LedgerVersion         int64        `json:"ledger_version"`
	ID                    string       `json:"id"`
	IdempotentReplay      bool         `json:"idempotent_replay"`
	ChangedTransactionIDs []string     `json:"changed_transaction_ids"`
	Transaction           *Transaction `json:"transaction"`
}

type TxDeleteResult struct {
	LedgerVersion         int64    `json:"ledger_version"`
	ID                    string   `json:"id"`
	ChangedTransactionIDs []string `json:"changed_transaction_ids"`
}

type CashCountAddRequest struct {
	ID                *string `json:"id,omitempty"`
	AccountID         string  `json:"account_id"`
	Date              string  `json:"date"`
	ActualAmountMilli *int64  `json:"actual_amount_milli"`
}

type CashCountEditRequest struct {
	ID                string  `json:"id,omitempty"`
	AccountID         *string `json:"account_id,omitempty"`
	Date              *string `json:"date,omitempty"`
	ActualAmountMilli *int64  `json:"actual_amount_milli,omitempty"`
}

type CashCountDeleteRequest struct {
	ID string `json:"id"`
}

type OpeningBalanceSetRequest struct {
	AccountID   string `json:"account_id"`
	Date        string `json:"date"`
	AmountMilli *int64 `json:"amount_milli"`
}

func (c *Client) TxGet(ctx context.Context, req TxGetRequest) (Result[TxGetResult], error) {
	return call[TxGetResult](ctx, c, invocation{args: append([]string{"tx", "get", "--id=" + req.ID}, syncArgs(req.Sync)...)})
}

func (c *Client) TxList(ctx context.Context, req TxListRequest) (Result[TxListResult], error) {
	return call[TxListResult](ctx, c, invocation{args: append([]string{"tx", "list"}, req.args()...)})
}

func (c *Client) TxSearch(ctx context.Context, req TxSearchRequest) (Result[TxSearchResult], error) {
	args := slices.Concat([]string{"tx", "search", "--query=" + req.Query}, countArg("limit", req.Limit), syncArgs(req.Sync))
	return call[TxSearchResult](ctx, c, invocation{args: args})
}

func (c *Client) TxAdd(ctx context.Context, req TxAddRequest, opts RatedWriteOptions) (Result[TxWriteResult], error) {
	return call[TxWriteResult](ctx, c, invocation{args: append([]string{"tx", "add"}, opts.args()...), input: req})
}

func (c *Client) TxEdit(ctx context.Context, req TxEditRequest, opts RatedWriteOptions) (Result[TxWriteResult], error) {
	return call[TxWriteResult](ctx, c, invocation{args: append([]string{"tx", "edit"}, opts.args()...), input: req})
}

func (c *Client) TxDelete(ctx context.Context, req TxDeleteRequest, opts RatedWriteOptions) (Result[TxDeleteResult], error) {
	return call[TxDeleteResult](ctx, c, invocation{args: append([]string{"tx", "delete", "--id=" + req.ID}, opts.args()...)})
}

func (c *Client) CashCountAdd(ctx context.Context, req CashCountAddRequest, opts RatedWriteOptions) (Result[TxWriteResult], error) {
	return call[TxWriteResult](ctx, c, invocation{args: append([]string{"tx", "cash-count", "add"}, opts.args()...), input: req})
}

func (c *Client) CashCountEdit(ctx context.Context, req CashCountEditRequest, opts RatedWriteOptions) (Result[TxWriteResult], error) {
	return call[TxWriteResult](ctx, c, invocation{args: append([]string{"tx", "cash-count", "edit"}, opts.args()...), input: req})
}

func (c *Client) CashCountDelete(ctx context.Context, req CashCountDeleteRequest, opts RatedWriteOptions) (Result[TxDeleteResult], error) {
	return call[TxDeleteResult](ctx, c, invocation{args: append([]string{"tx", "cash-count", "delete", "--id=" + req.ID}, opts.args()...)})
}

func (c *Client) OpeningBalanceSet(ctx context.Context, req OpeningBalanceSetRequest, opts RatedWriteOptions) (Result[TxWriteResult], error) {
	return call[TxWriteResult](ctx, c, invocation{args: append([]string{"tx", "opening-balance", "set"}, opts.args()...), input: req})
}
