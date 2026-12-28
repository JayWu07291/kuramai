package cliproto

import (
	"context"
	"strconv"
)

type SyncStatus string

const (
	SyncStatusNone       SyncStatus = "none"
	SyncStatusAuthFailed SyncStatus = "auth_failed_403"
	SyncStatusDiverged   SyncStatus = "diverged"
	SyncStatusUnknown    SyncStatus = "unknown"
)

type StatusRequest struct {
	Sync bool
}

type StatusResult struct {
	Env            Env        `json:"env"`
	Paired         *bool      `json:"paired"`
	SyncedSeq      *uint64    `json:"synced_seq"`
	LedgerVersion  int64      `json:"ledger_version"`
	PendingChanges *int64     `json:"pending_changes"`
	LastSyncAt     *string    `json:"last_sync_at"`
	SyncStatus     SyncStatus `json:"sync_status"`
	SyncError      *Error     `json:"sync_error,omitempty"`
}

func (r StatusResult) validate() error {
	if r.SyncError == nil {
		return nil
	}
	return r.SyncError.validate()
}

type ListRequest struct {
	Sync  bool
	Month string
	Limit int
}

type ListResult struct {
	LedgerVersion int64         `json:"ledger_version"`
	Transactions  []Transaction `json:"transactions"`
}

type NamedRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Transaction struct {
	ID                  string     `json:"id"`
	Date                string     `json:"date"`
	Kind                string     `json:"kind"`
	Item                string     `json:"item"`
	OrigCurrency        string     `json:"orig_currency"`
	OrigAmountMilli     int64      `json:"orig_amount_milli"`
	ToOrigCurrency      *string    `json:"to_orig_currency"`
	ToOrigAmountMilli   *int64     `json:"to_orig_amount_milli"`
	AccountDeltaMilli   int64      `json:"account_delta_milli"`
	ToAccountDeltaMilli *int64     `json:"to_account_delta_milli"`
	SubcatAmountMilli   int64      `json:"subcat_amount_milli"`
	MarketRate          *float64   `json:"market_rate"`
	IsEstimate          bool       `json:"is_estimate"`
	PendingFill         bool       `json:"pending_fill"`
	ActualAmountMilli   *int64     `json:"actual_amount_milli"`
	PaymentMethod       *string    `json:"payment_method"`
	Category            *NamedRef  `json:"category"`
	Subcategory         *NamedRef  `json:"subcategory"`
	Account             NamedRef   `json:"account"`
	ToAccount           *NamedRef  `json:"to_account"`
	Merchant            *NamedRef  `json:"merchant"`
	Tags                []NamedRef `json:"tags"`
	Note                *string    `json:"note"`
	RecurringID         *string    `json:"recurring_id"`
	ScheduledDate       *string    `json:"scheduled_date"`
	CreatedAt           string     `json:"created_at"`
	UpdatedAt           string     `json:"updated_at"`
}

type CategoriesListRequest struct {
	Sync bool
}

type CategoriesListResult struct {
	LedgerVersion int64          `json:"ledger_version"`
	Categories    []CategoryItem `json:"categories"`
}

type CategoryItem struct {
	ID            string            `json:"id"`
	Kind          string            `json:"kind"`
	Name          string            `json:"name"`
	Icon          string            `json:"icon"`
	SortOrder     int               `json:"sort_order"`
	Archived      bool              `json:"archived"`
	Subcategories []SubcategoryItem `json:"subcategories"`
}

type SubcategoryItem struct {
	ID         string `json:"id"`
	CategoryID string `json:"category_id"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Icon       string `json:"icon"`
	Swatch     int    `json:"swatch"`
	SortOrder  int    `json:"sort_order"`
	IsSystem   bool   `json:"is_system"`
	Archived   bool   `json:"archived"`
}

type WriteOptions struct {
	Sync            bool
	ExpectedVersion *int64
}

func (o WriteOptions) args() []string {
	args := syncArgs(o.Sync)
	if o.ExpectedVersion != nil {
		args = append(args, "--expected-version="+strconv.FormatInt(*o.ExpectedVersion, 10))
	}
	return args
}

type AddSubcategoryRequest struct {
	Category string `json:"category"`
	Kind     string `json:"kind,omitempty"`
	Name     string `json:"name"`
	Icon     string `json:"icon"`
	Swatch   int    `json:"swatch"`
}

type AddSubcategoryResult struct {
	LedgerVersion int64           `json:"ledger_version"`
	Subcategory   SubcategoryItem `json:"subcategory"`
}

func syncArgs(sync bool) []string {
	if sync {
		return []string{"--sync"}
	}
	return nil
}

func (c *Client) Status(ctx context.Context, req StatusRequest) (Result[StatusResult], error) {
	return call[StatusResult](ctx, c, invocation{args: append([]string{"status"}, syncArgs(req.Sync)...)})
}

func (c *Client) List(ctx context.Context, req ListRequest) (Result[ListResult], error) {
	args := append([]string{"list"}, syncArgs(req.Sync)...)
	if req.Month != "" {
		args = append(args, "--month="+req.Month)
	}
	if req.Limit != 0 {
		args = append(args, "--limit="+strconv.Itoa(req.Limit))
	}
	return call[ListResult](ctx, c, invocation{args: args})
}

func (c *Client) CategoriesList(ctx context.Context, req CategoriesListRequest) (Result[CategoriesListResult], error) {
	return call[CategoriesListResult](ctx, c, invocation{args: append([]string{"categories", "list"}, syncArgs(req.Sync)...)})
}

func (c *Client) AddSubcategory(ctx context.Context, req AddSubcategoryRequest, opts WriteOptions) (Result[AddSubcategoryResult], error) {
	return call[AddSubcategoryResult](ctx, c, invocation{args: append([]string{"categories", "add"}, opts.args()...), input: req})
}
