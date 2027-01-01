package cliproto

import (
	"context"
	"slices"
)

type StatsTab string

const (
	StatsTabExpense StatsTab = "expense"
	StatsTabIncome  StatsTab = "income"
	StatsTabBalance StatsTab = "balance"
)

type StatsPeriod string

const (
	StatsPeriodMonth    StatsPeriod = "month"
	StatsPeriodSixMonth StatsPeriod = "six_month"
	StatsPeriodYear     StatsPeriod = "year"
	StatsPeriodCustom   StatsPeriod = "custom"
)

type DayGroup struct {
	Date         string        `json:"date"`
	NetMilli     int64         `json:"net_milli"`
	Transactions []Transaction `json:"transactions"`
}

type HomeMonth struct {
	Month              string     `json:"month"`
	ExpenseMilli       int64      `json:"expense_milli"`
	IncomeMilli        int64      `json:"income_milli"`
	NetMilli           int64      `json:"net_milli"`
	Days               []DayGroup `json:"days"`
	MissingSubcategory bool       `json:"missing_subcategory"`
}

type Streak struct {
	Days          int  `json:"days"`
	RecordedToday bool `json:"recorded_today"`
}

type Settings struct {
	Categories []CategoryItem  `json:"categories"`
	Merchants  []NamedRef      `json:"merchants"`
	Tags       []NamedRef      `json:"tags"`
	Budget     Budget          `json:"budget"`
	Recurring  []RecurringItem `json:"recurring"`
	Accounts   []AccountItem   `json:"accounts"`
}

type UsageLists struct {
	SubcategoryUses []UsedItem `json:"subcategory_uses"`
	MerchantUses    []UsedItem `json:"merchant_uses"`
	TagUses         []UsedItem `json:"tag_uses"`
}

type ViewHomeRequest struct {
	Month string
	Today string
	Sync  bool
}

type ViewHomeResult struct {
	LedgerVersion int64         `json:"ledger_version"`
	Month         string        `json:"month"`
	Today         string        `json:"today"`
	Home          *HomeMonth    `json:"home"`
	Budget        *BudgetStatus `json:"budget"`
	Streak        *Streak       `json:"streak"`
}

type ViewOverviewRequest struct {
	Month string
	Today string
	Sync  bool
}

type ViewOverviewResult struct {
	LedgerVersion int64          `json:"ledger_version"`
	Month         string         `json:"month"`
	Today         string         `json:"today"`
	Settings      *Settings      `json:"settings"`
	Uses          *UsageLists    `json:"uses"`
	Home          *HomeMonth     `json:"home"`
	Accounts      *AccountGroups `json:"accounts"`
	Streak        *Streak        `json:"streak"`
	Budget        *BudgetStatus  `json:"budget"`
	SyncStatus    *StatusResult  `json:"sync_status"`
}

func (r ViewOverviewResult) validate() error {
	if r.SyncStatus == nil {
		return nil
	}
	return r.SyncStatus.validate()
}

type ViewCalendarRequest struct {
	Month string
	Sync  bool
}

type CalendarDay struct {
	Date     string `json:"date"`
	NetMilli int64  `json:"net_milli"`
}

type ViewCalendarResult struct {
	LedgerVersion int64         `json:"ledger_version"`
	Month         string        `json:"month"`
	NetMilli      int64         `json:"net_milli"`
	Days          []CalendarDay `json:"days"`
}

type StatsQuery struct {
	Tab       StatsTab    `json:"tab"`
	Period    StatsPeriod `json:"period"`
	Anchor    string      `json:"anchor,omitempty"`
	StartDate string      `json:"start_date,omitempty"`
	EndDate   string      `json:"end_date,omitempty"`
}

func (q StatsQuery) args() []string {
	return slices.Concat(
		[]string{"--tab=" + string(q.Tab), "--period=" + string(q.Period)},
		textArg("anchor", q.Anchor), textArg("start", q.StartDate), textArg("end", q.EndDate))
}

type ViewStatsRequest struct {
	StatsQuery
	BudgetMonth string
	Today       string
	Sync        bool
}

type SubcategoryStat struct {
	SubcategoryID string `json:"subcategory_id"`
	Name          string `json:"name"`
	Icon          string `json:"icon"`
	Swatch        int    `json:"swatch"`
	AmountMilli   int64  `json:"amount_milli"`
	Count         int    `json:"count"`
}

type CategoryStat struct {
	CategoryID    string            `json:"category_id"`
	Name          string            `json:"name"`
	Swatch        int               `json:"swatch"`
	AmountMilli   int64             `json:"amount_milli"`
	Count         int               `json:"count"`
	Subcategories []SubcategoryStat `json:"subcategories"`
}

type MerchantStat struct {
	MerchantID  string `json:"merchant_id"`
	Name        string `json:"name"`
	AmountMilli int64  `json:"amount_milli"`
	Count       int    `json:"count"`
}

type BalancePoint struct {
	Bucket       string `json:"bucket"`
	IncomeMilli  int64  `json:"income_milli"`
	ExpenseMilli int64  `json:"expense_milli"`
	NetMilli     int64  `json:"net_milli"`
}

