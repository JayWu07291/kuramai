package cliproto

import (
	"context"
	"slices"
)

type CategoryAddRequest struct {
	ID        *string `json:"id,omitempty"`
	Kind      string  `json:"kind"`
	Name      string  `json:"name"`
	Icon      string  `json:"icon,omitempty"`
	SortOrder *int    `json:"sort_order,omitempty"`
}

type CategoryEditRequest struct {
	ID        string  `json:"id,omitempty"`
	Kind      *string `json:"kind,omitempty"`
	Name      *string `json:"name,omitempty"`
	Icon      *string `json:"icon,omitempty"`
	SortOrder *int    `json:"sort_order,omitempty"`
}

type CategoryArchiveRequest struct {
	ID string `json:"id"`
}

type CategoryUnarchiveRequest struct {
	ID string `json:"id"`
}

type CategoryWriteResult struct {
	LedgerVersion int64         `json:"ledger_version"`
	Category      *CategoryItem `json:"category"`
}

type SubcategoryListRequest struct {
	Sync bool
}

type SubcategoryListResult struct {
	LedgerVersion int64             `json:"ledger_version"`
	Subcategories []SubcategoryItem `json:"subcategories"`
}

type SubcategoryAddRequest struct {
	ID       *string `json:"id,omitempty"`
	Category string  `json:"category"`
	Kind     string  `json:"kind,omitempty"`
	Name     string  `json:"name"`
	Icon     string  `json:"icon"`
	Swatch   int     `json:"swatch"`
}

type SubcategoryEditRequest struct {
	ID        string  `json:"id,omitempty"`
	Category  *string `json:"category,omitempty"`
	Name      *string `json:"name,omitempty"`
	Icon      *string `json:"icon,omitempty"`
	Swatch    *int    `json:"swatch,omitempty"`
	SortOrder *int    `json:"sort_order,omitempty"`
}

type SubcategoryArchiveRequest struct {
	ID string `json:"id"`
}

type SubcategoryUnarchiveRequest struct {
	ID string `json:"id"`
}

type SubcategoryWriteResult struct {
	LedgerVersion int64            `json:"ledger_version"`
	Subcategory   *SubcategoryItem `json:"subcategory"`
}

type SubcategoryAddResult = SubcategoryWriteResult

type UsedItem struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	UseCount   int     `json:"use_count"`
	LastUsedAt *string `json:"last_used_at"`
}

type MerchantListRequest struct {
	Sync bool
}

type MerchantListResult struct {
	LedgerVersion int64      `json:"ledger_version"`
	Merchants     []UsedItem `json:"merchants"`
}

type MerchantAddRequest struct {
	ID   *string `json:"id,omitempty"`
	Name string  `json:"name"`
}

type MerchantEditRequest struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
}

type MerchantWriteResult struct {
	LedgerVersion int64     `json:"ledger_version"`
	Merchant      *NamedRef `json:"merchant"`
}

type TagListRequest struct {
	Sync bool
}

type TagListResult struct {
	LedgerVersion int64      `json:"ledger_version"`
	Tags          []UsedItem `json:"tags"`
}

type TagAddRequest struct {
	ID   *string `json:"id,omitempty"`
	Name string  `json:"name"`
}

type TagEditRequest struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
}

type TagWriteResult struct {
	LedgerVersion int64     `json:"ledger_version"`
	Tag           *NamedRef `json:"tag"`
}

type BudgetGetRequest struct {
	Month string
	Today string
	Sync  bool
}

type CategoryBudgetStatus struct {
	CategoryID string  `json:"category_id"`
	Name       string  `json:"name"`
	LimitMilli int64   `json:"limit_milli"`
	SpentMilli int64   `json:"spent_milli"`
	UsedRatio  float64 `json:"used_ratio"`
}

type BudgetStatus struct {
	Month               string                 `json:"month"`
	TotalLimitMilli     int64                  `json:"total_limit_milli"`
	TotalSpentMilli     int64                  `json:"total_spent_milli"`
	RemainingMilli      int64                  `json:"remaining_milli"`
	DailyAvailableMilli int64                  `json:"daily_available_milli"`
	AlertLevel          int                    `json:"alert_level"`
	Categories          []CategoryBudgetStatus `json:"categories"`
}

type BudgetGetResult struct {
	LedgerVersion int64 `json:"ledger_version"`
	BudgetStatus
}

type CategoryBudget struct {
	CategoryID string `json:"category_id"`
	LimitMilli int64  `json:"limit_milli"`
}

type Budget struct {
	TotalMilli *int64           `json:"total_milli"`
	Categories []CategoryBudget `json:"categories"`
}

type BudgetSetRequest struct {
	Budget
}

type BudgetClearRequest struct{}

type BudgetWriteResult struct {
	LedgerVersion int64   `json:"ledger_version"`
	Budget        *Budget `json:"budget"`
}

func (c *Client) CategoryList(ctx context.Context, req CategoryListRequest) (Result[CategoryListResult], error) {
	return call[CategoryListResult](ctx, c, invocation{args: append([]string{"category", "list"}, syncArgs(req.Sync)...)})
}

