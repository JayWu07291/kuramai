package rules

import (
	"fmt"
	"time"
)

// 期初餘額（GLOSSARY「期初餘額」）：付款帳戶在開帳日當天的起始餘額。一個付款帳戶一筆，交易日是開帳日。
// 移植自 worker/src/payment-accounts.ts 的 setOpeningBalance。舊的另一邊記在 equity；新帳本沒有 equity，
// 期初餘額只有付款帳戶 1 筆分錄，是唯一加總不為 0 的交易（ADR-0009）。它計入那個帳戶在開帳日月份的月彙總和帳戶餘額，
// 不碰子類別，所以月支出和月收入不受影響。

const openingItem = "期初餘額"

// OpeningBalance 是一個付款帳戶的期初餘額。第一次設定用 NewTransaction，TxID 要是 OpeningTxID(PaymentAccountID)；
// 再設定用 EditTransaction 修改同一筆。期初餘額不能刪除，要歸零時把金額改成 0。
type OpeningBalance struct {
	// Date 是開帳日。
	Date             string `json:"date"`
	PaymentAccountID string `json:"paymentAccountId"`
	// Amount 是台幣金額，可以是 0 或負數。外幣帳戶是期初原幣的台幣成本：換匯成本的起點（ADR-0007）。
	Amount int64 `json:"amount"`
	// OrigAmount 是外幣帳戶的期初原幣金額（百分之一單位），0 或正數。台幣帳戶一定是 0。
	OrigAmount int64 `json:"origAmount"`
}

func (OpeningBalance) entry() {}

// OpeningTxID 是付款帳戶 accountID 的期初餘額交易的 id：一個付款帳戶一筆，兩台裝置同時第一次設定時 D1 的主鍵擋下後送出的那台。
func OpeningTxID(accountID string) string {
	return "opening-balance-" + accountID
}

func buildOpening(e OpeningBalance, u usable) (built, error) {
	if _, err := time.Parse(time.DateOnly, e.Date); err != nil {
		return built{}, inputError(CodeInvalidDate, "開帳日必須是 YYYY-MM-DD 格式的日期")
	}
	// 和舊 TS 相同，封存的付款帳戶也可以設期初餘額。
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
	// 沒有原幣就沒有台幣成本：舊 TS 擋下沒給原幣金額的外幣期初餘額，Go 的 0 就是沒給。
	if foreign && e.OrigAmount == 0 && e.Amount != 0 {
		return built{}, inputError(CodeInvalidAmount, "外幣帳戶的期初餘額要同時給原幣金額和台幣成本")
	}
	p := PostingRow{PaymentAccountID: &e.PaymentAccountID, Amount: e.Amount}
	if foreign {
		// 外幣腳，台幣金額固定（見 fx.go 的 revalue）。原幣是 0 時沒有匯率。
		currency, orig := account.Currency, e.OrigAmount
		p.OrigCurrency, p.OrigAmount = &currency, &orig
		if orig != 0 {
			rate := rateOf(e.Amount, orig)
			p.FxRate = &rate
		}
	}
	return built{
		kind:     KindOpeningBalance,
		date:     e.Date,
		item:     openingItem,
		postings: []PostingRow{p},
		snapshot: openingSnapshot(e, foreign),
		input:    encodeInput(KindOpeningBalance, e),
	}, nil
}

// openingSnapshot：origAmount 只有外幣帳戶有。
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

// openingSnapshot 還原期初餘額：付款帳戶 1 筆分錄。
func (t StoredTransaction) openingSnapshot() (snapshot, error) {
	if len(t.Postings) != 1 || t.Postings[0].PaymentAccountID == nil {
		return nil, fmt.Errorf("期初餘額 %s 要有付款帳戶 1 筆分錄", t.ID)
	}
	p := t.Postings[0]
	e := OpeningBalance{Date: t.Date, PaymentAccountID: *p.PaymentAccountID, Amount: p.Amount}
	if p.OrigAmount != nil {
		e.OrigAmount = *p.OrigAmount
	}
	return openingSnapshot(e, p.OrigAmount != nil), nil
}
