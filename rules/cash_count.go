package rules

const UnrecordedExpenseID = "unrecorded-expense"

const cashCountItem = "盤點"

type CashCount struct {
	Date             string
	PaymentAccountID string
	ActualAmount     int64
}

func (CashCount) kind() Kind { return KindCashCount }

func buildCashCount(e CashCount, u usable) (built, error) {
	if err := checkDate(e.Date, "盤點日"); err != nil {
		return built{}, err
	}
	account, ok := find(u.PaymentAccounts, func(a PaymentAccount) bool { return a.ID == e.PaymentAccountID })
	if !ok {
		return built{}, inputError(CodeInvalidPaymentAccount, "必須選擇一個付款帳戶")
	}
	if account.Kind == AccountInvestment {
		return built{}, inputError(CodeNotCountable, "投資帳戶不能盤點")
	}
	if account.Archived && !u.replay && !u.kept[account.ID] {
		return built{}, inputError(CodeArchivedAccount, "封存的帳戶不能盤點，請先取消封存")
	}
	if err := u.systemSubcategory(UnrecordedExpenseID, "未記錄的支出"); err != nil {
		return built{}, err
	}
	actual := e.ActualAmount
	return built{row: countRow(TransactionRow{
		Kind: KindCashCount, Date: e.Date, Item: cashCountItem, AccountID: account.ID,
		OrigCurrency: account.Currency, ActualAmount: &actual,
	}, u.book, u.rate)}, nil
}

func countRow(row TransactionRow, book int64, rate *Rate) TransactionRow {
	d := book - *row.ActualAmount
	row.OrigAmount, row.AccountDelta, row.SubcategoryID = d, -d, nil
	if d != 0 {
		unrecorded := UnrecordedExpenseID
		row.SubcategoryID = &unrecorded
	}
	if !foreign(row.OrigCurrency) {
		row.SubcatAmount = d
		return row
	}
	row.MarketRate, row.SubcatAmount, row.PendingFill = rate, 0, rate == nil
	if rate != nil {
		row.SubcatAmount = MulRate(d, *rate)
	}
	return row
}
