package cliproto

import (
	"context"
	"slices"
)

type RecurringItem struct {
	ID             string   `json:"id"`
	Kind           string   `json:"kind"`
	SubcategoryID  *string  `json:"subcategory_id"`
	AccountID      string   `json:"account_id"`
	ToAccountID    *string  `json:"to_account_id"`
	PaymentMethod  *string  `json:"payment_method"`
	MerchantID     *string  `json:"merchant_id"`
	Item           string   `json:"item"`
	Note           *string  `json:"note"`
	AmountMilli    int64    `json:"amount_milli"`
	Currency       string   `json:"currency"`
	TagIDs         []string `json:"tag_ids"`
	Freq           string   `json:"freq"`
	Interval       int      `json:"interval"`
	Weekdays       []int    `json:"weekdays"`
	MonthDays      []int    `json:"month_days"`
	YearMonth      *int     `json:"year_month"`
	YearDay        *int     `json:"year_day"`
	StartDate      string   `json:"start_date"`
	EndKind        string   `json:"end_kind"`
	EndDate        *string  `json:"end_date"`
	EndCount       *int     `json:"end_count"`
	Stopped        bool     `json:"stopped"`
	ResumedFrom    *string  `json:"resumed_from"`
	LastGenerated  *string  `json:"last_generated"`
	GeneratedCount int      `json:"generated_count"`
}

type RecurringListRequest struct {
	Sync bool
}

type RecurringListResult struct {
	LedgerVersion int64           `json:"ledger_version"`
	Recurring     []RecurringItem `json:"recurring"`
}

type RecurringInput struct {
	Kind          *string  `json:"kind,omitempty"`
	SubcategoryID *string  `json:"subcategory_id,omitempty"`
	AccountID     *string  `json:"account_id,omitempty"`
	ToAccountID   *string  `json:"to_account_id,omitempty"`
	PaymentMethod *string  `json:"payment_method,omitempty"`
	MerchantID    *string  `json:"merchant_id,omitempty"`
	Item          *string  `json:"item,omitempty"`
	Note          *string  `json:"note,omitempty"`
	AmountMilli   *int64   `json:"amount_milli,omitempty"`
	Currency      *string  `json:"currency,omitempty"`
	TagIDs        []string `json:"tag_ids,omitzero"`
	Freq          *string  `json:"freq,omitempty"`
	Interval      *int     `json:"interval,omitempty"`
	Weekdays      []int    `json:"weekdays,omitzero"`
	MonthDays     []int    `json:"month_days,omitzero"`
	YearMonth     *int     `json:"year_month,omitempty"`
	YearDay       *int     `json:"year_day,omitempty"`
	StartDate     *string  `json:"start_date,omitempty"`
	EndKind       *string  `json:"end_kind,omitempty"`
	EndDate       *string  `json:"end_date,omitempty"`
	EndCount      *int     `json:"end_count,omitempty"`
}

type RecurringAddRequest struct {
	ID *string `json:"id,omitempty"`
	RecurringInput
	BackfillPast bool `json:"backfill_past,omitempty"`
}

type RecurringEditRequest struct {
	ID string `json:"id,omitempty"`
	RecurringInput
}

type RecurringStopRequest struct {
	ID string `json:"id"`
}

type RecurringResumeRequest struct {
	ID string `json:"id"`
}

type RecurringWriteResult struct {
	LedgerVersion   int64          `json:"ledger_version"`
	Recurring       *RecurringItem `json:"recurring"`
	BackfilledCount int            `json:"backfilled_count"`
}

type RecurringGenerateRequest struct {
	Today string
	Sync  bool
}

type RecurringGenerateResult struct {
	LedgerVersion  int64  `json:"ledger_version"`
	Today          string `json:"today"`
	GeneratedCount int    `json:"generated_count"`
}

func (c *Client) RecurringList(ctx context.Context, req RecurringListRequest) (Result[RecurringListResult], error) {
	return call[RecurringListResult](ctx, c, invocation{args: append([]string{"recurring", "list"}, syncArgs(req.Sync)...)})
}

func (c *Client) RecurringAdd(ctx context.Context, req RecurringAddRequest, opts RatedWriteOptions) (Result[RecurringWriteResult], error) {
	return call[RecurringWriteResult](ctx, c, invocation{args: append([]string{"recurring", "add"}, opts.args()...), input: req})
}

func (c *Client) RecurringEdit(ctx context.Context, req RecurringEditRequest, opts WriteOptions) (Result[RecurringWriteResult], error) {
	return call[RecurringWriteResult](ctx, c, invocation{args: append([]string{"recurring", "edit"}, opts.args()...), input: req})
}

func (c *Client) RecurringStop(ctx context.Context, req RecurringStopRequest, opts WriteOptions) (Result[RecurringWriteResult], error) {
	return call[RecurringWriteResult](ctx, c, invocation{args: append([]string{"recurring", "stop", "--id=" + req.ID}, opts.args()...)})
}

func (c *Client) RecurringResume(ctx context.Context, req RecurringResumeRequest, opts RatedWriteOptions) (Result[RecurringWriteResult], error) {
	return call[RecurringWriteResult](ctx, c, invocation{args: append([]string{"recurring", "resume", "--id=" + req.ID}, opts.args()...)})
}

func (c *Client) RecurringGenerate(ctx context.Context, req RecurringGenerateRequest) (Result[RecurringGenerateResult], error) {
	args := slices.Concat([]string{"recurring", "generate"}, textArg("today", req.Today), syncArgs(req.Sync))
	return call[RecurringGenerateResult](ctx, c, invocation{args: args})
}
