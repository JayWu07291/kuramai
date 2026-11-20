package rules_test

import (
	"encoding/json"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

// 市場匯率是交易的輸入（ADR-0012）：一筆交易用過的市場匯率存在它的輸入 JSON 裡，之後重算都用同一個值。

// 同一天有 2 筆刷卡的估算，匯率是 0.21 和 0.22。只改第 2 筆的備註後，它的台幣金額不變，稽核紀錄沒有金額的修改。
func TestEditingTheNoteKeepsTheMarketRateOfTheInput(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 21_000_000), payByCard("first", "2027-05-01", "JPY", 1000*yen))
	_, l = fxSend(t, l, jpyOn("2027-05-01", 22_000_000), payByCard("second", "2027-05-01", "JPY", 1000*yen))
	e := cardLunch("2027-05-01", "JPY", 1000*yen)
	e.Note = "補備註"
	commit, l := fxSend(t, l, nil, rules.EditTransaction{TxID: "second", Entry: e, SeenVersion: 1})
	if got := homeOf(t, l, "second"); got != 220 {
		t.Errorf("台幣金額是 %d，要 220", got)
	}
	assertAudit(t, auditOf(t, commit, "second"), map[string][2]string{"note": {"null", `"補備註"`}})
}

// 估算分錄的 fx_rate 是台幣金額 ÷ 原幣，不是市場匯率：1,800 日圓、匯率 0.2134，台幣金額 384，fx_rate 是 21,333,333。
func TestEstimatePostingFxRateIsTheHomeAmountOverTheOriginalAmount(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 21_340_000), payByCard("pay", "2027-05-01", "JPY", 1800*yen))
	assertFxPostings(t, l, "pay", []fxPosting{
		{subcategory: "lunch", amount: 384, orig: 1800 * yen, rate: 21_333_333, estimate: true},
		{account: "esun", amount: -384, orig: -1800 * yen, rate: 21_333_333, estimate: true},
	})
}

// inputRate 是交易列的輸入 JSON 裡的市場匯率，null 時是 nil。
func inputRate(t *testing.T, row rules.TransactionRow) *int64 {
	t.Helper()
	var v struct {
		MarketRate *int64 `json:"marketRate"`
	}
	if err := json.Unmarshal(row.Input, &v); err != nil {
		t.Fatal(err)
	}
	return v.MarketRate
}

// assertInputRate 檢查記憶體帳本中交易 txID 的輸入裡的市場匯率。want 是 0 時要是 null。
func assertInputRate(t *testing.T, l rules.Ledger, txID string, want int64) {
	t.Helper()
	tx, _ := l.Transaction(txID)
	got := inputRate(t, tx.TransactionRow)
	switch {
	case want == 0 && got != nil:
		t.Errorf("%s 的市場匯率是 %d，要 null", txID, *got)
	case want != 0 && (got == nil || *got != want):
		t.Errorf("%s 的市場匯率是 %v，要 %d", txID, got, want)
	}
}

// 呼叫方帶了匯率時，用換匯成本付款的交易也存下匯率：欄位的意思是記帳時取得的交易日市場匯率，有值不代表金額用了它。
func TestFxCostPaymentStoresTheMarketRateTheCallerBrought(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-05-01", 14500, 50000*yen))
	_, l = fxSend(t, l, jpyOn("2027-05-02", 21_000_000), payLunch("pay", "2027-05-02", 1000*yen))
	if got := homeOf(t, l, "pay"); got != 290 {
		t.Errorf("台幣金額是 %d，要依換匯成本 290", got)
	}
	assertInputRate(t, l, "pay", 21_000_000)
}

// 改了交易日時換掉市場匯率：5/1 依 0.21 估算的刷卡改到 5/2，用呼叫方帶的 5/2 的 0.22。
func TestChangingTheDateReplacesTheMarketRate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 21_000_000), payByCard("pay", "2027-05-01", "JPY", 1000*yen))
	_, l = fxSend(t, l, jpyOn("2027-05-02", 22_000_000),
		rules.EditTransaction{TxID: "pay", Entry: cardLunch("2027-05-02", "JPY", 1000*yen), SeenVersion: 1})
	if got := homeOf(t, l, "pay"); got != 220 {
		t.Errorf("台幣金額是 %d，要 220", got)
	}
	assertInputRate(t, l, "pay", 22_000_000)
}

