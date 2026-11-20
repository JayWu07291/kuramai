package rules

import (
	"fmt"
	"time"
)

// 現金盤點（GLOSSARY「現金盤點」）：拿實際金額和盤點日的帳上餘額比，差額記成一筆現金盤點交易，
// 「未記錄的現金支出」+差額、現金帳戶 −差額，所以盤點後帳戶餘額等於實際金額，差額也計入月支出。
// 移植自 worker/src/cash-count.ts。

// UnrecordedCashID 是系統子類別「未記錄的現金支出」的 id，由 api/migrations 的預設子類別建立。
const UnrecordedCashID = "unrecorded-cash"

const cashCountItem = "現金盤點"

// CashCount 是一筆現金盤點的內容（輸入）：實際金額和盤點日。新增時用 NewTransaction，修改時用 EditTransaction，刪除用 DeleteTransaction。
// 差額是結果：重放依盤點日當天結束時的帳上餘額（不含這筆）算。補記、修改或刪除盤點日之前的交易後，盤點成為連帶交易，差額跟著重算。
// 差額是 0 的盤點保留：有交易列和輸入，沒有分錄。
type CashCount struct {
	// Date 是盤點日：差額記在這天，帳上餘額算到這天結束為止。
	Date             string `json:"date"`
	PaymentAccountID string `json:"paymentAccountId"`
	// ActualAmount 是錢包裡實際的現金金額，0 或正數，幣別是帳戶的幣別。外幣是百分之一單位。
	ActualAmount int64 `json:"actualAmount"`
}

func (CashCount) kind() Kind { return KindCashCount }

func buildCashCount(e CashCount, u usable) (built, error) {
	if _, err := time.Parse(time.DateOnly, e.Date); err != nil {
		return built{}, inputError(CodeInvalidDate, "盤點日必須是 YYYY-MM-DD 格式的日期")
	}
	if e.ActualAmount < 0 {
		return built{}, inputError(CodeInvalidAmount, "實際金額不能是負的")
	}
	account, ok := find(u.PaymentAccounts, func(a PaymentAccount) bool { return a.ID == e.PaymentAccountID })
	if !ok {
		return built{}, inputError(CodeInvalidPaymentAccount, "必須選擇一個現金帳戶")
	}
	if !account.IsCash {
		return built{}, inputError(CodeNotCashAccount, "只有現金帳戶能做現金盤點")
	}
	if u.state == nil {
		// 修改時也擋：封存的帳戶上的盤點只能刪除。
		if account.Archived {
			return built{}, inputError(CodeArchivedAccount, "封存的帳戶不能做現金盤點，請先取消封存")
		}
		// 記憶體帳本沒有這個帳戶的完整交易時不知道開帳日，組裝之後回傳 *MissingError。
		if opening, ok := u.openings(account.ID); ok && e.Date < opening {
			return built{}, inputError(CodeBeforeOpeningDate, fmt.Sprintf("盤點日不能早於開帳日 %s", opening))
		}
	}
	if _, ok := find(u.Subcategories, func(s Subcategory) bool { return s.ID == UnrecordedCashID }); !ok {
		return built{}, fmt.Errorf("找不到系統子類別「未記錄的現金支出」（%s）", UnrecordedCashID)
	}
	// 差額是盤點日當天結束時的帳上餘額（不含這筆）減實際金額：重放把現金盤點排在當天的最後。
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
	// 差額是 0 的盤點沒有分錄。
	if difference == 0 {
		return b, nil
	}
	unrecorded := UnrecordedCashID
	// 「未記錄的現金支出」+差額、現金帳戶 −差額，加總為 0。錢包比帳上多時差額是負的。
	b.postings = []PostingRow{
		{SubcategoryID: &unrecorded, Amount: difference},
		{PaymentAccountID: &e.PaymentAccountID, Amount: -difference},
	}
	// 外幣現金帳戶比的是原幣餘額，差額的台幣金額由「未記錄的現金支出」吸收（ADR-0011）：
	// 短少是流出，和付款一樣依換匯成本，不夠的部分是未補足；多出來是流入來源，用交易日的市場匯率。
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

// reasonCountRecomputed 是連帶重算的現金盤點的稽核紀錄的原因：使用者沒有改它，盤點日之前的交易改了，差額跟著重算。
const reasonCountRecomputed = "盤點差額重算"

// countDifference 是讀到的現金盤點的差額：「未記錄的現金支出」那邊的金額（外幣是原幣）。沒有分錄時是 0。
func countDifference(t StoredTransaction) int64 {
	for _, p := range t.Postings {
		if p.SubcategoryID != nil {
			return p.side()
		}
	}
	return 0
}

// recountAudit 是連帶重算的現金盤點的稽核紀錄：差額（amount）和盤點前的帳上餘額（bookBalance）的變化。
// before 是記憶體帳本中的盤點，after 是重放的結果。差額沒變時沒有變更列。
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

// cashCountSnapshot：amount 是差額（有正負號），bookBalance 是實際金額 + 差額。外幣帳戶另外記 homeAmount（見 finalSnapshot）。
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
