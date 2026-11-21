package rules

import (
	"time"
)

const openingItem = "期初餘額"

type OpeningBalance struct {
	Date             string `json:"date"`
	PaymentAccountID string `json:"paymentAccountId"`
	Amount           int64  `json:"amount"`
	OrigAmount       int64  `json:"origAmount"`
}

func (OpeningBalance) kind() Kind { return KindOpeningBalance }

func OpeningTxID(accountID string) string {
	return "opening-balance-" + accountID
}

func buildOpening(e OpeningBalance, u usable) (built, error) {
	if _, err := time.Parse(time.DateOnly, e.Date); err != nil {
		return built{}, inputError(CodeInvalidDate, "開帳日必須是 YYYY-MM-DD 格式的日期")
	}
	account, ok := find(u.PaymentAccounts, func(a PaymentAccount) bool { return a.ID == e.PaymentAccountID })
	if !ok {
		return built{}, inputError(CodeInvalidPaymentAccount, "必須選擇一個付款帳戶")
	}
	foreign := account.Currency != HomeCurrency
	if !foreign && e.OrigAmount != 0 {
		return built{}, inputError(CodeInvalidAmount, "台幣帳戶的期初餘額沒有原幣金額")
	}
	if e.OrigAmount < 0 {
		return built{}, inputError(CodeInvalidAmount, "外幣帳戶的期初原幣金額不能是負的")
	}
	if foreign && e.OrigAmount == 0 && e.Amount != 0 {
		return built{}, inputError(CodeInvalidAmount, "外幣帳戶的期初餘額要同時給原幣金額和台幣成本")
	}
	if foreign && e.Amount < 0 && u.state == nil {
		return built{}, inputError(CodeInvalidAmount, "外幣帳戶的期初台幣成本不能是負的")
	}
	p := PostingRow{PaymentAccountID: &e.PaymentAccountID, Amount: e.Amount}
	if foreign {
		currency, orig := account.Currency, e.OrigAmount
		p.OrigCurrency, p.OrigAmount, p.FxRate = &currency, &orig, rateOf(e.Amount, orig)
		u.addInflow(currency, orig, e.Amount)
	}
	return built{
		kind:     KindOpeningBalance,
		date:     e.Date,
		item:     openingItem,
		postings: []PostingRow{p},
		snapshot: openingSnapshot(e, foreign),
		input:    encodeInput(e),
	}, nil
}

func openingSnapshot(e OpeningBalance, foreign bool) snapshot {
	s := snapshot{
		"kind":             KindOpeningBalance,
		"date":             e.Date,
		"paymentAccountId": e.PaymentAccountID,
		"amount":           e.Amount,
	}
	if foreign {
		s["origAmount"] = e.OrigAmount
	}
	return s
}