// 改了其他欄位時不換市場匯率：原幣金額從 1,000 改成 2,000 日圓，呼叫方帶了 5/1 較新的 0.25，仍用輸入裡的 0.21。
func TestChangingTheAmountKeepsTheMarketRate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 21_000_000), payByCard("pay", "2027-05-01", "JPY", 1000*yen))
	_, l = fxSend(t, l, jpyOn("2027-05-01", 25_000_000),
		rules.EditTransaction{TxID: "pay", Entry: cardLunch("2027-05-01", "JPY", 2000*yen), SeenVersion: 1})
	if got := homeOf(t, l, "pay"); got != 420 {
		t.Errorf("台幣金額是 %d，要依 0.21 算成 420", got)
	}
	assertInputRate(t, l, "pay", 21_000_000)
}

// 呼叫方帶了較新的匯率時，已有匯率的交易金額不變：只改備註，送出沒有分錄的修改。
func TestANewerRateDoesNotChangeATransactionThatHasARate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 21_000_000), payByCard("pay", "2027-05-01", "JPY", 1000*yen))
	e := cardLunch("2027-05-01", "JPY", 1000*yen)
	e.Note = "一蘭"
	commit, l := fxSend(t, l, jpyOn("2027-05-01", 25_000_000), rules.EditTransaction{TxID: "pay", Entry: e, SeenVersion: 1})
	if got := homeOf(t, l, "pay"); got != 210 {
		t.Errorf("台幣金額是 %d，要 210", got)
	}
	if _, ok := auditOf(t, commit, "pay")["homeAmount"]; ok {
		t.Error("稽核紀錄有台幣金額的修改")
	}
}

// earlierExchangeThenPayment 是記憶體帳本：5/1 郵局 14,500 台幣換 50,000 日圓，5/3 用現金（JPY）付 1,000 日圓。
// 記帳時取不到 5/3 的市場匯率：付款依換匯成本算成 290，輸入裡的市場匯率是 null。
func earlierExchangeThenPayment(t *testing.T) rules.Ledger {
	t.Helper()
	_, l := fxSend(t, fxLedger(t), nil,
		exchangeInto("ex", "2027-05-01", 14500, 50000*yen),
		payLunch("pay", "2027-05-03", 1000*yen),
	)
	assertInputRate(t, l, "pay", 0)
	return l
}

// 刪除一筆較早的兌換、之後的付款需要市場匯率但輸入裡沒有時，組裝回「缺少」：那筆付款的（幣別, 交易日），標成必要。
// 不把已經有金額的付款改成 0。
func TestDeletingAnExchangeListsTheCascadesMissingRateAsRequired(t *testing.T) {
	l := earlierExchangeThenPayment(t)
	_, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.DeleteTransaction{TxID: "ex", SeenVersion: 1}}, Now: fxNow, Actor: "iphone"})
	assertMissing(t, err, rules.MissingItem{Kind: rules.MissingMarketRate, ID: "JPY", Date: "2027-05-03", Required: true})
}

// 補上匯率後組裝成功，匯率寫進那筆連帶交易的輸入：1,000 × 0.2134 = 213。
func TestTheRateSuppliedForACascadeIsWrittenIntoItsInput(t *testing.T) {
	commit, l := fxSend(t, earlierExchangeThenPayment(t), jpyOn("2027-05-03", 21_340_000), rules.DeleteTransaction{TxID: "ex", SeenVersion: 1})
	var row *rules.TransactionRow
	for i := range commit.Rows.Transactions {
		if commit.Rows.Transactions[i].ID == "pay" {
			row = &commit.Rows.Transactions[i]
		}
	}
	if row == nil {
		t.Fatal("送出沒有連帶交易 pay 的交易列")
	}
	if got := inputRate(t, *row); got == nil || *got != 21_340_000 {
		t.Errorf("連帶交易的輸入裡的市場匯率是 %v，要 21340000", got)
	}
	if got := homeOf(t, l, "pay"); got != 213 {
		t.Errorf("付款的台幣金額是 %d，要 213", got)
	}
}

// 必要的匯率回報成「取不到」時，組裝失敗。
func TestARequiredRateReportedUnavailableFailsTheAssembly(t *testing.T) {
	l := earlierExchangeThenPayment(t)
	_, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.DeleteTransaction{TxID: "ex", SeenVersion: 1}}, Now: fxNow, Actor: "iphone",
		Rates: rules.Rates{Unavailable: []rules.RateDay{{Currency: "JPY", Date: "2027-05-03"}}}})
	assertInputError(t, err, rules.CodeMarketRateUnavailable, "")
}

