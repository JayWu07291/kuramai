package rules

// 市場匯率是交易的輸入（ADR-0012）：一筆交易用過的市場匯率存在它的輸入 JSON（marketRate，見 input.go），之後重算都用同一個值。
// 1 筆交易只有 1 個外幣幣別和 1 個交易日，所以 1 個欄位就夠。分錄不存市場匯率，也沒有匯率表。
//
// 呼叫方帶的匯率（Rates）只用在 3 種情況，其他情況下輸入裡的值優先：
//   - 新交易、改了交易日或幣別的交易：輸入的市場匯率換成呼叫方帶的。沒有帶時「缺少」列出可省略的項目。
//   - 補算：待補算的交易的市場匯率換成呼叫方帶的。沒有帶時「缺少」列出必要的項目。
//   - 已經有金額的交易現在需要市場匯率、輸入裡沒有時（連帶交易，或沒改交易日和幣別、改完變成不足額的修改）：
//     補上呼叫方帶的，寫進它的輸入。沒有帶時「缺少」列出必要的項目。不得把已經有金額的交易改成 0。
//
// 不換成較新的匯率：只改備註、金額等其他欄位時，輸入裡的匯率不變。

// Rates 是呼叫方取得的匯率。
type Rates struct {
	// Market 是幣別 → 交易日（YYYY-MM-DD）→ 市場匯率（1 單位外幣的台幣 × 10^8，RateScale）。
	Market map[string]map[string]int64
	// Unavailable 是呼叫方明確回報「取不到」的市場匯率。可省略的項目取不到時組裝繼續：輸入裡的市場匯率是 null，
	// 金額需要市場匯率的交易成為待補算。必要的項目取不到時，組裝回傳 CodeMarketRateUnavailable 的 *InputError。
	Unavailable []RateDay
}

// RateDay 是一個市場匯率的（幣別, 交易日）。
type RateDay struct {
	Currency string
	Date     string
}

// lookup 是呼叫方帶的 d 的市場匯率，沒有時是 nil。
func (r Rates) lookup(d RateDay) *int64 {
	if rate, ok := r.Market[d.Currency][d.Date]; ok {
		return &rate
	}
	return nil
}

// unavailable：呼叫方回報取不到 d 的市場匯率。
func (r Rates) unavailable(d RateDay) bool {
	for _, u := range r.Unavailable {
		if u == d {
			return true
		}
	}
	return false
}

// marketDayOf 是內容 e 的市場匯率的（幣別, 交易日）：有原幣金額的交易才有。accounts 是付款帳戶（依 id）。
//   - 支出、收入：幣別不是台幣時。
//   - 轉帳：轉出帳戶是外幣時是轉出的幣別，否則轉入帳戶是外幣時是轉入的幣別。
//   - 現金盤點：外幣現金帳戶。
//
// 期初餘額沒有：它的台幣金額是使用者給的換匯成本起點，不用市場匯率。
func marketDayOf(e Entry, accounts map[string]PaymentAccount) (RateDay, bool) {
	foreign := func(c string) bool { return c != "" && c != HomeCurrency }
	var currency, date string
	switch e := e.(type) {
	case Expense:
		currency, date = e.Currency, e.Date
	case Income:
		currency, date = e.Currency, e.Date
	case Transfer:
		currency, date = accounts[e.FromAccountID].Currency, e.Date
		if !foreign(currency) {
			currency = accounts[e.ToAccountID].Currency
		}
	case CashCount:
		currency, date = accounts[e.PaymentAccountID].Currency, e.Date
	}
	if !foreign(currency) {
		return RateDay{}, false
	}
	return RateDay{Currency: currency, Date: date}, true
}
