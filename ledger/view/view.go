package view

import (
	"cmp"
	"context"
	"errors"

	"github.com/JayWu07291/kuramai/rules"
)

var (
	ErrUnsupportedUserVersion = errors.New("unsupported sqlite user_version")
	ErrVersionConflict        = errors.New("ledger version changed")
)

var processStampToken byte

type ReadStamp struct {
	StoreID    uint64
	Generation uint64
	Version    int64
	process    *byte
}

func NewReadStamp(storeID, generation uint64, version int64) ReadStamp {
	return ReadStamp{
		StoreID:    storeID,
		Generation: generation,
		Version:    version,
		process:    &processStampToken,
	}
}

func (s ReadStamp) IsZero() bool {
	return s.StoreID == 0 && s.Generation == 0 && s.Version == 0
}

func (s ReadStamp) SameStore(other ReadStamp) bool {
	return s.process == &processStampToken && other.process == &processStampToken &&
		!s.IsZero() && !other.IsZero() &&
		s.StoreID != 0 && s.StoreID == other.StoreID
}

func (s ReadStamp) Compare(other ReadStamp) (int, bool) {
	if !s.SameStore(other) {
		return 0, false
	}
	if c := cmp.Compare(s.Generation, other.Generation); c != 0 {
		return c, true
	}
	return cmp.Compare(s.Version, other.Version), true
}

type MonthRequest struct {
	Month string
	Today string
}

type MonthResult struct {
	Stamp    ReadStamp
	Settings rules.Settings
	Home     HomeMonthData
	Budget   BudgetStatus
}

type SearchRequest struct {
	Query string
	Limit int
}

type SearchResult struct {
	Stamp    ReadStamp
	Query    string
	Rows     []TransactionView
	Settings rules.Settings
}

type AccountRequest struct {
	AccountID string
}

type AccountResult struct {
	Stamp    ReadStamp
	Settings rules.Settings
	Detail   AccountDetailData
}

type StatsRequest struct {
	Query       StatsQuery
	Prev        *StatsQuery
	Drill       *StatsDrillFilter
	BudgetMonth string
	Today       string
}

type StatsResult struct {
	Stamp                ReadStamp
	Settings             rules.Settings
	FirstTransactionDate string
	Data                 StatsData
	PrevData             *StatsData
	StatsErr             error
	DrillRows            []TransactionView
	DrillErr             error
	ThisMonthBudget      BudgetStatus
	ThisMonthBudgetErr   error
	BudgetStatus         BudgetStatus
	BudgetSpent          StatsData
	BudgetErr            error
}

type OverviewRequest struct {
	Month     string
	Today     string
	Search    *SearchRequest
	AccountID string
	Stats     *StatsRequest
}

type OverviewResult struct {
	Stamp           ReadStamp
	Settings        rules.Settings
	SubcategoryUses rules.Uses
	MerchantTagUses rules.MerchantTagUses
	Home            HomeMonthData
	Accounts        AccountsData
	Streak          StreakInfo
	Budget          BudgetStatus
	Search          *SearchResult
	SearchErr       error
	Account         *AccountDetailData
	AccountErr      error
	Stats           *StatsResult
}

type CommitResult struct {
	LedgerVersion int64
	TxIDs         []string
}

type PendingRateKey struct {
	Date     string
	Currency string
}

type TransactionView struct {
	Row             rules.TransactionRow
	CategoryID      string
	CategoryName    string
	SubcategoryName string
	SubcategoryIcon string
	Swatch          int
	AccountName     string
	ToAccountName   string
	MerchantName    string
	TagNames        []string
}

type DayGroup struct {
	Date         string
	NetAmount    int64
	Transactions []TransactionView
}

type HomeMonthData struct {
	Month      string
	Expense    int64
	Income     int64
	Net        int64
	Days       []DayGroup
	MissingSub bool
}

type CalendarMonthData struct {
	Month  string
	DayNet map[string]int64
}

type StreakInfo struct {
	Days          int
	RecordedToday bool
}

