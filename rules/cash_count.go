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

// CashCount 是一筆現金盤點的內容。新增時用 NewTransaction，修改時用 EditTransaction：
// 修改改的是實際金額和盤點日，差額依新盤點日的帳上餘額（不含這筆）重算。
// 差額是 0 時，新增不記任何交易，修改則刪除這筆盤點。刪除用 DeleteTransaction。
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
	var difference int64
	if u.difference != nil {
		difference = *u.difference
	} else {
		difference = u.book(account.ID) - actual
	}
	b := built{
		kind:     KindCashCount,
		date:     e.Date,
		item:     cashCountItem,
		actual:   &actual,
		empty:    difference == 0,
		snapshot: cashCountSnapshot(e, difference),
		input:    encodeInput(e),
	}
	if b.empty {
		return b, nil
	}
	unrecorded := UnrecordedCashID
	// 「未記錄的現金支出」+差額、現金帳戶 −差額，加總為 0。錢包比帳上多時差額是負的。
	b.postings = []PostingRow{
		{SubcategoryID: &unrecorded, Amount: difference},
		{PaymentAccountID: &e.PaymentAccountID, Amount: -difference},
	}
	// 外幣現金帳戶比的是原幣餘額，差額和付款一樣依換匯成本換算成台幣，由「未記錄的現金支出」吸收。
	if account.Currency != HomeCurrency {
		u.counted(account.ID, e.Date)
		b.postings = u.valuedPair(account.Currency, e.Date, b.postings, 1)
	}
	return b, nil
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
