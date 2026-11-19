package rules

import "maps"

// 估算金額的補算（GLOSSARY「估算金額」）：記帳時沒有那一天的市場匯率，台幣金額先記 0、匯率是 null。
// APP 之後取得匯率，用 FillEstimate 補上台幣金額，連同受影響的換匯成本和稽核紀錄一起送出。
// 補算的時機由 APP 決定。

// reasonFill 是補算的交易的稽核紀錄的原因。
const reasonFill = "估算金額補算"

// FillEstimate 是補算一筆仍是估算金額的交易：依交易日的市場匯率（CommitInput.Rates）補上台幣金額。
// Before 是讀到的交易：依「仍是估算金額的交易」的讀取（api-examples/estimate-transactions-200.json）。
//
// 補算的交易不是目標交易：使用者沒有改它，版本不變，和連帶交易相同。交易列照讀到的內容送出。
//   - 記在台幣銀行帳戶上的估算：每筆還沒有匯率的分錄，台幣金額 = 原幣金額 × 匯率，四捨五入時正負兩邊用同一個絕對值。
//   - 記在外幣帳戶上的估算（沒有換匯成本時改用市場匯率）：重算那個幣別的換匯成本，
//     之後結果跟著變的交易是連帶交易。History.FxTransactions 要有那個幣別。
//
// 409 不帶補算的交易的內容：它不是目標交易。帳本版本號不一致時，APP 重讀「仍是估算金額的交易」再補算。
//
// 沒有那一天的匯率，或交易已經不是還沒補算的估算時，不送出任何內容。
type FillEstimate struct {
	Before StoredTransaction
}

func (FillEstimate) change() {}

// pending：分錄是還沒補算的估算金額：需要市場匯率，算的時候沒有。
func (p StoredPosting) pending() bool {
	return PostingRow{IsEstimate: p.IsEstimate, FxRate: p.FxRate, OrigCurrency: p.OrigCurrency, OrigAmount: p.OrigAmount}.pending()
}

func (p PostingRow) pending() bool {
	return p.IsEstimate && p.FxRate == nil && p.OrigCurrency != nil && p.OrigAmount != nil
}

// markPendingFill 寫入送出的每筆交易列的「待補算」：有分錄還沒補算時是 true。
// 分錄要等換匯成本重算後才確定，所以在組裝的最後執行。刪除的交易列不送分錄，照讀到的值。
// 過渡做法：市場匯率還不在輸入裡，「需要市場匯率、輸入裡沒有」現在等於「有分錄還沒補算」。市場匯率放進輸入的 ticket 改成看輸入。
func markPendingFill(commit *Commit) {
	pending := map[string]bool{}
	for _, p := range commit.Rows.Postings {
		if p.pending() {
			pending[p.TxID] = true
		}
	}
	for i := range commit.Rows.Transactions {
		if t := &commit.Rows.Transactions[i]; t.DeletedAt == nil {
			t.PendingFill = pending[t.ID]
		}
	}
}

// fillResult 是 fillEstimate 的結果。
type fillResult int

const (
	// notFilled：沒有那一天的匯率，或沒有還沒補算的分錄，沒有送出任何內容。
	notFilled fillResult = iota
	// filledOnHomeAccount：補算了記在台幣銀行帳戶上的估算，交易列、分錄和稽核紀錄已經放進送出。
	filledOnHomeAccount
	// leftToFxPass：交易記在外幣帳戶上，由換匯成本的重算補算。
	leftToFxPass
)

// fillEstimate 補算記在台幣銀行帳戶上的估算。
func fillEstimate(commit *Commit, before StoredTransaction, h History, rates Rates, a audit) fillResult {
	for _, p := range before.Postings {
		if p.PaymentAccountID == nil {
			continue
		}
		if account, ok := find(h.PaymentAccounts, func(x PaymentAccount) bool { return x.ID == *p.PaymentAccountID }); ok && account.Currency != HomeCurrency {
			return leftToFxPass
		}
	}
	postings := before.postingRows()
	var oldHome, newHome int64
	done := false
	for i, p := range before.Postings {
		if !p.pending() {
			continue
		}
		rate, ok := rates.Market[*p.OrigCurrency][before.Date]
		if !ok {
			continue
		}
		postings[i].Amount, postings[i].FxRate = estimate(*p.OrigAmount, rate), &rate
		done = true
		if p.SubcategoryID != nil {
			oldHome, newHome = abs(p.Amount), abs(postings[i].Amount)
		}
	}
	if !done {
		return notFilled
	}
	commit.Rows.Transactions = append(commit.Rows.Transactions, before.TransactionRow)
	for _, p := range postings {
		commit.Rows.Postings = append(commit.Rows.Postings, *p)
	}
	if oldHome != newHome {
		o, n := jsonOf(oldHome), jsonOf(newHome)
		commit.Rows.AuditLog = append(commit.Rows.AuditLog, a.row(before.ID, "homeAmount", &o, &n))
	}
	return filledOnHomeAccount
}

// withStoredRates 是呼叫方帶的匯率，加上讀到的交易中估算金額用過的市場匯率：分錄標成估算、有原幣金額、有匯率時，
// 那個匯率就是它交易日的市場匯率。呼叫方沒有帶那一天的匯率時沿用它，呼叫方帶的優先。
// 補算只帶那一筆交易日的匯率；沒有這一步，換匯成本重算會把同幣別其他已經估算的交易改回 0，修改已經補算的估算（例如只改備註）也會回到還沒補算。
func withStoredRates(rates Rates, h History) Rates {
	market := map[string]map[string]float64{}
	for currency, byDate := range rates.Market {
		market[currency] = maps.Clone(byDate)
	}
	keep := func(txs []StoredTransaction) {
		for _, t := range txs {
			for _, p := range t.Postings {
				if !p.IsEstimate || p.FxRate == nil || p.OrigCurrency == nil || p.OrigAmount == nil {
					continue
				}
				if market[*p.OrigCurrency] == nil {
					market[*p.OrigCurrency] = map[string]float64{}
				}
				if _, ok := market[*p.OrigCurrency][t.Date]; !ok {
					market[*p.OrigCurrency][t.Date] = *p.FxRate
				}
			}
		}
	}
	for _, txs := range h.MonthTransactions {
		keep(txs)
	}
	for _, txs := range h.FxTransactions {
		keep(txs)
	}
	return Rates{Market: market}
}
