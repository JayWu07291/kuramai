package rules

import "fmt"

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

func checkBuy(e Transfer) error {
	if e.Amount < 0 {
		return inputError(CodeInvalidAmount, "買進的金額不得是負數")
	}
	return nil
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
	isSale := func(r TransactionRow) bool {
		return r.live() && r.Kind == KindTransfer && accounts[r.AccountID].Kind == AccountInvestment
	}
	var sales []BalanceKey
	byKey := map[BalanceKey]TransactionRow{}
	addSale := func(r TransactionRow, exclude string) {
		k := BalanceKey{AccountID: r.AccountID, Date: r.Date, ExcludeTxID: exclude}
		sales, byKey[k] = append(sales, k), r
	}
	changed, from := map[string]bool{}, map[string]string{}
	for _, r := range a.rows {
		changed[r.now.ID] = true
		for _, row := range []*TransactionRow{&r.now, r.old} {
			if row == nil {
				continue
			}
			for _, id := range row.accounts() {
				if d, ok := from[id]; accounts[id].Kind == AccountInvestment && (!ok || row.Date < d) {
					from[id] = row.Date
				}
			}
		}
		if isSale(r.now) {
			exclude := r.now.ID
			if r.insert {
				exclude = ""
			}
			addSale(r.now, exclude)
		}
	}
	for _, id := range sortedKeys(from) {
		for _, t := range a.v.laterSales(id, from[id]) {
			if !changed[t.ID] && isSale(t) {
				addSale(t, t.ID)
			}
		}
	}
	for _, k := range sales {
		r := byKey[k]
		dayEnd := position{date: r.Date, rank: rankOf(KindCashCount) + 1}
		base, err := a.v.balance(k, dayEnd)
		if err != nil {
			return err
		}
		if cost := base + a.pendingDelta(k.AccountID, r.ID, dayEnd); r.OrigAmount > cost {
			return inputError(CodeInvalidSaleCost, fmt.Sprintf("%s在 %s 賣掉的成本不得大於當天的成本", accounts[k.AccountID].Name, r.Date))
		}
	}
	return nil
}