type AccountSummary struct {
	Account     rules.PaymentAccount
	Balance     int64
	OpeningDate string
}

type AccountsData struct {
	CashAndBank []AccountSummary
	Foreign     []AccountSummary
	ICCard      []AccountSummary
	Investment  []AccountSummary
	Archived    []AccountSummary
}

type AccountMonthGroup struct {
	Month        string
	MonthNet     int64
	Transactions []TransactionView
}

type AccountDetailData struct {
	Summary     AccountSummary
	OpeningRow  *TransactionView
	MonthGroups []AccountMonthGroup
}

type StatsPeriod string

const (
	PeriodMonth    StatsPeriod = "month"
	PeriodSixMonth StatsPeriod = "six_month"
	PeriodYear     StatsPeriod = "year"
	PeriodCustom   StatsPeriod = "custom"
)

const (
	TabExpense = "expense"
	TabIncome  = "income"
	TabBalance = "balance"
)

type StatsQuery struct {
	Tab       string
	Period    StatsPeriod
	Anchor    string
	StartDate string
	EndDate   string
}

type StatsDrillFilter struct {
	Query         StatsQuery
	CategoryID    string
	SubcategoryID string
	MerchantID    string
	BalanceBucket string
}

type CategoryStat struct {
	CategoryID    string
	Name          string
	Swatch        int
	Amount        int64
	Count         int
	Subcategories []SubcategoryStat
}

type SubcategoryStat struct {
	SubcategoryID string
	Name          string
	Icon          string
	Swatch        int
	Amount        int64
	Count         int
}

type MerchantStat struct {
	MerchantID string
	Name       string
	Count      int
	Amount     int64
}

type BalancePoint struct {
	Bucket  string
	Income  int64
	Expense int64
	Net     int64
}

type StatsData struct {
	Total       int64
	PrevTotal   *int64
	Categories  []CategoryStat
	Merchants   []MerchantStat
	BalanceLine []BalancePoint
}

type CategoryBudgetStatus struct {
	CategoryID string
	Name       string
	Limit      int64
	Spent      int64
	Percent    float64
}

type BudgetStatus struct {
	Month          string
	TotalLimit     int64
	TotalSpent     int64
	Remaining      int64
	DailyAvailable int64
	AlertLevel     int
	ByCategory     []CategoryBudgetStatus
}

type ExportRow struct {
	Date            string
	Kind            rules.Kind
	CategoryName    string
	SubcategoryName string
	MerchantName    string
	Item            string
	TWDAmount       int64
	OrigAmount      int64
	OrigCurrency    string
	AccountLabel    string
	Tags            string
	Note            string
}

type LedgerReader interface {
	LedgerVersion(ctx context.Context) (int64, error)
	Settings(ctx context.Context) (rules.Settings, error)
	HomeMonth(ctx context.Context, month string) (HomeMonthData, error)
	CalendarMonth(ctx context.Context, month string) (CalendarMonthData, error)
	Search(ctx context.Context, query string, limit int) ([]TransactionView, error)
	Streak(ctx context.Context, today string) (StreakInfo, error)
	Accounts(ctx context.Context) (AccountsData, error)
	AccountDetail(ctx context.Context, accountID string) (AccountDetailData, error)
	AccountBalanceAt(ctx context.Context, accountID, date, excludeTxID string) (int64, error)
	Stats(ctx context.Context, q StatsQuery) (StatsData, error)
	StatsDrillDown(ctx context.Context, filter StatsDrillFilter) ([]TransactionView, error)
	BudgetStatus(ctx context.Context, month, today string, set rules.Settings) (BudgetStatus, error)
	RecurringList(ctx context.Context) ([]rules.RecurringRule, error)
	ItemUsage(ctx context.Context, subcategoryID string) (rules.ItemUsage, error)
	SubcategoryUses(ctx context.Context) (rules.Uses, error)
	MerchantTagUses(ctx context.Context) (rules.MerchantTagUses, error)
}
