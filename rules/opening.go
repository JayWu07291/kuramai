package rules

const openingItem = "期初餘額"

type OpeningBalance struct {
	Date             string
	PaymentAccountID string
	Amount           int64
}

func (OpeningBalance) kind() Kind { return KindOpeningBalance }

func OpeningTxID(accountID string) string {
	return "opening-balance-" + accountID
}

func buildOpening(e OpeningBalance, u usable) (built, error) {
	if err := checkDate(e.Date, "開帳日"); err != nil {
		return built{}, err
	}
	account, ok := find(u.PaymentAccounts, func(a PaymentAccount) bool { return a.ID == e.PaymentAccountID })
	if !ok {
		return built{}, inputError(CodeInvalidPaymentAccount, "必須選擇一個付款帳戶")
	}
	return built{row: TransactionRow{
		Kind: KindOpeningBalance, Date: e.Date, Item: openingItem, AccountID: account.ID,
		OrigCurrency: account.Currency, OrigAmount: e.Amount, AccountDelta: e.Amount,
	}}, nil
}