func (c *Client) CategoryAdd(ctx context.Context, req CategoryAddRequest, opts WriteOptions) (Result[CategoryWriteResult], error) {
	return call[CategoryWriteResult](ctx, c, invocation{args: append([]string{"category", "add"}, opts.args()...), input: req})
}

func (c *Client) CategoryEdit(ctx context.Context, req CategoryEditRequest, opts WriteOptions) (Result[CategoryWriteResult], error) {
	return call[CategoryWriteResult](ctx, c, invocation{args: append([]string{"category", "edit"}, opts.args()...), input: req})
}

func (c *Client) CategoryArchive(ctx context.Context, req CategoryArchiveRequest, opts WriteOptions) (Result[CategoryWriteResult], error) {
	return call[CategoryWriteResult](ctx, c, invocation{args: append([]string{"category", "archive", "--id=" + req.ID}, opts.args()...)})
}

func (c *Client) CategoryUnarchive(ctx context.Context, req CategoryUnarchiveRequest, opts WriteOptions) (Result[CategoryWriteResult], error) {
	return call[CategoryWriteResult](ctx, c, invocation{args: append([]string{"category", "unarchive", "--id=" + req.ID}, opts.args()...)})
}

func (c *Client) SubcategoryList(ctx context.Context, req SubcategoryListRequest) (Result[SubcategoryListResult], error) {
	return call[SubcategoryListResult](ctx, c, invocation{args: append([]string{"subcategory", "list"}, syncArgs(req.Sync)...)})
}

func (c *Client) SubcategoryAdd(ctx context.Context, req SubcategoryAddRequest, opts WriteOptions) (Result[SubcategoryAddResult], error) {
	return call[SubcategoryAddResult](ctx, c, invocation{args: append([]string{"subcategory", "add"}, opts.args()...), input: req})
}

func (c *Client) SubcategoryEdit(ctx context.Context, req SubcategoryEditRequest, opts WriteOptions) (Result[SubcategoryWriteResult], error) {
	return call[SubcategoryWriteResult](ctx, c, invocation{args: append([]string{"subcategory", "edit"}, opts.args()...), input: req})
}

func (c *Client) SubcategoryArchive(ctx context.Context, req SubcategoryArchiveRequest, opts WriteOptions) (Result[SubcategoryWriteResult], error) {
	return call[SubcategoryWriteResult](ctx, c, invocation{args: append([]string{"subcategory", "archive", "--id=" + req.ID}, opts.args()...)})
}

func (c *Client) SubcategoryUnarchive(ctx context.Context, req SubcategoryUnarchiveRequest, opts WriteOptions) (Result[SubcategoryWriteResult], error) {
	return call[SubcategoryWriteResult](ctx, c, invocation{args: append([]string{"subcategory", "unarchive", "--id=" + req.ID}, opts.args()...)})
}

func (c *Client) MerchantList(ctx context.Context, req MerchantListRequest) (Result[MerchantListResult], error) {
	return call[MerchantListResult](ctx, c, invocation{args: append([]string{"merchant", "list"}, syncArgs(req.Sync)...)})
}

func (c *Client) MerchantAdd(ctx context.Context, req MerchantAddRequest, opts WriteOptions) (Result[MerchantWriteResult], error) {
	return call[MerchantWriteResult](ctx, c, invocation{args: append([]string{"merchant", "add"}, opts.args()...), input: req})
}

func (c *Client) MerchantEdit(ctx context.Context, req MerchantEditRequest, opts WriteOptions) (Result[MerchantWriteResult], error) {
	return call[MerchantWriteResult](ctx, c, invocation{args: append([]string{"merchant", "edit"}, opts.args()...), input: req})
}

func (c *Client) TagList(ctx context.Context, req TagListRequest) (Result[TagListResult], error) {
	return call[TagListResult](ctx, c, invocation{args: append([]string{"tag", "list"}, syncArgs(req.Sync)...)})
}

func (c *Client) TagAdd(ctx context.Context, req TagAddRequest, opts WriteOptions) (Result[TagWriteResult], error) {
	return call[TagWriteResult](ctx, c, invocation{args: append([]string{"tag", "add"}, opts.args()...), input: req})
}

func (c *Client) TagEdit(ctx context.Context, req TagEditRequest, opts WriteOptions) (Result[TagWriteResult], error) {
	return call[TagWriteResult](ctx, c, invocation{args: append([]string{"tag", "edit"}, opts.args()...), input: req})
}

func (c *Client) BudgetGet(ctx context.Context, req BudgetGetRequest) (Result[BudgetGetResult], error) {
	args := slices.Concat([]string{"budget", "get", "--month=" + req.Month}, textArg("today", req.Today), syncArgs(req.Sync))
	return call[BudgetGetResult](ctx, c, invocation{args: args})
}

func (c *Client) BudgetSet(ctx context.Context, req BudgetSetRequest, opts WriteOptions) (Result[BudgetWriteResult], error) {
	return call[BudgetWriteResult](ctx, c, invocation{args: append([]string{"budget", "set"}, opts.args()...), input: req})
}

func (c *Client) BudgetClear(ctx context.Context, opts WriteOptions) (Result[BudgetWriteResult], error) {
	return call[BudgetWriteResult](ctx, c, invocation{args: append([]string{"budget", "clear"}, opts.args()...)})
}
