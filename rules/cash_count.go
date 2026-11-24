package rules

import (
	"fmt"
	"time"
)

const UnrecordedCashID = "unrecorded-cash"

const cashCountItem = "現金盤點"

type CashCount struct {
	Date             string `json:"date"`
	PaymentAccountID string `json:"paymentAccountId"`
	ActualAmount     int64  `json:"actualAmount"`
}

func (CashCount) kind() Kind { return KindCashCount }

func buildCashCount(e CashCount, u usable) (built, error) {
	if _, err := time.Parse(time.DateOnly, e.Date); err != nil {
		return built{}, inputError(CodeInvalidDate, "盤點日必須是 YYYY-MM-DD 格式的日期")
	}
	account, ok := find(u.PaymentAccounts, func(a PaymentAccount) bool { return a.ID == e.PaymentAccountID })
	if !ok {
		return built{}, inputError(CodeInvalidPaymentAccount, "必須選擇一個現金帳戶")
	}
	if !account.IsCash {
		return built{}, inputError(CodeNotCashAccount, "只有現金帳戶能做現金盤點")
	}
	if account.Currency != HomeCurrency && e.ActualAmount < 0 {
		return built{}, negativeForeign("外幣現金盤點的實際金額")
	}
	if u.state == nil {
		if account.Archived {
			return built{}, inputError(CodeArchivedAccount, "封存的帳戶不能做現金盤點，請先取消封存")
		}
		if opening, ok := u.openings(account.ID); ok && e.Date < opening {
			return built{}, inputError(CodeBeforeOpeningDate, fmt.Sprintf("盤點日不能早於開帳日 %s", opening))
		}
	}
	if _, ok := find(u.Subcategories, func(s Subcategory) bool { return s.ID == UnrecordedCashID }); !ok {
		return built{}, fmt.Errorf("找不到系統子類別「未記錄的現金支出」（%s）", UnrecordedCashID)
	}
	actual := e.ActualAmount
	difference := u.book(account.ID) - actual
	b := built{
		kind:     KindCashCount,
		date:     e.Date,
		item:     cashCountItem,
		actual:   &actual,
		snapshot: cashCountSnapshot(e, difference),
		input:    encodeInput(e),
	}
	if difference == 0 {
		return b, nil
	}
	unrecorded := UnrecordedCashID
	b.postings = []PostingRow{
		{SubcategoryID: &unrecorded, Amount: difference},
		{PaymentAccountID: &e.PaymentAccountID, Amount: -difference},
	}
	if account.Currency != HomeCurrency {
		counted := u.counted(account.ID, e.Date)
		postings := atFxCost(account.Currency, b.postings)
		if difference > 0 {
			b.postings = u.spend(account.Currency, difference, counted, postings, pair(1))
		} else {
			b.postings = u.receive(account.Currency, -difference, counted, postings, pair(1))
		}
	}
	return b, nil
}

const reasonCountRecomputed = "盤點差額重算"

func countDifference(t StoredTransaction) int64 {
	for _, p := range t.Postings {
		if p.SubcategoryID != nil {
			return p.side()
		}
	}
	return 0
}

func recountAudit(before, after StoredTransaction, a audit) []AuditRow {
	old, now := countDifference(before), countDifference(after)
	if old == now {
		return nil
	}
	actual := *before.ActualAmount
	a.reason = reasonCountRecomputed
	return auditChanges(before.ID,
		snapshot{"amount": old, "bookBalance": actual + old},
		snapshot{"amount": now, "bookBalance": actual + now}, a)
}

func cashCountSnapshot(e CashCount, difference int64) snapshot {
	return snapshot{
		"kind":             KindCashCount,
		"date":             e.Date,
		"paymentAccountId": e.PaymentAccountID,
		"actualAmount":     e.ActualAmount,
		"bookBalance":      e.ActualAmount + difference,
		"amount":           difference,
	}
}