type StatsData struct {
	TotalMilli     int64          `json:"total_milli"`
	PrevTotalMilli *int64         `json:"prev_total_milli"`
	Categories     []CategoryStat `json:"categories"`
	Merchants      []MerchantStat `json:"merchants"`
	BalanceLine    []BalancePoint `json:"balance_line"`
}

type ViewStatsResult struct {
	LedgerVersion        int64         `json:"ledger_version"`
	Query                StatsQuery    `json:"query"`
	Today                string        `json:"today"`
	Settings             *Settings     `json:"settings"`
	FirstTransactionDate *string       `json:"first_transaction_date"`
	Current              *StatsData    `json:"current"`
	PreviousQuery        *StatsQuery   `json:"previous_query"`
	Previous             *StatsData    `json:"previous"`
	HasPrevious          bool          `json:"has_previous"`
	ThisMonthBudget      *BudgetStatus `json:"this_month_budget"`
	Budget               *BudgetStatus `json:"budget"`
	BudgetSpent          *StatsData    `json:"budget_spent"`
}

type StatsDrillFilter struct {
	StatsQuery
	CategoryID    string `json:"category_id,omitempty"`
	SubcategoryID string `json:"subcategory_id,omitempty"`
	MerchantID    string `json:"merchant_id,omitempty"`
	Bucket        string `json:"bucket,omitempty"`
}

type ViewStatsDrillRequest struct {
	StatsDrillFilter
	Sync bool
}

type ViewStatsDrillResult struct {
	LedgerVersion int64            `json:"ledger_version"`
	Filter        StatsDrillFilter `json:"filter"`
	TotalMilli    int64            `json:"total_milli"`
	Count         int              `json:"count"`
	Transactions  []Transaction    `json:"transactions"`
}

type ViewPrefillRequest struct {
	SubcategoryID string
	Sync          bool
}

type ItemUse struct {
	Item              string  `json:"item"`
	UseCount          int     `json:"use_count"`
	LastDate          *string `json:"last_date"`
	LastUsedAt        *string `json:"last_used_at"`
	LastAmountMilli   *int64  `json:"last_amount_milli"`
	LastCurrency      *string `json:"last_currency"`
	LastAccountID     *string `json:"last_account_id"`
	LastPaymentMethod *string `json:"last_payment_method"`
}

type LastPayment struct {
	AccountID     string  `json:"account_id"`
	PaymentMethod *string `json:"payment_method"`
}

type LastPayments struct {
	Expense *LastPayment `json:"expense"`
	Income  *LastPayment `json:"income"`
}

type ViewPrefillResult struct {
	LedgerVersion int64     `json:"ledger_version"`
	SubcategoryID *string   `json:"subcategory_id"`
	Settings      *Settings `json:"settings"`
	UsageLists
	ItemUsage    []ItemUse     `json:"item_usage"`
	LastPayments *LastPayments `json:"last_payments"`
}

func (c *Client) ViewHome(ctx context.Context, req ViewHomeRequest) (Result[ViewHomeResult], error) {
	args := slices.Concat([]string{"view", "home", "--month=" + req.Month}, textArg("today", req.Today), syncArgs(req.Sync))
	return call[ViewHomeResult](ctx, c, invocation{args: args})
}

func (c *Client) ViewOverview(ctx context.Context, req ViewOverviewRequest) (Result[ViewOverviewResult], error) {
	args := slices.Concat([]string{"view", "overview", "--month=" + req.Month}, textArg("today", req.Today), syncArgs(req.Sync))
	return call[ViewOverviewResult](ctx, c, invocation{args: args})
}

func (c *Client) ViewCalendar(ctx context.Context, req ViewCalendarRequest) (Result[ViewCalendarResult], error) {
	args := append([]string{"view", "calendar", "--month=" + req.Month}, syncArgs(req.Sync)...)
	return call[ViewCalendarResult](ctx, c, invocation{args: args})
}

func (c *Client) ViewStats(ctx context.Context, req ViewStatsRequest) (Result[ViewStatsResult], error) {
	args := slices.Concat([]string{"view", "stats"}, req.args(),
		textArg("budget-month", req.BudgetMonth), textArg("today", req.Today), syncArgs(req.Sync))
	return call[ViewStatsResult](ctx, c, invocation{args: args})
}

func (c *Client) ViewStatsDrill(ctx context.Context, req ViewStatsDrillRequest) (Result[ViewStatsDrillResult], error) {
	args := slices.Concat([]string{"view", "stats-drill"}, req.args(),
		textArg("category", req.CategoryID), textArg("subcategory", req.SubcategoryID),
		textArg("merchant", req.MerchantID), textArg("bucket", req.Bucket), syncArgs(req.Sync))
	return call[ViewStatsDrillResult](ctx, c, invocation{args: args})
}

func (c *Client) ViewPrefill(ctx context.Context, req ViewPrefillRequest) (Result[ViewPrefillResult], error) {
	args := slices.Concat([]string{"view", "prefill"}, textArg("subcategory", req.SubcategoryID), syncArgs(req.Sync))
	return call[ViewPrefillResult](ctx, c, invocation{args: args})
}
