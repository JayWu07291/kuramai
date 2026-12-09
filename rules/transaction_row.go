package rules

type TransactionRow struct {
	ID             string
	Kind           Kind
	Date           string
	Item           string
	SubcategoryID  *string
	AccountID      string
	ToAccountID    *string
	MerchantID     *string
	Note           *string
	PaymentMethod  *PaymentMethod
	OrigCurrency   string
	OrigAmount     int64
	ToOrigCurrency *string
	ToOrigAmount   *int64
	AccountDelta   int64
	ToAccountDelta *int64
	SubcatAmount   int64
	MarketRate     *Rate
	IsEstimate     bool
	PendingFill    bool
	ActualAmount   *int64
	RecurringID    *string
	ScheduledDate  *string
	CreatedAt      string
	UpdatedAt      string
	DeletedAt      *string
	TagIDs         []string
}

func (r TransactionRow) live() bool { return r.DeletedAt == nil }

func (r TransactionRow) DeltaOn(accountID string) int64 {
	var d int64
	if r.AccountID == accountID {
		d += r.AccountDelta
	}
	if r.ToAccountID != nil && *r.ToAccountID == accountID && r.ToAccountDelta != nil {
		d += *r.ToAccountDelta
	}
	return d
}

func (r TransactionRow) accounts() []string {
	if r.ToAccountID != nil {
		return []string{r.AccountID, *r.ToAccountID}
	}
	return []string{r.AccountID}
}