// 可省略的匯率回報成「取不到」時，組裝繼續：需要匯率的交易成為待補算，不需要的交易不是待補算。輸入裡的市場匯率都是 null。
func TestAnOptionalRateReportedUnavailableLeavesOnlyTheTransactionsNeedingItPending(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-05-01", 14500, 50000*yen))
	in := rules.AssembleInput{
		Changes: []rules.Change{payByCard("card", "2027-05-03", "JPY", 1000*yen), payLunch("cash", "2027-05-03", 1000*yen)},
		Now:     fxNow, Actor: "iphone",
		Rates: rules.Rates{Unavailable: []rules.RateDay{{Currency: "JPY", Date: "2027-05-03"}}},
	}
	commit, err := l.Assemble(savedAt(in))
	if err != nil {
		t.Fatal(err)
	}
	l = l.Apply(commit, l.Version()+1)
	for id, want := range map[string]bool{"card": true, "cash": false} {
		if tx, _ := l.Transaction(id); tx.PendingFill != want {
			t.Errorf("%s 的待補算是 %v，要 %v", id, tx.PendingFill, want)
		}
		assertInputRate(t, l, id, 0)
	}
}

// 新交易的可省略項目和幣別、帳戶的項目列在同一輪的清單。
func TestANewTransactionsOptionalRateIsListedWithTheCurrencyAndTheAccount(t *testing.T) {
	_, err := partialLedger(t, "JPY", jpyCash.ID).Assemble(savedAt(rules.AssembleInput{Now: now, Actor: "iphone", Changes: []rules.Change{
		rules.NewTransaction{TxID: "ramen", Entry: fxLunch("2026-11-11", jpyCash.ID, 1200*yen)},
	}}))
	assertMissing(t, err,
		rules.MissingItem{Kind: rules.MissingCurrency, ID: "JPY"},
		rules.MissingItem{Kind: rules.MissingAccount, ID: jpyCash.ID},
		rules.MissingItem{Kind: rules.MissingMarketRate, ID: "JPY", Date: "2026-11-11"},
	)
}

// 重放只用輸入裡的市場匯率：同一天的 2 筆估算各自保留 0.21 和 0.22。
func TestReplayUsesTheMarketRateOfEachInput(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 21_000_000), payByCard("first", "2027-05-01", "JPY", 1000*yen))
	_, l = fxSend(t, l, jpyOn("2027-05-01", 22_000_000), payByCard("second", "2027-05-01", "JPY", 1000*yen))
	r, err := rules.Replay(l.Version(), l.Settings(), l.Transactions())
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]int64{"first": 210, "second": 220} {
		if got := homeOf(t, r, id); got != want {
			t.Errorf("重放後 %s 的台幣金額是 %d，要 %d", id, got, want)
		}
	}
}

// 改了幣別時換掉市場匯率：5/1 依 0.21 估算的日圓刷卡改成美元，用呼叫方帶的 5/1 美元匯率 32.5。
func TestChangingTheCurrencyReplacesTheMarketRate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-05-01", 21_000_000), payByCard("pay", "2027-05-01", "JPY", 1000*yen))
	_, l = fxSend(t, l, market{"USD": {"2027-05-01": 3_250_000_000}},
		rules.EditTransaction{TxID: "pay", Entry: cardLunch("2027-05-01", "USD", 10*100), SeenVersion: 1})
	if got := homeOf(t, l, "pay"); got != 325 {
		t.Errorf("台幣金額是 %d，要 10 × 32.5 = 325", got)
	}
	assertInputRate(t, l, "pay", 3_250_000_000)
}

// 補算的匯率是必要的：回報成「取不到」時，組裝失敗。
func TestAFillWhoseRateIsReportedUnavailableFails(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, payByCard("pay", "2027-07-01", "JPY", 180*yen))
	_, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{rules.FillEstimate{TxID: "pay"}}, Now: fxNow, Actor: "iphone",
		Rates: rules.Rates{Unavailable: []rules.RateDay{{Currency: "JPY", Date: "2027-07-01"}}}})
	assertInputError(t, err, rules.CodeMarketRateUnavailable, "")
}

// 輸入裡沒有市場匯率、已經有金額的交易，改了金額後變成不足額：組裝回「缺少（必要）」，不把它改成 0。
// 5/3 的付款 1,000 日圓依換匯成本算成 290；改成 60,000 日圓後超過原幣餘額 50,000，需要 5/3 的市場匯率。
func TestAnEditThatMakesATransactionShortListsItsMissingRateAsRequired(t *testing.T) {
	l := earlierExchangeThenPayment(t)
	_, err := l.Assemble(rules.AssembleInput{Now: fxNow, Actor: "iphone", Changes: []rules.Change{
		rules.EditTransaction{TxID: "pay", Entry: fxLunch("2027-05-03", jpyCash.ID, 60000*yen), SeenVersion: 1},
	}})
	assertMissing(t, err, rules.MissingItem{Kind: rules.MissingMarketRate, ID: "JPY", Date: "2027-05-03", Required: true})
}
