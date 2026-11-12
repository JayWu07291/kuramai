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
	Date             string
	PaymentAccountID string
	// ActualAmount 是錢包裡實際的現金金額，0 或正數，幣別是帳戶的幣別。外幣是百分之一單位。
	ActualAmount int64
}

func (CashCount) entry() {}

// BookBalance 是付款帳戶 accountID 在 date 當天結束時的帳上餘額，APP 用它在送出前顯示差額。
// 台幣帳戶是台幣金額，外幣帳戶是原幣餘額（百分之一單位）。帳戶有期初餘額時，只算開帳日當天和之後的分錄。
// exclude 是不算進去的交易：修改盤點時是那筆盤點自己，新增時是空字串。資料來自 History.AccountTransactions。
func BookBalance(h History, accountID, date, exclude string) (int64, error) {
	balance, _, err := usable{History: h, editing: exclude}.bookBalance(accountID, date)
	return balance, err
}

// accountEntry 是記在一個付款帳戶上的一筆交易：交易日、種類和它在這個帳戶上的分錄的金額（帳戶的幣別）。
type accountEntry struct {
	date  string
	kind  Kind
	sides []int64
}

// bookBalance 回傳 accountID 在 date 當天結束時的帳上餘額，和帳戶的開帳日（沒有期初餘額時是空字串）。
// 讀到的交易換成這次送出到目前為止的內容（u.sent）：同一次送出前面的修改也算進去。u.editing 不算。
func (u usable) bookBalance(accountID, date string) (int64, string, error) {
	stored, ok := u.AccountTransactions[accountID]
	if !ok {
		return 0, "", fmt.Errorf("history 缺少付款帳戶 %s 的交易：算不出帳上餘額", accountID)
	}
	var entries []accountEntry
	sent := map[string]bool{}
	if u.sent != nil {
		bySent := map[string][]int64{}
		for _, p := range u.sent.Rows.Postings {
			if p.PaymentAccountID != nil && *p.PaymentAccountID == accountID {
				bySent[p.TxID] = append(bySent[p.TxID], sideOf(p.OrigAmount, p.Amount))
			}
		}
		for _, t := range u.sent.Rows.Transactions {
			sent[t.ID] = true
			if t.DeletedAt == nil && t.ID != u.editing && len(bySent[t.ID]) > 0 {
				entries = append(entries, accountEntry{t.Date, Kind(t.Kind), bySent[t.ID]})
			}
		}
	}
	for _, t := range stored {
		if sent[t.ID] || t.ID == u.editing || t.DeletedAt != nil {
			continue
		}
		e := accountEntry{date: t.Date, kind: Kind(t.Kind)}
		for _, p := range t.Postings {
			if p.PaymentAccountID != nil && *p.PaymentAccountID == accountID {
				e.sides = append(e.sides, p.side())
			}
		}
		entries = append(entries, e)
	}
	opening := ""
	for _, e := range entries {
		if e.kind == KindOpeningBalance {
			opening = e.date
		}
	}
	var balance int64
	for _, e := range entries {
		if e.date > date || e.date < opening {
			continue
		}
		for _, s := range e.sides {
			balance += s
		}
	}
	return balance, opening, nil
}

// sideOf 和 StoredPosting.side 相同：外幣分錄是原幣金額，台幣分錄是台幣金額。
func sideOf(orig *int64, amount int64) int64 {
	if orig != nil {
		return *orig
	}
	return amount
}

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
	// 修改時也擋：封存的帳戶上的盤點只能刪除。
	if account.Archived {
		return built{}, inputError(CodeArchivedAccount, "封存的帳戶不能做現金盤點，請先取消封存")
	}
	book, opening, err := u.bookBalance(account.ID, e.Date)
	if err != nil {
		return built{}, err
	}
	if e.Date < opening {
		return built{}, inputError(CodeBeforeOpeningDate, fmt.Sprintf("盤點日不能早於開帳日 %s", opening))
	}
	if _, ok := find(u.Subcategories, func(s Subcategory) bool { return s.ID == UnrecordedCashID }); !ok {
		return built{}, fmt.Errorf("找不到系統子類別「未記錄的現金支出」（%s）", UnrecordedCashID)
	}
	actual, difference := e.ActualAmount, book-e.ActualAmount
	b := built{
		kind:     KindCashCount,
		date:     e.Date,
		item:     cashCountItem,
		actual:   &actual,
		empty:    difference == 0,
		snapshot: cashCountSnapshot(e, difference),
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
		b.postings = atFxCost(account.Currency, b.postings)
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

// cashCountSnapshot 還原現金盤點：「未記錄的現金支出」和現金帳戶各一筆分錄，差額是子類別那邊的金額（外幣是原幣）。
func (t StoredTransaction) cashCountSnapshot() (snapshot, error) {
	var subcategory, account *StoredPosting
	for i := range t.Postings {
		p := &t.Postings[i]
		switch {
		case p.SubcategoryID != nil && subcategory == nil:
			subcategory = p
		case p.PaymentAccountID != nil && account == nil:
			account = p
		default:
			return nil, fmt.Errorf("現金盤點 %s 的分錄要是子類別和付款帳戶各一筆", t.ID)
		}
	}
	if subcategory == nil || account == nil || t.ActualAmount == nil {
		return nil, fmt.Errorf("現金盤點 %s 要有子類別和付款帳戶各一筆分錄，和實際金額", t.ID)
	}
	s := cashCountSnapshot(CashCount{Date: t.Date, PaymentAccountID: *account.PaymentAccountID, ActualAmount: *t.ActualAmount}, subcategory.side())
	if subcategory.OrigAmount != nil {
		s["homeAmount"] = abs(subcategory.Amount)
	}
	return s, nil
}

// checkKindKept 擋下種類互改：支出和收入可以互改，轉帳、現金盤點、期初餘額只能改成同一種。
func checkKindKept(before Kind, e Entry) error {
	var after Kind
	switch e.(type) {
	case Transfer:
		after = KindTransfer
	case CashCount:
		after = KindCashCount
	case OpeningBalance:
		after = KindOpeningBalance
	default:
		after = KindExpense
	}
	if before == KindIncome {
		before = KindExpense
	}
	if before == after {
		return nil
	}
	if before == KindTransfer || after == KindTransfer {
		if before == KindExpense || after == KindExpense {
			return inputError(CodeKindChanged, "轉帳不能改成支出或收入，支出和收入也不能改成轉帳")
		}
	}
	return inputError(CodeKindChanged, "現金盤點和期初餘額不能改成別種交易，別種交易也不能改成它們")
}
