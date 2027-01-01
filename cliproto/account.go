package cliproto

import (
	"context"
	"slices"
)

type AccountItem struct {
	ID                  string  `json:"id"`
	Name                string  `json:"name"`
	Kind                string  `json:"kind"`
	Currency            string  `json:"currency"`
	SettlementAccountID *string `json:"settlement_account_id"`
	Icon                string  `json:"icon"`
	SortOrder           int     `json:"sort_order"`
	Archived            bool    `json:"archived"`
}

type AccountSummary struct {
	AccountItem
	BalanceMilli int64   `json:"balance_milli"`
	OpeningDate  *string `json:"opening_date"`
}

type AccountListRequest struct {
	Sync bool
}

type AccountGroups struct {
	CashAndBank []AccountSummary `json:"cash_and_bank"`
	Foreign     []AccountSummary `json:"foreign"`
	ICCard      []AccountSummary `json:"ic_card"`
	Investment  []AccountSummary `json:"investment"`
	Archived    []AccountSummary `json:"archived"`
}

type AccountListResult struct {
	LedgerVersion int64 `json:"ledger_version"`
	AccountGroups
}

type AccountDetailRequest struct {
	ID   string
	Sync bool
}

type AccountMonth struct {
	Month        string        `json:"month"`
	NetMilli     int64         `json:"net_milli"`
	Transactions []Transaction `json:"transactions"`
}

type AccountDetailResult struct {
	LedgerVersion  int64           `json:"ledger_version"`
	Account        *AccountSummary `json:"account"`
	OpeningBalance *Transaction    `json:"opening_balance"`
	Months         []AccountMonth  `json:"months"`
}

type BalanceMode string

const (
	BalanceModeCount BalanceMode = "count"
	BalanceModeCost  BalanceMode = "cost"
)

type AccountBalanceRequest struct {
	ID        string
	Date      string
	Mode      BalanceMode
	ExcludeTx string
	Sync      bool
}

type AccountBalanceResult struct {
	LedgerVersion int64       `json:"ledger_version"`
	AccountID     string      `json:"account_id"`
	Date          string      `json:"date"`
	Mode          BalanceMode `json:"mode"`
	BalanceMilli  int64       `json:"balance_milli"`
}

type AccountAddRequest struct {
	ID                  *string `json:"id,omitempty"`
	Name                string  `json:"name"`
	Kind                string  `json:"kind"`
	Currency            string  `json:"currency,omitempty"`
	SettlementAccountID string  `json:"settlement_account_id,omitempty"`
	Icon                string  `json:"icon,omitempty"`
	SortOrder           *int    `json:"sort_order,omitempty"`
	OpeningDate         string  `json:"opening_date,omitempty"`
	OpeningAmountMilli  int64   `json:"opening_amount_milli,omitempty"`
}

type AccountEditRequest struct {
	ID                  string  `json:"id,omitempty"`
	Name                *string `json:"name,omitempty"`
	Kind                *string `json:"kind,omitempty"`
	Currency            *string `json:"currency,omitempty"`
	SettlementAccountID *string `json:"settlement_account_id,omitempty"`
	Icon                *string `json:"icon,omitempty"`
	SortOrder           *int    `json:"sort_order,omitempty"`
}

type AccountArchiveRequest struct {
	ID string `json:"id"`
}

type AccountUnarchiveRequest struct {
	ID string `json:"id"`
}

type AccountWriteResult struct {
	LedgerVersion int64        `json:"ledger_version"`
	Account       *AccountItem `json:"account"`
}

func (c *Client) AccountList(ctx context.Context, req AccountListRequest) (Result[AccountListResult], error) {
	return call[AccountListResult](ctx, c, invocation{args: append([]string{"account", "list"}, syncArgs(req.Sync)...)})
}

func (c *Client) AccountDetail(ctx context.Context, req AccountDetailRequest) (Result[AccountDetailResult], error) {
	return call[AccountDetailResult](ctx, c, invocation{args: append([]string{"account", "detail", "--id=" + req.ID}, syncArgs(req.Sync)...)})
}

func (c *Client) AccountBalance(ctx context.Context, req AccountBalanceRequest) (Result[AccountBalanceResult], error) {
	args := slices.Concat(
		[]string{"account", "balance", "--id=" + req.ID, "--date=" + req.Date, "--mode=" + string(req.Mode)},
		textArg("exclude-tx", req.ExcludeTx), syncArgs(req.Sync))
	return call[AccountBalanceResult](ctx, c, invocation{args: args})
}

func (c *Client) AccountAdd(ctx context.Context, req AccountAddRequest, opts WriteOptions) (Result[AccountWriteResult], error) {
	return call[AccountWriteResult](ctx, c, invocation{args: append([]string{"account", "add"}, opts.args()...), input: req})
}

func (c *Client) AccountEdit(ctx context.Context, req AccountEditRequest, opts WriteOptions) (Result[AccountWriteResult], error) {
	return call[AccountWriteResult](ctx, c, invocation{args: append([]string{"account", "edit"}, opts.args()...), input: req})
}

func (c *Client) AccountArchive(ctx context.Context, req AccountArchiveRequest, opts WriteOptions) (Result[AccountWriteResult], error) {
	return call[AccountWriteResult](ctx, c, invocation{args: append([]string{"account", "archive", "--id=" + req.ID}, opts.args()...)})
}

func (c *Client) AccountUnarchive(ctx context.Context, req AccountUnarchiveRequest, opts WriteOptions) (Result[AccountWriteResult], error) {
	return call[AccountWriteResult](ctx, c, invocation{args: append([]string{"account", "unarchive", "--id=" + req.ID}, opts.args()...)})
}
