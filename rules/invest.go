package rules

const InvestGainLossID = "invest-gain-loss"

const (
	ModeInvestBuy  EntryMode = "investBuy"
	ModeInvestSell EntryMode = "investSell"
)

func investRule(from, to PaymentAccount) (EntryAllowed, error) {
	switch {
	case from.Kind != AccountInvestment && to.SettlementAccountID == from.ID:
		return allowed(ModeInvestBuy, nil, HomeCurrency, ""), nil
	case to.Kind != AccountInvestment && from.SettlementAccountID == to.ID:
		return allowed(ModeInvestSell, nil, HomeCurrency, HomeCurrency), nil
	}
	return EntryAllowed{}, inputError(CodeInvalidPaymentAccount, "投資帳戶只能和它的交割帳戶轉帳")
}

func buildSale(e Transfer, row TransactionRow, u usable) (built, error) {
	if e.Amount < 0 {
		return built{}, inputError(CodeInvalidSaleCost, "賣掉的成本不得是負數")
	}
	if e.ToAmount < 0 {
		return built{}, inputError(CodeInvalidToAmount, "賣出的實收金額不得是負數")
	}
	if err := u.systemSubcategory(InvestGainLossID, "投資損益"); err != nil {
		return built{}, err
	}
	gainLoss, currency, proceeds := InvestGainLossID, HomeCurrency, e.ToAmount
	row.SubcategoryID, row.ToOrigCurrency, row.ToOrigAmount, row.ToAccountDelta = &gainLoss, &currency, &proceeds, &proceeds
	row.SubcatAmount = e.ToAmount - e.Amount
	return built{row: row}, nil
}

func (a *assembly) checkSales() error {
	accounts := a.accounts()
	for _, r := range a.rows {
		if !r.now.live() || r.now.Kind != KindTransfer || accounts[r.now.AccountID].Kind != AccountInvestment {
			continue
		}
		key := BalanceKey{AccountID: r.now.AccountID, Date: r.now.Date}
		if !r.insert {
			key.ExcludeTxID = r.now.ID
		}
		dayEnd := position{date: r.now.Date, rank: rankOf(KindCashCount) + 1}
		base, err := a.v.balance(key, dayEnd)
		if err != nil {
			return err
		}
		if cost := base + a.pendingDelta(key.AccountID, r.now.ID, dayEnd); r.now.OrigAmount > cost {
			return inputError(CodeInvalidSaleCost, accounts[key.AccountID].Name+"賣掉的成本不得大於賣出日的成本")
		}
	}
	return nil
}
