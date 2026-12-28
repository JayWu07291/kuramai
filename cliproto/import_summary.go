package cliproto

type ImportSummary struct {
	ExpenseCount        int    `json:"expense_count"`
	ExpenseTotalMilli   int64  `json:"expense_total_milli"`
	IncomeCount         int    `json:"income_count"`
	IncomeTotalMilli    int64  `json:"income_total_milli"`
	OpeningBalanceMilli int64  `json:"opening_balance_milli"`
	StartDate           string `json:"start_date"`
	EndDate             string `json:"end_date"`
}
