package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

var (
	localOnly = cliproto.WriteOptions{}
	online    = cliproto.RatedWriteOptions{}
	offline   = cliproto.RatedWriteOptions{RateOptions: cliproto.RateOptions{Offline: true}}
	withSync  = cliproto.RatedWriteOptions{WriteOptions: cliproto.WriteOptions{Sync: true}}
)

func atVersion(v int64) cliproto.RatedWriteOptions {
	return cliproto.RatedWriteOptions{WriteOptions: cliproto.WriteOptions{ExpectedVersion: &v}}
}

func must[T any](t *testing.T) func(cliproto.Result[T], error) T {
	return func(res cliproto.Result[T], err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if res.Outcome != cliproto.OutcomeOK {
			t.Fatalf("outcome = %s，錯誤 = %+v", res.Outcome, res.Error)
		}
		return res.Data
	}
}

func dollars(n int64) *int64 { return new(n * rules.AmountScale) }

type crudFixture struct {
	*writeHarness
	*cliproto.Client
	ctx   context.Context
	fetch *fakeFetcher
}

func newCRUD(t *testing.T) *crudFixture {
	t.Helper()
	h := newWriteHarness(t)
	f := &crudFixture{writeHarness: h, Client: h.client(t), ctx: context.Background(), fetch: &fakeFetcher{rates: map[rules.RateDay]rules.Rate{
		spendDay: 0.21, countDay: 0.22, {Currency: "JPY", Date: "2026-11-06"}: 0.25,
	}}}
	h.rates = f.fetch
	h.commit(t, "test",
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "bank", Name: "銀行", Kind: rules.AccountBank, Currency: "TWD", Icon: "landmark", SortOrder: 1}},
		saveCash(),
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "yen", Name: "日圓", Kind: rules.AccountBank, Currency: "JPY", Icon: "landmark", SortOrder: 3}},
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "stock", Name: "證券", Kind: rules.AccountInvestment, Currency: "TWD", Icon: "trending-up", SettlementAccountID: "bank", SortOrder: 4}},
		rules.NewTransaction{TxID: rules.OpeningTxID("stock"), CreatedAt: h.now, Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "stock", Amount: 1000 * rules.AmountScale}},
		rules.SaveMerchant{Merchant: rules.Merchant{ID: "bic", Name: "BicCamera"}},
		rules.SaveTag{Tag: rules.Tag{ID: "trip", Name: "旅行"}},
	)
	return f
}

func (f *crudFixture) version(t *testing.T) int64 {
	t.Helper()
	v, _ := f.ledgerState(t)
	return v
}

func (f *crudFixture) wantUnchanged(t *testing.T, version int64) {
	t.Helper()
	if got := f.version(t); got != version {
		t.Errorf("ledger_version = %d，要維持 %d", got, version)
	}
}

func lunch() cliproto.TxInput {
	return cliproto.TxInput{Kind: cliproto.TxKindExpense, Date: "2026-11-05", Item: "拉麵", SubcategoryID: "lunch", AccountID: "cash", AmountMilli: dollars(180)}
}

func yenOnCard() cliproto.TxInput {
	return cliproto.TxInput{Kind: cliproto.TxKindExpense, Date: "2026-11-05", Item: "相機", SubcategoryID: "electronics", AccountID: "bank",
		PaymentMethod: "card", Currency: new("JPY"), AmountMilli: dollars(1000)}
}

func TestTxAddWritesEveryKind(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	for _, tc := range []struct {
		name    string
		in      cliproto.TxInput
		kind    string
		delta   int64
		toDelta int64
		subcat  int64
	}{
		{"支出", lunch(), "expense", -180, 0, 180},
		{"收入", cliproto.TxInput{Kind: "income", Date: "2026-11-05", SubcategoryID: "salary", AccountID: "bank", AmountMilli: dollars(300)}, "income", 300, 0, 300},
		{"轉帳", cliproto.TxInput{Kind: "transfer", Date: "2026-11-05", AccountID: "bank", ToAccountID: "cash", AmountMilli: dollars(50)}, "transfer", -50, 50, 0},
		{"兌換", cliproto.TxInput{Kind: "exchange", Date: "2026-11-05", AccountID: "bank", ToAccountID: "yen", AmountMilli: dollars(220), ToAmountMilli: dollars(1000)}, "transfer", -220, 1000, 10},
		{"買進", cliproto.TxInput{Kind: "transfer", Date: "2026-11-05", AccountID: "bank", ToAccountID: "stock", AmountMilli: dollars(40)}, "transfer", -40, 40, 0},
		{"賣出", cliproto.TxInput{Kind: "investment_sale", Date: "2026-11-06", AccountID: "stock", ToAccountID: "bank", AmountMilli: dollars(100), ToAmountMilli: dollars(130)}, "transfer", -100, 130, 30},
		{"外幣帳戶支出", cliproto.TxInput{Kind: "expense", Date: "2026-11-05", SubcategoryID: "lunch", AccountID: "yen", AmountMilli: dollars(1000)}, "expense", -1000, 0, 210},
		{"電子支付付外幣", cliproto.TxInput{Kind: "expense", Date: "2026-11-05", SubcategoryID: "lunch", AccountID: "bank", PaymentMethod: "epay", Currency: new("JPY"),
			AmountMilli: dollars(1000), HomeAmountMilli: dollars(215)}, "expense", -215, 0, 215},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := f.version(t)
			data := must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: tc.in}, online))
			tx := data.Transaction
			if data.LedgerVersion != before+1 || data.IdempotentReplay || tx == nil || tx.ID != data.ID || len(data.ID) != 36 || !slices.Equal(data.ChangedTransactionIDs, []string{data.ID}) {
				t.Fatalf("= %+v", data)
			}
			toDelta := int64(0)
			if tx.ToAccountDeltaMilli != nil {
				toDelta = *tx.ToAccountDeltaMilli
			}
			if tx.Kind != tc.kind || tx.AccountDeltaMilli != tc.delta*1000 || toDelta != tc.toDelta*1000 || tx.SubcatAmountMilli != tc.subcat*1000 {
				t.Errorf("= %+v", tx)
			}
			got := must[cliproto.TxGetResult](t)(f.TxGet(f.ctx, cliproto.TxGetRequest{ID: data.ID}))
			if !reflect.DeepEqual(got.Transaction, tx) || got.LedgerVersion != data.LedgerVersion {
				t.Errorf("tx get = %+v", got)
			}
		})
	}
	f.wantNoCloudRequests(t)
	_, err := f.TxGet(f.ctx, cliproto.TxGetRequest{ID: "沒有"})
	f.wantCommandError(t, err, cliproto.CodeNotFound, 1)
}

func TestTxAddRejectsFieldsThatDoNotFitTheKind(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	before := f.version(t)
	with := func(in cliproto.TxInput, change func(*cliproto.TxInput)) cliproto.TxInput {
		change(&in)
		return in
	}
	transfer := cliproto.TxInput{Kind: "transfer", Date: "2026-11-05", AccountID: "bank", ToAccountID: "cash", AmountMilli: dollars(1)}
	sale := cliproto.TxInput{Kind: "transfer", Date: "2026-11-05", AccountID: "stock", ToAccountID: "bank", AmountMilli: dollars(1)}
	for name, tc := range map[string]struct {
		in   cliproto.TxInput
		code cliproto.Code
	}{
		"沒有種類":    {with(lunch(), func(in *cliproto.TxInput) { in.Kind = "" }), cliproto.CodeUsage},
		"盤點種類":    {with(lunch(), func(in *cliproto.TxInput) { in.Kind = "cash_count" }), cliproto.CodeUsage},
		"沒有金額":    {with(lunch(), func(in *cliproto.TxInput) { in.AmountMilli = nil }), cliproto.CodeUsage},
		"支出帶轉入帳戶": {with(lunch(), func(in *cliproto.TxInput) { in.ToAccountID = "bank" }), cliproto.CodeUsage},
		"收入帶付款方式": {cliproto.TxInput{Kind: "income", Date: "2026-11-05", SubcategoryID: "salary", AccountID: "bank", AmountMilli: dollars(1), PaymentMethod: "card"}, cliproto.CodeUsage},
		"轉帳帶子類別":  {with(transfer, func(in *cliproto.TxInput) { in.SubcategoryID = "lunch" }), cliproto.CodeUsage},
		"轉帳帶幣別":   {with(transfer, func(in *cliproto.TxInput) { in.Currency = new("TWD") }), cliproto.CodeUsage},
		"兌換沒有換到":  {with(transfer, func(in *cliproto.TxInput) { in.Kind = "exchange" }), cliproto.CodeUsage},
		"同幣別兌換":   {with(transfer, func(in *cliproto.TxInput) { in.Kind, in.ToAmountMilli = "exchange", dollars(1) }), cliproto.CodeUsage},
		"不是賣出":    {with(transfer, func(in *cliproto.TxInput) { in.Kind, in.ToAmountMilli = "investment_sale", dollars(1) }), cliproto.CodeUsage},
		"賣出沒有實收":  {sale, cliproto.CodeUsage},
		"賣出超過成本":  {with(sale, func(in *cliproto.TxInput) { in.AmountMilli, in.ToAmountMilli = dollars(5000), dollars(1) }), cliproto.CodeInvalidSaleCost},
		"壞日期":     {with(lunch(), func(in *cliproto.TxInput) { in.Date = "2026/11/05" }), cliproto.CodeInvalidDate},
		"沒有這個帳戶":  {with(lunch(), func(in *cliproto.TxInput) { in.AccountID = "nope" }), cliproto.CodeInvalidPaymentAccount},
		"沒有這個標籤":  {with(lunch(), func(in *cliproto.TxInput) { in.TagIDs = []string{"nope"} }), cliproto.CodeInvalidTag},
	} {
		_, err := f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: tc.in}, online)
		var cmdErr *cliproto.Error
		if !errors.As(err, &cmdErr) || cmdErr.Code != tc.code || cmdErr.ExitCode() != 2 {
			t.Errorf("%s：得到 %v，要 %s", name, err, tc.code)
		}
	}
	_, err := f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: transfer, SettledHomeAmountMilli: dollars(1)}, online)
	f.wantCommandError(t, err, cliproto.CodeUsage, 2)
	_, err = f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: lunch(), SettledHomeAmountMilli: dollars(1)}, online)
	f.wantCommandError(t, err, cliproto.CodeInvalidHomeAmount, 2)
	f.stdin = strings.NewReader(`{"kind":"expense","date":"2026-11-05","subcategory_id":"lunch","account_id":"cash","amount_milli":1000,"acount_id":"x"}`)
	if code, out, _ := f.run("tx", "add", "--env", "test", "--json", "--input", "-"); code != 2 || !strings.Contains(out, "acount_id") || !strings.Contains(out, "USAGE_ERROR") {
		t.Errorf("拼錯欄位 = %d %s", code, out)
	}
	f.wantUnchanged(t, before)
}

func TestTxAddWithACallerIDIsIdempotent(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	first := lunch()
	first.Note, first.TagIDs = "和同事", []string{"trip"}
	original := must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, cliproto.TxAddRequest{ID: new("send-1"), TxInput: first}, atVersion(1)))
	if original.ID != "send-1" || original.IdempotentReplay || original.LedgerVersion != 2 {
		t.Fatalf("第 1 次 = %+v", original)
	}

	same := first
	same.Item, same.Note, same.Currency, same.PaymentMethod, same.TagIDs = " 拉麵 ", "和同事 ", new("TWD"), "cash", []string{"trip", "trip"}
	for name, opts := range map[string]cliproto.RatedWriteOptions{"一般": online, "帶第 1 次的舊版本": atVersion(1)} {
		for _, in := range []cliproto.TxInput{first, same} {
			data := must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, cliproto.TxAddRequest{ID: new("send-1"), TxInput: in}, opts))
			if !data.IdempotentReplay || data.LedgerVersion != 2 || len(data.ChangedTransactionIDs) != 0 || !reflect.DeepEqual(data.Transaction, original.Transaction) {
				t.Errorf("%s重送 = %+v", name, data)
			}
		}
	}
	f.wantUnchanged(t, 2)

	for name, change := range map[string]func(*cliproto.TxInput){
		"金額": func(in *cliproto.TxInput) { in.AmountMilli = dollars(181) },
		"日期": func(in *cliproto.TxInput) { in.Date = "2026-11-06" },
		"標籤": func(in *cliproto.TxInput) { in.TagIDs = nil },
		"種類": func(in *cliproto.TxInput) { in.Kind, in.SubcategoryID = "income", "salary" },
		"轉帳": func(in *cliproto.TxInput) {
			*in = cliproto.TxInput{Kind: "transfer", Date: in.Date, AccountID: "cash", ToAccountID: "bank", AmountMilli: in.AmountMilli}
		},
	} {
		in := first
		change(&in)
		_, err := f.TxAdd(f.ctx, cliproto.TxAddRequest{ID: new("send-1"), TxInput: in}, online)
		f.wantCommandError(t, err, cliproto.CodeVersionConflict, 1)
		if !strings.Contains(err.Error(), "已存在且內容不同") {
			t.Errorf("%s不同的錯誤 = %v", name, err)
		}
	}
	f.wantUnchanged(t, 2)

	must[cliproto.TxDeleteResult](t)(f.TxDelete(f.ctx, cliproto.TxDeleteRequest{ID: "send-1"}, online))
	_, err := f.TxAdd(f.ctx, cliproto.TxAddRequest{ID: new("send-1"), TxInput: first}, online)
	f.wantCommandError(t, err, cliproto.CodeVersionConflict, 1)
	f.wantUnchanged(t, 3)

	for _, id := range []string{"", " ", " a", "a b", "a\n", "opening-balance-cash", strings.Repeat("a", 129)} {
		_, err := f.TxAdd(f.ctx, cliproto.TxAddRequest{ID: &id, TxInput: lunch()}, online)
		f.wantCommandError(t, err, cliproto.CodeUsage, 2)
	}
}

func TestIdempotentReplayComparesWhatTheLedgerStored(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	send := func(t *testing.T, req cliproto.TxAddRequest, opts cliproto.RatedWriteOptions) cliproto.TxWriteResult {
		t.Helper()
		return must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, req, opts))
	}
	add := func(t *testing.T, id string, in cliproto.TxInput, opts cliproto.RatedWriteOptions) cliproto.TxWriteResult {
		t.Helper()
		return send(t, cliproto.TxAddRequest{ID: &id, TxInput: in}, opts)
	}
	sale := cliproto.TxInput{Kind: "investment_sale", Date: "2026-11-06", AccountID: "stock", ToAccountID: "bank", AmountMilli: dollars(900), ToAmountMilli: dollars(950)}
	nameless := lunch()
	nameless.Item = ""
	for name, req := range map[string]cliproto.TxAddRequest{
		"sale": {TxInput: sale}, "settled": {TxInput: yenOnCard(), SettledHomeAmountMilli: dollars(212)}, "nameless": {TxInput: nameless}, "estimate": {TxInput: yenOnCard()},
		"exchange": {TxInput: cliproto.TxInput{Kind: "exchange", Date: "2026-11-05", AccountID: "bank", ToAccountID: "yen", AmountMilli: dollars(220), ToAmountMilli: dollars(1000)}},
	} {
		req.ID = &name
		send(t, req, online)
		version, asked := f.version(t), len(f.fetch.asked)
		if data := send(t, req, online); !data.IdempotentReplay || data.LedgerVersion != version || len(f.fetch.asked) != asked {
			t.Errorf("%s 重送 = %+v", name, data)
		}
	}
	_, err := f.TxAdd(f.ctx, cliproto.TxAddRequest{ID: new("settled"), TxInput: yenOnCard()}, online)
	f.wantCommandError(t, err, cliproto.CodeVersionConflict, 1)

	offlineTx := yenOnCard()
	offlineTx.Date = "2026-11-07"
	add(t, "pending", offlineTx, offline)
	if data := add(t, "pending", offlineTx, online); !data.IdempotentReplay || !data.Transaction.PendingFill {
		t.Errorf("待補算的重送 = %+v", data)
	}

	count := cliproto.CashCountAddRequest{ID: new("count-1"), AccountID: "cash", Date: "2026-11-08", ActualAmountMilli: dollars(10)}
	must[cliproto.TxWriteResult](t)(f.CashCountAdd(f.ctx, count, online))
	add(t, "earlier", lunch(), online)
	if data := must[cliproto.TxWriteResult](t)(f.CashCountAdd(f.ctx, count, online)); !data.IdempotentReplay {
		t.Errorf("差額重算後盤點的重送 = %+v", data)
	}
	count.ActualAmountMilli = dollars(11)
	_, err = f.CashCountAdd(f.ctx, count, online)
	f.wantCommandError(t, err, cliproto.CodeVersionConflict, 1)

	must[cliproto.AccountWriteResult](t)(f.AccountArchive(f.ctx, cliproto.AccountArchiveRequest{ID: "cash"}, localOnly))
	if data := add(t, "nameless", nameless, online); !data.IdempotentReplay {
		t.Errorf("帳戶封存後的重送 = %+v", data)
	}
}

func TestIdempotentReplayChecksTheExplicitRate(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	rated := func(rate float64, date string) cliproto.RatedWriteOptions {
		opts := offline
		opts.Rates = []cliproto.RateOverride{{RateQuery: cliproto.RateQuery{Currency: "JPY", Date: date}, Rate: rate}}
		return opts
	}
	f.commit(t, "test", rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "suica", Name: "Suica", Kind: rules.AccountICCard, Currency: "JPY", Icon: "wallet", SortOrder: 9}})
	for name, tc := range map[string]struct {
		in    cliproto.TxInput
		first cliproto.RatedWriteOptions
		again cliproto.RatedWriteOptions
		fresh bool
	}{
		"same":         {yenOnCard(), rated(0.3, "2026-11-05"), rated(0.3, "2026-11-05"), true},
		"different":    {yenOnCard(), rated(0.3, "2026-11-05"), rated(0.31, "2026-11-05"), false},
		"pending":      {yenOnCard(), offline, rated(0.3, "2026-11-05"), false},
		"pending-none": {yenOnCard(), offline, offline, true},
		"other-day":    {yenOnCard(), offline, rated(0.3, "2026-11-06"), true},
		"exchange": {cliproto.TxInput{Kind: "exchange", Date: "2026-11-05", AccountID: "bank", ToAccountID: "yen", AmountMilli: dollars(220), ToAmountMilli: dollars(1000)},
			rated(0.3, "2026-11-05"), rated(0.31, "2026-11-05"), false},
		"moved": {cliproto.TxInput{Kind: "transfer", Date: "2026-11-05", AccountID: "yen", ToAccountID: "suica", AmountMilli: dollars(10)}, offline, rated(0.3, "2026-11-05"), true},
		"home":  {lunch(), offline, rated(0.3, "2026-11-05"), true},
	} {
		req := cliproto.TxAddRequest{ID: &name, TxInput: tc.in}
		must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, req, tc.first))
		before := f.version(t)
		if tc.fresh {
			if data := must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, req, tc.again)); !data.IdempotentReplay {
				t.Errorf("%s = %+v", name, data)
			}
		} else {
			_, err := f.TxAdd(f.ctx, req, tc.again)
			f.wantCommandError(t, err, cliproto.CodeVersionConflict, 1)
			_, err = f.BatchApply(f.ctx, cliproto.BatchApplyRequest{Operations: []cliproto.Operation{req}}, tc.again)
			f.wantCommandError(t, err, cliproto.CodeVersionConflict, 1)
		}
		f.wantUnchanged(t, before)
	}
}

func TestUnsupportedCurrenciesAreRejectedBeforeAnyRateLookup(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	before := f.version(t)
	for _, currency := range []string{"JPYY", "", " ", "jpy", " JPY"} {
		for name, opts := range map[string]cliproto.RatedWriteOptions{"連網": online, "離線": offline} {
			expense := yenOnCard()
			expense.Currency = &currency
			income := cliproto.TxInput{Kind: "income", Date: "2026-11-05", SubcategoryID: "salary", AccountID: "bank", AmountMilli: dollars(1), Currency: &currency}
			transfer := cliproto.TxInput{Kind: "transfer", Date: "2026-11-05", AccountID: "bank", ToAccountID: "cash", AmountMilli: dollars(1), Currency: &currency}
			exchange, sale := transfer, transfer
			exchange.Kind, exchange.ToAccountID, exchange.ToAmountMilli = "exchange", "yen", dollars(1)
			sale.Kind, sale.AccountID, sale.ToAccountID, sale.ToAmountMilli = "investment_sale", "stock", "bank", dollars(1)
			recurringIncome := subscription(currency)
			recurringIncome.Kind, recurringIncome.SubcategoryID = new("income"), new("salary")
			for _, op := range []cliproto.Operation{
				cliproto.TxAddRequest{TxInput: expense}, cliproto.TxAddRequest{TxInput: income}, cliproto.TxEditRequest{ID: "x", TxInput: expense},
				cliproto.TxAddRequest{TxInput: transfer}, cliproto.TxAddRequest{TxInput: exchange}, cliproto.TxAddRequest{TxInput: sale}, cliproto.TxEditRequest{ID: "x", TxInput: transfer},
				cliproto.RecurringAddRequest{RecurringInput: subscription(currency), BackfillPast: true}, cliproto.RecurringAddRequest{RecurringInput: recurringIncome},
				cliproto.RecurringEditRequest{ID: "x", RecurringInput: cliproto.RecurringInput{Currency: &currency}},
			} {
				_, err := f.BatchApply(f.ctx, cliproto.BatchApplyRequest{Operations: []cliproto.Operation{op}}, opts)
				if code := codeOf(err); code != cliproto.CodeUnsupportedCurrency {
					t.Errorf("%s %s 幣別 %q = %v", name, op.Operation(), currency, err)
				}
			}
			_, err := f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: expense}, opts)
			f.wantCommandError(t, err, cliproto.CodeUnsupportedCurrency, 2)
			_, err = f.RecurringAdd(f.ctx, cliproto.RecurringAddRequest{RecurringInput: subscription(currency)}, opts)
			f.wantCommandError(t, err, cliproto.CodeUnsupportedCurrency, 2)
		}
	}
	f.wantUnchanged(t, before)
	if txs := must[cliproto.TxListResult](t)(f.TxList(f.ctx, cliproto.TxListRequest{})).Transactions; len(txs) != 0 || len(f.fetch.asked) != 0 {
		t.Errorf("留下 %d 筆交易，查詢了 %v", len(txs), f.fetch.asked)
	}

	onYen := lunch()
	onYen.AccountID = "yen"
	if tx := must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: onYen}, online)).Transaction; tx.OrigCurrency != "JPY" {
		t.Errorf("省略幣別 = %+v", tx)
	}
	fee := subscription("")
	fee.Currency, fee.AccountID = nil, new("yen")
	if r := must[cliproto.RecurringWriteResult](t)(f.RecurringAdd(f.ctx, cliproto.RecurringAddRequest{RecurringInput: fee}, online)).Recurring; r.Currency != "JPY" {
		t.Errorf("定期交易省略幣別 = %+v", r)
	}
}

func codeOf(err error) cliproto.Code {
	var cmdErr *cliproto.Error
	if errors.As(err, &cmdErr) {
		return cmdErr.Code
	}
	return ""
}

func TestATransactionIDNeverCollidesWithTheAssumedCost(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	sale := cliproto.TxInput{Kind: "investment_sale", Date: "2026-11-06", AccountID: "stock", ToAccountID: "bank", AmountMilli: dollars(100), ToAmountMilli: dollars(130)}
	for _, in := range []cliproto.TxInput{lunch(), sale} {
		id := "assumed-cost-stock"
		if in.Kind == sale.Kind {
			id = "assumed-cost-fund"
			f.commit(t, "test", rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "fund", Name: "基金", Kind: rules.AccountInvestment, Currency: "TWD", Icon: "trending-up", SettlementAccountID: "bank", SortOrder: 9}})
		}
		req := cliproto.TxAddRequest{ID: &id, TxInput: in}
		must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, req, online))
		if data := must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, req, online)); !data.IdempotentReplay {
			t.Errorf("重送 = %+v", data)
		}
		in.Note = "改過"
		if tx := must[cliproto.TxWriteResult](t)(f.TxEdit(f.ctx, cliproto.TxEditRequest{ID: id, TxInput: in}, online)).Transaction; *tx.Note != "改過" || tx.OrigAmountMilli != *in.AmountMilli {
			t.Errorf("修改 = %+v", tx)
		}
		must[cliproto.TxDeleteResult](t)(f.TxDelete(f.ctx, cliproto.TxDeleteRequest{ID: id}, online))
	}
	before := f.version(t)
	_, err := f.TxAdd(f.ctx, cliproto.TxAddRequest{ID: new("\x00assumed-cost-stock"), TxInput: lunch()}, online)
	f.wantCommandError(t, err, cliproto.CodeUsage, 2)
	f.wantUnchanged(t, before)
}

func TestArchivedItemsAreKeptOnlyInTheirOwnField(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	f.commit(t, "test",
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "lunch", Name: "舊現金", Kind: rules.AccountCash, Currency: "TWD", Icon: "wallet", SortOrder: 8, Archived: true}},
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "old", Name: "舊銀行", Kind: rules.AccountBank, Currency: "TWD", Icon: "landmark", SortOrder: 9}},
		rules.SaveSubcategory{Subcategory: rules.Subcategory{ID: "cash", CategoryID: "food", Kind: rules.KindExpense, Name: "舊類別", Icon: "cookie", Swatch: 1, SortOrder: 9, Archived: true}},
	)
	add := func(in cliproto.TxInput) string {
		t.Helper()
		return must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: in}, online)).ID
	}
	spent := add(lunch())
	onOld := lunch()
	onOld.AccountID = "old"
	oldSpent := add(onOld)
	moved := cliproto.TxInput{Kind: "transfer", Date: "2026-11-05", AccountID: "old", ToAccountID: "cash", AmountMilli: dollars(5)}
	oldMoved := add(moved)
	fee := subscription("TWD")
	fee.SubcategoryID, fee.AccountID = new("lunch"), new("cash")
	must[cliproto.RecurringWriteResult](t)(f.RecurringAdd(f.ctx, cliproto.RecurringAddRequest{ID: new("fee"), RecurringInput: fee}, online))
	must[cliproto.RecurringWriteResult](t)(f.RecurringStop(f.ctx, cliproto.RecurringStopRequest{ID: "fee"}, localOnly))
	must[cliproto.AccountWriteResult](t)(f.AccountArchive(f.ctx, cliproto.AccountArchiveRequest{ID: "old"}, localOnly))

	before := f.version(t)
	toWallet, toOldSubcategory := lunch(), lunch()
	toWallet.AccountID, toOldSubcategory.SubcategoryID = "lunch", "cash"
	for _, tc := range []struct {
		op   cliproto.Operation
		code cliproto.Code
	}{
		{cliproto.TxEditRequest{ID: spent, TxInput: toWallet}, cliproto.CodeInvalidPaymentAccount},
		{cliproto.TxEditRequest{ID: spent, TxInput: toOldSubcategory}, cliproto.CodeInvalidSubcategory},
		{cliproto.TxAddRequest{TxInput: toWallet}, cliproto.CodeInvalidPaymentAccount},
		{cliproto.RecurringEditRequest{ID: "fee", RecurringInput: cliproto.RecurringInput{AccountID: new("lunch")}}, cliproto.CodeArchivedAccount},
		{cliproto.RecurringEditRequest{ID: "fee", RecurringInput: cliproto.RecurringInput{SubcategoryID: new("cash")}}, cliproto.CodeInvalidSubcategory},
		{cliproto.RecurringEditRequest{ID: "fee", RecurringInput: cliproto.RecurringInput{Kind: new("transfer"), ToAccountID: new("lunch")}}, cliproto.CodeArchivedAccount},
	} {
		_, err := f.BatchApply(f.ctx, cliproto.BatchApplyRequest{Operations: []cliproto.Operation{tc.op}}, online)
		f.wantCommandError(t, err, tc.code, 2)
	}
	f.wantUnchanged(t, before)

	onOld.Note, moved.Note = "補備註", "補備註"
	for id, in := range map[string]cliproto.TxInput{oldSpent: onOld, oldMoved: moved} {
		if tx := must[cliproto.TxWriteResult](t)(f.TxEdit(f.ctx, cliproto.TxEditRequest{ID: id, TxInput: in}, online)).Transaction; *tx.Note != "補備註" || tx.Account.ID != "old" {
			t.Errorf("保留原本的封存帳戶 = %+v", tx)
		}
	}
	must[cliproto.AccountWriteResult](t)(f.AccountArchive(f.ctx, cliproto.AccountArchiveRequest{ID: "cash"}, localOnly))
	if r := must[cliproto.RecurringWriteResult](t)(f.RecurringEdit(f.ctx, cliproto.RecurringEditRequest{ID: "fee", RecurringInput: cliproto.RecurringInput{Item: new("午餐費")}}, localOnly)).Recurring; r.AccountID != "cash" || r.Item != "午餐費" {
		t.Errorf("定期交易保留原本的封存帳戶 = %+v", r)
	}
}

func TestSystemSubcategoriesCannotBeChosen(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	id := must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: lunch()}, online)).ID
	must[cliproto.RecurringWriteResult](t)(f.RecurringAdd(f.ctx, cliproto.RecurringAddRequest{ID: new("fee"), RecurringInput: subscription("TWD")}, online))
	before := f.version(t)
	gain := cliproto.TxInput{Kind: "income", Date: "2026-11-05", SubcategoryID: rules.InvestGainLossID, AccountID: "bank", AmountMilli: dollars(1)}
	for _, system := range []string{rules.FxGainLossID, rules.UnrecordedExpenseID} {
		in, fee := lunch(), subscription("TWD")
		in.SubcategoryID, fee.SubcategoryID = system, &system
		for _, op := range []cliproto.Operation{
			cliproto.TxAddRequest{TxInput: in}, cliproto.TxAddRequest{TxInput: gain}, cliproto.TxEditRequest{ID: id, TxInput: in},
			cliproto.RecurringAddRequest{RecurringInput: fee}, cliproto.RecurringEditRequest{ID: "fee", RecurringInput: cliproto.RecurringInput{SubcategoryID: &system}},
		} {
			_, err := f.BatchApply(f.ctx, cliproto.BatchApplyRequest{Operations: []cliproto.Operation{op}}, online)
			f.wantCommandError(t, err, cliproto.CodeSystemSubcategory, 2)
		}
	}
	f.wantUnchanged(t, before)
}

func TestTxAddResolvesForeignRates(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	add := func(opts cliproto.RatedWriteOptions) cliproto.Transaction {
		t.Helper()
		return *must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: yenOnCard()}, opts)).Transaction
	}
	if tx := add(online); tx.MarketRate == nil || *tx.MarketRate != 0.21 || !tx.IsEstimate || tx.PendingFill || tx.SubcatAmountMilli != 210000 {
		t.Errorf("連網 = %+v", tx)
	}
	asked := len(f.fetch.asked)
	if tx := add(offline); tx.MarketRate != nil || !tx.PendingFill || !tx.IsEstimate || tx.SubcatAmountMilli != 0 {
		t.Errorf("離線 = %+v", tx)
	}
	manual := offline
	manual.Rates = []cliproto.RateOverride{{RateQuery: cliproto.RateQuery{Currency: "JPY", Date: "2026-11-05"}, Rate: 0.3}}
	if tx := add(manual); tx.PendingFill || *tx.MarketRate != 0.3 || tx.SubcatAmountMilli != 300000 {
		t.Errorf("指定匯率 = %+v", tx)
	}
	if len(f.fetch.asked) != asked {
		t.Errorf("離線時仍查詢 %v", f.fetch.asked[asked:])
	}
}

func TestTxEditSettlesAndUnsettlesAnEstimate(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	id := must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: yenOnCard()}, online)).ID
	data := must[cliproto.TxWriteResult](t)(f.TxEdit(f.ctx, cliproto.TxEditRequest{ID: id, TxInput: yenOnCard(), SettledHomeAmountMilli: cliproto.SetInt64(213000)}, online))
	if tx := data.Transaction; tx.IsEstimate || tx.SubcatAmountMilli != 213000 || tx.OrigCurrency != "JPY" || tx.OrigAmountMilli != 1000000 || *tx.MarketRate != 0.21 {
		t.Errorf("核銷 = %+v", tx)
	}
	data = must[cliproto.TxWriteResult](t)(f.TxEdit(f.ctx, cliproto.TxEditRequest{ID: id, TxInput: yenOnCard(), SettledHomeAmountMilli: cliproto.ClearInt64()}, offline))
	if tx := data.Transaction; !tx.IsEstimate || tx.PendingFill || tx.SubcatAmountMilli != 210000 {
		t.Errorf("清掉核銷 = %+v", tx)
	}

	before := f.version(t)
	_, err := f.TxEdit(f.ctx, cliproto.TxEditRequest{ID: "nope", TxInput: lunch()}, online)
	f.wantCommandError(t, err, cliproto.CodeNotFound, 1)
	_, err = f.TxEdit(f.ctx, cliproto.TxEditRequest{ID: id, TxInput: cliproto.TxInput{Kind: "transfer", Date: "2026-11-05", AccountID: "bank", ToAccountID: "cash", AmountMilli: dollars(1)}}, online)
	f.wantCommandError(t, err, cliproto.CodeKindChanged, 2)
	_, err = f.TxEdit(f.ctx, cliproto.TxEditRequest{ID: id, TxInput: lunch()}, atVersion(before-1))
	f.wantCommandError(t, err, cliproto.CodeVersionConflict, 1)
	f.stdin = strings.NewReader(`{"id":"b","kind":"expense","date":"2026-11-05","subcategory_id":"lunch","account_id":"cash","amount_milli":1000}`)
	if code, out, _ := f.run("tx", "edit", "--env", "test", "--json", "--id", "a", "--input", "-"); code != 2 {
		t.Errorf("兩個不同的 id = %d %s", code, out)
	}
	f.wantUnchanged(t, before)
}

func TestTxEditKeepsTheSettledAmountUntilTheChargeChanges(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	expense := yenOnCard()
	expense.Date = "2026-11-06"
	income := cliproto.TxInput{Kind: "income", Date: "2026-11-06", Item: "稿費", SubcategoryID: "salary", AccountID: "bank", Currency: new("JPY"), AmountMilli: dollars(1000)}
	f.commit(t, "test", rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "post", Name: "郵局", Kind: rules.AccountBank, Currency: "TWD", Icon: "landmark", SortOrder: 9}})
	type want struct {
		estimate bool
		home     int64
	}
	kept, estimated := want{false, 213000}, want{true, 250000}
	type change struct {
		edit    func(*cliproto.TxInput)
		settled cliproto.OptionalInt64
		want    want
	}
	both := map[string]change{
		"改備註":     {func(in *cliproto.TxInput) { in.Note = "已對帳" }, cliproto.OptionalInt64{}, kept},
		"改子類別和標籤": {func(in *cliproto.TxInput) { in.TagIDs = []string{"trip"} }, cliproto.OptionalInt64{}, kept},
		"改金額":     {func(in *cliproto.TxInput) { in.AmountMilli = dollars(2000) }, cliproto.OptionalInt64{}, want{true, 500000}},
		"改日期":     {func(in *cliproto.TxInput) { in.Date = "2026-11-05" }, cliproto.OptionalInt64{}, want{true, 210000}},
		"改幣別":     {func(in *cliproto.TxInput) { in.Currency = new("USD") }, cliproto.OptionalInt64{}, want{true, 32000000}},
		"省略幣別":    {func(in *cliproto.TxInput) { in.Currency = nil }, cliproto.OptionalInt64{}, want{false, 1000000}},
		"改付款帳戶":   {func(in *cliproto.TxInput) { in.AccountID = "post" }, cliproto.OptionalInt64{}, estimated},
		"明確清除":    {func(*cliproto.TxInput) {}, cliproto.ClearInt64(), estimated},
		"改成別的金額":  {func(*cliproto.TxInput) {}, cliproto.SetInt64(230000), want{false, 230000}},
		"改成 0 元":  {func(*cliproto.TxInput) {}, cliproto.SetInt64(0), want{false, 0}},
		"改日期並核銷":  {func(in *cliproto.TxInput) { in.Date = "2026-11-05" }, cliproto.SetInt64(5), want{false, 5}},
	}
	onlyExpense := map[string]change{
		"刷卡改匯款": {func(in *cliproto.TxInput) { in.PaymentMethod = "remit" }, cliproto.OptionalInt64{}, kept},
		"改電子支付": {func(in *cliproto.TxInput) { in.PaymentMethod, in.HomeAmountMilli = "epay", dollars(219) }, cliproto.OptionalInt64{}, want{false, 219000}},
	}
	f.fetch.rates[rules.RateDay{Currency: "USD", Date: "2026-11-06"}] = 32
	check := func(name string, in cliproto.TxInput, tc change) {
		t.Run(in.Kind+" "+name, func(t *testing.T) {
			id := must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: in, SettledHomeAmountMilli: dollars(213)}, online)).ID
			tc.edit(&in)
			batch := cliproto.BatchApplyRequest{Operations: []cliproto.Operation{cliproto.TxEditRequest{ID: id, TxInput: in, SettledHomeAmountMilli: tc.settled}}}
			must[cliproto.BatchApplyResult](t)(f.BatchApply(f.ctx, batch, online))
			tx := must[cliproto.TxGetResult](t)(f.TxGet(f.ctx, cliproto.TxGetRequest{ID: id})).Transaction
			if got := (want{tx.IsEstimate, tx.SubcatAmountMilli}); got != tc.want || tx.PendingFill {
				t.Errorf("= %+v，要 %+v（%+v）", got, tc.want, tx)
			}
		})
	}
	for name, tc := range both {
		check(name, expense, tc)
		check(name, income, tc)
	}
	for name, tc := range onlyExpense {
		check(name, expense, tc)
	}

	for _, in := range []cliproto.TxInput{expense, income} {
		t.Run(in.Kind+" 沒有市場匯率也保留", func(t *testing.T) {
			id := must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: in, SettledHomeAmountMilli: dollars(213)}, offline)).ID
			asked := len(f.fetch.asked)
			in.Note = "已對帳"
			tx := must[cliproto.TxWriteResult](t)(f.TxEdit(f.ctx, cliproto.TxEditRequest{ID: id, TxInput: in}, online)).Transaction
			if tx.MarketRate != nil || tx.IsEstimate || tx.PendingFill || tx.SubcatAmountMilli != 213000 || *tx.Note != "已對帳" || len(f.fetch.asked) != asked {
				t.Errorf("= %+v", tx)
			}
			fields := fmt.Sprintf(`"kind":%q,"date":%q,"subcategory_id":%q,"account_id":"bank","currency":"JPY","amount_milli":1000000`, in.Kind, in.Date, in.SubcategoryID)
			f.stdin = strings.NewReader(`{` + fields + `}`)
			f.mustRun(t, "tx", "edit", "--id", id, "--input", "-", "--offline")
			if tx = must[cliproto.TxGetResult](t)(f.TxGet(f.ctx, cliproto.TxGetRequest{ID: id})).Transaction; tx.IsEstimate || tx.SubcatAmountMilli != 213000 {
				t.Errorf("JSON 省略欄位 = %+v", tx)
			}
			f.stdin = strings.NewReader(`{` + fields + `,"settled_home_amount_milli":null}`)
			f.mustRun(t, "tx", "edit", "--id", id, "--input", "-", "--offline")
			if tx = must[cliproto.TxGetResult](t)(f.TxGet(f.ctx, cliproto.TxGetRequest{ID: id})).Transaction; !tx.IsEstimate || !tx.PendingFill {
				t.Errorf("JSON null = %+v", tx)
			}
		})
	}
}

func (h *writeHarness) writeTransactionBetween(t *testing.T, op cliproto.Operation, sync, asJSON bool, between func(id string)) (int, string, string) {
	t.Helper()
	c := newCLI(h.deps())
	c.env.val, c.json = "test", asJSON
	w := c.newWriteFlags("kuramai tx").withRates()
	*w.sync = sync
	exit := c.finish(runOperation(context.Background(), c, w, op, func(version int64) cliproto.TxWriteResult {
		return cliproto.TxWriteResult{LedgerVersion: version}
	}, func(ctx context.Context, store *ledger.Store, done committed, drafted draftedOperation) (cliproto.TxWriteResult, error) {
		between(drafted.id)
		return writtenTransaction(ctx, store, done, drafted)
	}, func(w io.Writer, data cliproto.TxWriteResult, sync *cliproto.SyncResult) {
		_, _ = io.WriteString(w, settingText("新增", transactionLabel, cliproto.NamedRef{ID: data.ID}, sync))
	}))
	return exit, h.stdout.String(), h.stderr.String()
}

func txWriteData(t *testing.T, env cliproto.Envelope) cliproto.TxWriteResult {
	t.Helper()
	var data cliproto.TxWriteResult
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatal(err)
	}
	return data
}

func TestTxWritesNeverMixLedgerVersions(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	ctx := f.ctx
	other := openTestStore(t, filepath.Join(f.dir, "test.db"))
	t.Cleanup(func() { _ = other.Close() })
	run := func(t *testing.T, op cliproto.Operation, between func(id string)) cliproto.Envelope {
		t.Helper()
		exit, out, errOut := f.writeTransactionBetween(t, op, false, true, between)
		return mustEnvelope(t, exit, out, errOut)
	}
	commit := func(change rules.Change) {
		t.Helper()
		if _, err := other.Commit(ctx, []rules.Change{change}, f.now, rules.Rates{}); err != nil {
			t.Fatal(err)
		}
	}
	overwrite := func(id string) {
		commit(rules.EditTransaction{TxID: id, Entry: rules.Expense{Date: "2026-11-05", Item: "被改掉", SubcategoryID: "dinner", PaymentAccountID: "cash", Amount: 1000, Currency: "TWD"}})
	}
	retag := func(string) {
		commit(rules.SaveTag{Tag: rules.Tag{ID: fmt.Sprintf("tag-%d", f.version(t)), Name: fmt.Sprintf("標籤 %d", f.version(t))}})
	}
	remove := func(id string) { commit(rules.DeleteTransaction{TxID: id}) }

	edited := lunch()
	edited.Item = "定食"
	for _, tc := range []struct {
		name    string
		op      cliproto.Operation
		between func(string)
	}{
		{"新增", cliproto.TxAddRequest{ID: new("a"), TxInput: lunch()}, overwrite},
		{"修改", cliproto.TxEditRequest{ID: "a", TxInput: edited}, overwrite},
		{"盤點", cliproto.CashCountAddRequest{ID: new("count"), AccountID: "cash", Date: "2026-11-08", ActualAmountMilli: dollars(1)}, retag},
		{"修改盤點", cliproto.CashCountEditRequest{ID: "count", ActualAmountMilli: dollars(2)}, retag},
		{"期初餘額", cliproto.OpeningBalanceSetRequest{AccountID: "cash", Date: "2026-11-01", AmountMilli: dollars(3)}, retag},
		{"新增後被刪除", cliproto.TxAddRequest{ID: new("gone"), TxInput: lunch()}, remove},
		{"修改後被刪除", cliproto.TxEditRequest{ID: "a", TxInput: edited}, remove},
	} {
		before := f.version(t)
		env := run(t, tc.op, tc.between)
		data := txWriteData(t, env)
		if env.ExitCode() != 5 || env.Outcome != cliproto.OutcomePartial || env.Error.Code != cliproto.CodeVersionConflict || data.Transaction != nil || data.ID == "" ||
			data.LedgerVersion != before+1 || !slices.Contains(data.ChangedTransactionIDs, data.ID) || f.version(t) != before+2 {
			t.Errorf("%s = %+v %+v", tc.name, env.Error, data)
		}
	}

	must[cliproto.TxWriteResult](t)(f.TxAdd(ctx, cliproto.TxAddRequest{ID: new("b"), TxInput: lunch()}, online))
	version := f.version(t)
	env := run(t, cliproto.TxAddRequest{ID: new("b"), TxInput: lunch()}, overwrite)
	if data := txWriteData(t, env); env.Outcome != cliproto.OutcomeOK || !data.IdempotentReplay || data.LedgerVersion != version || data.Transaction.Item != "拉麵" {
		t.Errorf("重送 = %+v %+v，要回傳比對時讀到的交易", env.Error, data)
	}
}

func TestAWriteThatCannotBeReadBackIsNeverUploaded(t *testing.T) {
	t.Parallel()
	first := newCRUD(t)
	first.pair(t)
	if res, err := first.TagAdd(first.ctx, cliproto.TagAddRequest{Name: "雲端"}, cliproto.WriteOptions{Sync: true}); err != nil || res.Sync.Seq != 1 || res.Data.LedgerVersion != 2 {
		t.Fatalf("seq=1 = %+v（%v）", res, err)
	}
	for name, putErr := range map[string]error{"上傳會成功": nil, "上傳會失敗": errors.New("connection reset")} {
		for _, asJSON := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s json=%t", name, asJSON), func(t *testing.T) {
				h, puts := first.device(t), 0
				h.hook.beforePut, h.hook.putErr = func() { puts++ }, putErr
				exit, out, errOut := h.writeTransactionBetween(t, cliproto.TxAddRequest{ID: new("mine"), TxInput: lunch()}, true, asJSON, func(string) {
					h.commit(t, "test", rules.SaveTag{Tag: rules.Tag{ID: "other", Name: "別的連線"}})
				})
				if keys := first.srv.Keys(); puts != 0 || len(keys) != 1 || h.storedVersion(t) != 4 {
					t.Errorf("上傳 %d 次，雲端快照 = %v，ledger_version = %d", puts, keys, h.storedVersion(t))
				}
				if !asJSON {
					if exit != 5 || !strings.Contains(out, "已寫入本機，尚未上傳") || strings.Contains(out, "已上傳") || !strings.Contains(errOut, "帳本版本是 4，預期 3") ||
						!strings.Contains(errOut, "不得重複送出") || !strings.Contains(errOut, "kuramai sync --env test") {
						t.Errorf("文字 = %d %q %q", exit, out, errOut)
					}
					return
				}
				env := mustEnvelope(t, exit, out, errOut)
				if exit != 5 || env.Outcome != cliproto.OutcomePartial || env.Error.Code != cliproto.CodeVersionConflict {
					t.Errorf("= %d %+v", exit, env.Error)
				}
				if want := (cliproto.SyncResult{PullUpdated: true, Seq: 1}); env.Sync == nil || *env.Sync != want {
					t.Errorf("sync = %+v，要 %+v", env.Sync, want)
				}
				if data := txWriteData(t, env); data.ID != "mine" || data.LedgerVersion != 3 || data.Transaction != nil || !slices.Equal(data.ChangedTransactionIDs, []string{"mine"}) {
					t.Errorf("data = %+v", data)
				}
			})
		}
	}
}

func TestEditsNeverOverwriteAConcurrentWrite(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	id := must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: lunch()}, online)).ID
	version := f.version(t)
	writes := 0
	f.fetch.before = func(context.Context) {
		writes++
		f.commit(t, "test", rules.SaveTag{Tag: rules.Tag{ID: fmt.Sprintf("tag-%d", writes), Name: fmt.Sprintf("標籤 %d", writes)}})
	}
	_, err := f.TxEdit(f.ctx, cliproto.TxEditRequest{ID: id, TxInput: yenOnCard()}, online)
	f.wantCommandError(t, err, cliproto.CodeVersionConflict, 1)
	if writes != 1 {
		t.Fatalf("查詢匯率時寫入 %d 次", writes)
	}
	if got := must[cliproto.TxGetResult](t)(f.TxGet(f.ctx, cliproto.TxGetRequest{ID: id})); got.Transaction.Item != "拉麵" || got.LedgerVersion != version+1 {
		t.Errorf("衝突後 = %+v", got)
	}
	data := must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: yenOnCard()}, online))
	if data.LedgerVersion != version+3 || writes != 2 {
		t.Errorf("新增交易不受別的寫入影響 = %+v", data)
	}
}

func TestTxDeleteRecountsLaterCashCounts(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	id := must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: lunch()}, online)).ID
	count := must[cliproto.TxWriteResult](t)(f.CashCountAdd(f.ctx, cliproto.CashCountAddRequest{AccountID: "cash", Date: "2026-11-08", ActualAmountMilli: dollars(0)}, online))
	if count.Transaction.OrigAmountMilli != -180000 {
		t.Fatalf("盤點 = %+v", count.Transaction)
	}
	deleted := must[cliproto.TxDeleteResult](t)(f.TxDelete(f.ctx, cliproto.TxDeleteRequest{ID: id}, online))
	if slices.Sort(deleted.ChangedTransactionIDs); deleted.ID != id || !slices.Contains(deleted.ChangedTransactionIDs, count.ID) || len(deleted.ChangedTransactionIDs) != 2 {
		t.Errorf("刪除 = %+v，要一併列出連帶的盤點", deleted)
	}
	if got := must[cliproto.TxGetResult](t)(f.TxGet(f.ctx, cliproto.TxGetRequest{ID: count.ID})); got.Transaction.OrigAmountMilli != 0 {
		t.Errorf("重算後的盤點 = %+v", got.Transaction)
	}
	for _, missing := range []string{id, "nope"} {
		_, err := f.TxDelete(f.ctx, cliproto.TxDeleteRequest{ID: missing}, online)
		f.wantCommandError(t, err, cliproto.CodeNotFound, 1)
	}
	_, err := f.TxDelete(f.ctx, cliproto.TxDeleteRequest{ID: rules.OpeningTxID("stock")}, online)
	f.wantCommandError(t, err, cliproto.CodeNotDeletable, 2)
}

func TestCashCountCommands(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	out := f.mustRun(t, "tx", "cash-count", "add", "--id", "count-1", "--account", "cash", "--date", "2026-11-08", "--actual-amount-milli", "5000")
	if !strings.HasPrefix(out, "已新增交易 盤點（id=count-1），已寫入本機") {
		t.Errorf("文字 = %q", out)
	}
	f.mustRun(t, "tx", "cash-count", "edit", "--id", "count-1", "--actual-amount-milli=-7000")
	got := must[cliproto.TxGetResult](t)(f.TxGet(f.ctx, cliproto.TxGetRequest{ID: "count-1"})).Transaction
	if got.Kind != "cash_count" || got.Date != "2026-11-08" || *got.ActualAmountMilli != -7000 || got.OrigAmountMilli != 7000 {
		t.Errorf("修改後 = %+v", got)
	}
	tx := must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: lunch()}, online)).ID

	before := f.version(t)
	_, err := f.CashCountEdit(f.ctx, cliproto.CashCountEditRequest{ID: "count-1", AccountID: new("bank")}, online)
	f.wantCommandError(t, err, cliproto.CodeInvalidPaymentAccount, 2)
	_, err = f.CashCountEdit(f.ctx, cliproto.CashCountEditRequest{ID: tx, Date: new("2026-11-09")}, online)
	f.wantCommandError(t, err, cliproto.CodeUsage, 2)
	_, err = f.CashCountDelete(f.ctx, cliproto.CashCountDeleteRequest{ID: tx}, online)
	f.wantCommandError(t, err, cliproto.CodeUsage, 2)
	_, err = f.CashCountDelete(f.ctx, cliproto.CashCountDeleteRequest{ID: "nope"}, online)
	f.wantCommandError(t, err, cliproto.CodeNotFound, 1)
	_, err = f.CashCountAdd(f.ctx, cliproto.CashCountAddRequest{AccountID: "stock", Date: "2026-11-08", ActualAmountMilli: dollars(1)}, online)
	f.wantCommandError(t, err, cliproto.CodeNotCountable, 2)
	_, err = f.CashCountAdd(f.ctx, cliproto.CashCountAddRequest{AccountID: "cash", Date: "2026-11-08"}, online)
	f.wantCommandError(t, err, cliproto.CodeUsage, 2)
	f.wantUnchanged(t, before)
	must[cliproto.TxDeleteResult](t)(f.CashCountDelete(f.ctx, cliproto.CashCountDeleteRequest{ID: "count-1"}, online))
}

func TestAForeignCashCountWithoutItsRateBlocksEarlierWrites(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	must[cliproto.TxWriteResult](t)(f.CashCountAdd(f.ctx, cliproto.CashCountAddRequest{AccountID: "yen", Date: countDay.Date, ActualAmountMilli: dollars(5000)}, offline))
	spend := cliproto.TxAddRequest{TxInput: cliproto.TxInput{Kind: "expense", Date: spendDay.Date, SubcategoryID: "lunch", AccountID: "yen", AmountMilli: dollars(1000)}}
	before := f.version(t)
	_, err := f.TxAdd(f.ctx, spend, offline)
	details := f.wantCommandError(t, err, cliproto.CodeMissingData, 1)
	if details == nil || !slices.Contains(details.Missing, cliproto.MissingItem{Kind: "market_rate", ID: "JPY", Date: countDay.Date, Required: true}) {
		t.Errorf("details = %+v", details)
	}
	delete(f.fetch.rates, countDay)
	_, err = f.TxAdd(f.ctx, spend, online)
	f.wantCommandError(t, err, cliproto.CodeMarketRateUnavailable, 2)
	f.wantUnchanged(t, before)

	manual := offline
	manual.Rates = []cliproto.RateOverride{{RateQuery: cliproto.RateQuery{Currency: "JPY", Date: countDay.Date}, Rate: 0.3}}
	if data := must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, spend, manual)); len(data.ChangedTransactionIDs) != 2 || !data.Transaction.PendingFill {
		t.Errorf("指定必要匯率 = %+v", data)
	}
}

func TestOpeningBalanceSetCreatesThenEdits(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	set := func(date string, amount int64) (cliproto.Result[cliproto.TxWriteResult], error) {
		return f.OpeningBalanceSet(f.ctx, cliproto.OpeningBalanceSetRequest{AccountID: "cash", Date: date, AmountMilli: dollars(amount)}, online)
	}
	for _, amount := range []int64{100, 0} {
		data := must[cliproto.TxWriteResult](t)(set("2026-11-02", amount))
		if data.ID != "opening-balance-cash" || data.Transaction.Kind != "opening_balance" || data.Transaction.OrigAmountMilli != amount*1000 {
			t.Errorf("設定 %d = %+v", amount, data)
		}
	}
	must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: lunch()}, online))
	before := f.version(t)
	_, err := set("2026-11-06", 1)
	f.wantCommandError(t, err, cliproto.CodeOpeningAfterTransaction, 2)
	early := lunch()
	early.Date = "2026-11-01"
	_, err = f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: early}, online)
	f.wantCommandError(t, err, cliproto.CodeBeforeOpeningDate, 2)
	_, err = f.OpeningBalanceSet(f.ctx, cliproto.OpeningBalanceSetRequest{AccountID: "nope", Date: "2026-11-01", AmountMilli: dollars(1)}, online)
	f.wantCommandError(t, err, cliproto.CodeInvalidPaymentAccount, 2)
	f.wantUnchanged(t, before)
	f.mustRun(t, "tx", "opening-balance", "set", "--account", "cash", "--date", "2026-11-03", "--amount-milli", "2500")
}

func TestTxListFiltersAndSearch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.seedTransactions(t)
	h.commit(t, "test", rules.NewTransaction{TxID: rules.OpeningTxID("cash"), CreatedAt: h.now, Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "cash", Amount: 1000}})
	client, ctx := h.client(t), context.Background()
	ids := func(txs []cliproto.Transaction) []string {
		out := []string{}
		for _, tx := range txs {
			out = append(out, tx.ID)
		}
		return out
	}
	const opening = "opening-balance-cash"
	for name, tc := range map[string]struct {
		req  cliproto.TxListRequest
		want []string
	}{
		"全部":         {cliproto.TxListRequest{}, []string{"count", "book", "camera", "bag", "atm", "fee", "exchange"}},
		"日期範圍":       {cliproto.TxListRequest{From: "2026-11-04", To: "2026-11-05"}, []string{"camera", "bag", "atm"}},
		"種類":         {cliproto.TxListRequest{Kind: "transfer"}, []string{"atm", "exchange"}},
		"期初餘額":       {cliproto.TxListRequest{Kind: "opening_balance"}, []string{opening}},
		"一併列出期初餘額":   {cliproto.TxListRequest{AccountID: "cash", IncludeOpening: true}, []string{"count", "atm", "fee", opening}},
		"主類別":        {cliproto.TxListRequest{CategoryID: "entertainment"}, []string{"fee"}},
		"子類別":        {cliproto.TxListRequest{SubcategoryID: "electronics"}, []string{"book", "camera", "bag"}},
		"店家":         {cliproto.TxListRequest{MerchantID: "bic"}, []string{"camera"}},
		"標籤":         {cliproto.TxListRequest{TagID: "gift"}, []string{"camera"}},
		"待補算":        {cliproto.TxListRequest{PendingFill: new(true)}, []string{"book"}},
		"不是估算金額的子類別": {cliproto.TxListRequest{IsEstimate: new(false), SubcategoryID: "electronics"}, []string{"bag"}},
		"分頁":         {cliproto.TxListRequest{Limit: 2, Offset: 1}, []string{"book", "camera"}},
	} {
		data := must[cliproto.TxListResult](t)(client.TxList(ctx, tc.req))
		if got := ids(data.Transactions); !slices.Equal(got, tc.want) || data.LedgerVersion != 2 {
			t.Errorf("%s = %v，要 %v", name, got, tc.want)
		}
	}
	for name, req := range map[string]cliproto.TxListRequest{
		"月份": {Month: "2026-13"}, "開始日": {From: "2026-1-1"}, "結束日": {To: "x"}, "日期顛倒": {From: "2026-11-05", To: "2026-11-04"},
		"種類": {Kind: "exchange"}, "筆數": {Limit: -1}, "略過": {Offset: -1},
	} {
		_, err := client.TxList(ctx, req)
		if h.wantCommandError(t, err, cliproto.CodeUsage, 2); err == nil {
			t.Errorf("%s 應拒絕", name)
		}
	}
	if code, _, _ := h.run("tx", "list", "--env", "test", "--pending-fill", "yes"); code != 2 {
		t.Errorf("--pending-fill yes = %d", code)
	}

	found := must[cliproto.TxSearchResult](t)(client.TxSearch(ctx, cliproto.TxSearchRequest{Query: "BicCamera"}))
	if !slices.Equal(ids(found.Transactions), []string{"camera"}) || found.Query != "BicCamera" || found.LedgerVersion != 2 {
		t.Errorf("搜尋 = %+v", found)
	}
	if found = must[cliproto.TxSearchResult](t)(client.TxSearch(ctx, cliproto.TxSearchRequest{Query: "3C", Limit: 1})); len(found.Transactions) != 1 {
		t.Errorf("搜尋 1 筆 = %+v", found)
	}
	wantJSON(t, h.data(t, "tx", "search", "--query", "沒有這個字"), `{"ledger_version":2,"query":"沒有這個字","transactions":[]}`)
}

func TestAccountQueries(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: lunch()}, online))
	list := must[cliproto.AccountListResult](t)(f.AccountList(f.ctx, cliproto.AccountListRequest{}))
	if len(list.CashAndBank) != 2 || list.Foreign[0].ID != "yen" || list.ICCard == nil || list.Archived == nil || list.LedgerVersion != 2 {
		t.Errorf("account list = %+v", list)
	}
	if s := list.Investment[0]; s.BalanceMilli != 1000000 || *s.OpeningDate != "2026-11-01" || *s.SettlementAccountID != "bank" {
		t.Errorf("投資帳戶 = %+v", s)
	}
	cash := must[cliproto.AccountDetailResult](t)(f.AccountDetail(f.ctx, cliproto.AccountDetailRequest{ID: "cash"}))
	if cash.Account.BalanceMilli != -180000 || cash.OpeningBalance != nil || len(cash.Months) != 1 || cash.Months[0].NetMilli != -180000 || cash.Months[0].Transactions[0].Item != "拉麵" {
		t.Errorf("account detail = %+v", cash)
	}
	stock := must[cliproto.AccountDetailResult](t)(f.AccountDetail(f.ctx, cliproto.AccountDetailRequest{ID: "stock"}))
	if stock.OpeningBalance == nil || stock.Months == nil || len(stock.Months) != 0 {
		t.Errorf("只有期初餘額 = %+v", stock)
	}

	count := must[cliproto.TxWriteResult](t)(f.CashCountAdd(f.ctx, cliproto.CashCountAddRequest{AccountID: "cash", Date: "2026-11-08", ActualAmountMilli: dollars(50)}, online))
	for _, tc := range []struct {
		req  cliproto.AccountBalanceRequest
		want int64
	}{
		{cliproto.AccountBalanceRequest{ID: "cash", Date: "2026-11-08", Mode: cliproto.BalanceModeCount}, 50000},
		{cliproto.AccountBalanceRequest{ID: "cash", Date: "2026-11-08", Mode: cliproto.BalanceModeCount, ExcludeTx: count.ID}, -180000},
		{cliproto.AccountBalanceRequest{ID: "stock", Date: "2026-11-08", Mode: cliproto.BalanceModeCost}, 1000000},
		{cliproto.AccountBalanceRequest{ID: "stock", Date: "2026-10-31", Mode: cliproto.BalanceModeCost}, 0},
	} {
		data := must[cliproto.AccountBalanceResult](t)(f.AccountBalance(f.ctx, tc.req))
		if want := (cliproto.AccountBalanceResult{LedgerVersion: 3, AccountID: tc.req.ID, Date: tc.req.Date, Mode: tc.req.Mode, BalanceMilli: tc.want}); data != want {
			t.Errorf("= %+v，要 %+v", data, want)
		}
	}
	_, err := f.AccountDetail(f.ctx, cliproto.AccountDetailRequest{ID: "nope"})
	f.wantCommandError(t, err, cliproto.CodeNotFound, 1)
	_, err = f.AccountBalance(f.ctx, cliproto.AccountBalanceRequest{ID: "nope", Date: "2026-11-08", Mode: cliproto.BalanceModeCount})
	f.wantCommandError(t, err, cliproto.CodeNotFound, 1)
	for _, args := range [][]string{{"account", "list"}, {"account", "detail", "--id", "stock"}, {"account", "balance", "--id", "cash", "--date", "2026-11-08", "--mode", "count"}} {
		if out := f.mustRun(t, args...); out == "" {
			t.Errorf("%v 沒有文字輸出", args)
		}
	}
}

func TestAccountAddWritesTheOpeningBalanceInTheSameCommit(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	data := must[cliproto.AccountWriteResult](t)(f.AccountAdd(f.ctx, cliproto.AccountAddRequest{
		Name: " 郵局 ", Kind: "bank", OpeningDate: "2026-11-03", OpeningAmountMilli: 1500,
	}, localOnly))
	want := cliproto.AccountItem{ID: data.Account.ID, Name: "郵局", Kind: "bank", Currency: "TWD", Icon: "landmark", SortOrder: 5}
	if data.LedgerVersion != 2 || *data.Account != want {
		t.Errorf("account add = %+v，要 %+v", data, want)
	}
	detail := must[cliproto.AccountDetailResult](t)(f.AccountDetail(f.ctx, cliproto.AccountDetailRequest{ID: data.Account.ID}))
	if detail.LedgerVersion != 2 || detail.Account.BalanceMilli != 1500 || *detail.Account.OpeningDate != "2026-11-03" || detail.Account.AccountItem != want {
		t.Errorf("新增後 = %+v", detail)
	}

	f.mustRun(t, "account", "add", "--id", "suica", "--name", "Suica", "--kind", "ic_card", "--currency", "JPY")
	detail = must[cliproto.AccountDetailResult](t)(f.AccountDetail(f.ctx, cliproto.AccountDetailRequest{ID: "suica"}))
	if *detail.Account.OpeningDate != "2026-11-12" || detail.Account.BalanceMilli != 0 || detail.Account.Icon != "wallet" {
		t.Errorf("預設值 = %+v", detail.Account)
	}

	for _, tc := range []struct {
		req  cliproto.AccountAddRequest
		code cliproto.Code
		exit int
	}{
		{cliproto.AccountAddRequest{ID: new("suica"), Name: "另一張", Kind: "ic_card"}, cliproto.CodeVersionConflict, 1},
		{cliproto.AccountAddRequest{Name: "郵局", Kind: "bank"}, cliproto.CodeDuplicateName, 2},
		{cliproto.AccountAddRequest{Name: "新帳戶", Kind: "bank", OpeningDate: "11/3"}, cliproto.CodeInvalidDate, 2},
		{cliproto.AccountAddRequest{Name: "新帳戶", Kind: "investment"}, cliproto.CodeInvalidSettlementAccount, 2},
		{cliproto.AccountAddRequest{Name: "新帳戶", Kind: "crypto"}, cliproto.CodeInvalidAccountKind, 2},
	} {
		_, err := f.AccountAdd(f.ctx, tc.req, localOnly)
		f.wantCommandError(t, err, tc.code, tc.exit)
	}
	f.wantUnchanged(t, 3)
}

func TestAccountEditAndArchive(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	edited := must[cliproto.AccountWriteResult](t)(f.AccountEdit(f.ctx, cliproto.AccountEditRequest{ID: "stock", Name: new("長期投資"), SortOrder: new(9)}, localOnly))
	if want := (cliproto.AccountItem{ID: "stock", Name: "長期投資", Kind: "investment", Currency: "TWD", SettlementAccountID: edited.Account.SettlementAccountID, Icon: "trending-up", SortOrder: 9}); *edited.Account != want || *want.SettlementAccountID != "bank" {
		t.Errorf("account edit = %+v", edited.Account)
	}
	f.mustRun(t, "account", "edit", "--id", "cash", "--name", "皮夾")
	before := f.version(t)
	for _, tc := range []struct {
		req  cliproto.AccountEditRequest
		code cliproto.Code
		exit int
	}{
		{cliproto.AccountEditRequest{ID: "nope", Name: new("x")}, cliproto.CodeNotFound, 1},
		{cliproto.AccountEditRequest{ID: "cash", Currency: new("JPY")}, cliproto.CodeCurrencyChanged, 2},
		{cliproto.AccountEditRequest{ID: "cash", Kind: new("bank")}, cliproto.CodeAccountKindChanged, 2},
		{cliproto.AccountEditRequest{ID: "stock", SettlementAccountID: new("yen")}, cliproto.CodeSettlementChanged, 2},
		{cliproto.AccountEditRequest{ID: "cash", Name: new("")}, cliproto.CodeInvalidName, 2},
	} {
		_, err := f.AccountEdit(f.ctx, tc.req, localOnly)
		f.wantCommandError(t, err, tc.code, tc.exit)
	}
	_, err := f.AccountArchive(f.ctx, cliproto.AccountArchiveRequest{ID: "bank"}, localOnly)
	f.wantCommandError(t, err, cliproto.CodeAccountInUse, 2)
	f.wantUnchanged(t, before)

	for _, id := range []string{"stock", "bank"} {
		if data := must[cliproto.AccountWriteResult](t)(f.AccountArchive(f.ctx, cliproto.AccountArchiveRequest{ID: id}, localOnly)); !data.Account.Archived {
			t.Errorf("封存 %s = %+v", id, data)
		}
	}
	_, err = f.AccountUnarchive(f.ctx, cliproto.AccountUnarchiveRequest{ID: "stock"}, localOnly)
	f.wantCommandError(t, err, cliproto.CodeInvalidSettlementAccount, 2)
	if data := must[cliproto.AccountWriteResult](t)(f.AccountUnarchive(f.ctx, cliproto.AccountUnarchiveRequest{ID: "bank"}, localOnly)); data.Account.Archived {
		t.Errorf("取消封存 = %+v", data)
	}
	stale := before
	_, err = f.AccountArchive(f.ctx, cliproto.AccountArchiveRequest{ID: "yen"}, cliproto.WriteOptions{ExpectedVersion: &stale})
	f.wantCommandError(t, err, cliproto.CodeVersionConflict, 1)
}

func TestCategoryAndSubcategoryCommands(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	cat := must[cliproto.CategoryWriteResult](t)(f.CategoryAdd(f.ctx, cliproto.CategoryAddRequest{ID: new("pets"), Kind: "expense", Name: "寵物"}, localOnly)).Category
	if want := (cliproto.CategoryItem{ID: "pets", Kind: "expense", Name: "寵物", Icon: "ellipsis", SortOrder: 10, Subcategories: []cliproto.SubcategoryItem{}}); !reflect.DeepEqual(*cat, want) {
		t.Errorf("category add = %+v，要 %+v", cat, want)
	}
	cat = must[cliproto.CategoryWriteResult](t)(f.CategoryEdit(f.ctx, cliproto.CategoryEditRequest{ID: "pets", Icon: new("heart")}, localOnly)).Category
	if cat.Icon != "heart" || cat.Name != "寵物" || cat.SortOrder != 10 {
		t.Errorf("category edit = %+v", cat)
	}
	sub := must[cliproto.SubcategoryAddResult](t)(f.SubcategoryAdd(f.ctx, cliproto.SubcategoryAddRequest{ID: new("cat-food"), Category: "寵物", Name: "飼料", Icon: "cookie", Swatch: 2}, localOnly)).Subcategory
	if sub.ID != "cat-food" || sub.CategoryID != "pets" || sub.SortOrder != 1 {
		t.Errorf("subcategory add = %+v", sub)
	}
	sub = must[cliproto.SubcategoryWriteResult](t)(f.SubcategoryEdit(f.ctx, cliproto.SubcategoryEditRequest{ID: "cat-food", Category: new("其他"), Swatch: new(3)}, localOnly)).Subcategory
	if sub.CategoryID != "other" || sub.SortOrder != 2 || sub.Swatch != 3 || sub.Name != "飼料" {
		t.Errorf("換主類別 = %+v，要排在非系統子類別的最後", sub)
	}
	if got := must[cliproto.SubcategoryWriteResult](t)(f.SubcategoryArchive(f.ctx, cliproto.SubcategoryArchiveRequest{ID: "cat-food"}, localOnly)).Subcategory; !got.Archived {
		t.Errorf("封存子類別 = %+v", got)
	}
	list := must[cliproto.SubcategoryListResult](t)(f.SubcategoryList(f.ctx, cliproto.SubcategoryListRequest{}))
	i := slices.IndexFunc(list.Subcategories, func(s cliproto.SubcategoryItem) bool { return s.ID == "cat-food" })
	if i < 0 || !list.Subcategories[i].Archived || len(list.Subcategories) != len(rules.DefaultSettings().Subcategories)+1 || list.LedgerVersion != f.version(t) {
		t.Errorf("subcategory list 有 %d 筆（第 %d 筆）", len(list.Subcategories), i)
	}
	if got := must[cliproto.SubcategoryWriteResult](t)(f.SubcategoryUnarchive(f.ctx, cliproto.SubcategoryUnarchiveRequest{ID: "cat-food"}, localOnly)).Subcategory; got.Archived {
		t.Errorf("取消封存子類別 = %+v", got)
	}
	if !must[cliproto.CategoryWriteResult](t)(f.CategoryArchive(f.ctx, cliproto.CategoryArchiveRequest{ID: "pets"}, localOnly)).Category.Archived ||
		must[cliproto.CategoryWriteResult](t)(f.CategoryUnarchive(f.ctx, cliproto.CategoryUnarchiveRequest{ID: "pets"}, localOnly)).Category.Archived {
		t.Error("主類別封存與取消封存的結果不對")
	}

	before := f.version(t)
	wants := func(err error, code cliproto.Code, exit int) { t.Helper(); f.wantCommandError(t, err, code, exit) }
	wants(errorOf(f.CategoryEdit(f.ctx, cliproto.CategoryEditRequest{ID: "pets", Kind: new("income")}, localOnly)), cliproto.CodeKindChanged, 2)
	wants(errorOf(f.CategoryEdit(f.ctx, cliproto.CategoryEditRequest{ID: "nope"}, localOnly)), cliproto.CodeNotFound, 1)
	wants(errorOf(f.CategoryArchive(f.ctx, cliproto.CategoryArchiveRequest{ID: "other"}, localOnly)), cliproto.CodeSystemSubcategory, 2)
	wants(errorOf(f.CategoryAdd(f.ctx, cliproto.CategoryAddRequest{ID: new("food"), Kind: "expense", Name: "吃的"}, localOnly)), cliproto.CodeVersionConflict, 1)
	wants(errorOf(f.SubcategoryArchive(f.ctx, cliproto.SubcategoryArchiveRequest{ID: "fx-gain-loss"}, localOnly)), cliproto.CodeSystemSubcategory, 2)
	wants(errorOf(f.SubcategoryUnarchive(f.ctx, cliproto.SubcategoryUnarchiveRequest{ID: "nope"}, localOnly)), cliproto.CodeNotFound, 1)
	f.wantUnchanged(t, before)
}

func TestSubcategoriesCannotMoveIntoAnArchivedCategory(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	must[cliproto.CategoryWriteResult](t)(f.CategoryAdd(f.ctx, cliproto.CategoryAddRequest{ID: new("pets"), Kind: "expense", Name: "寵物"}, localOnly))
	must[cliproto.SubcategoryAddResult](t)(f.SubcategoryAdd(f.ctx, cliproto.SubcategoryAddRequest{ID: new("cat-food"), Category: "pets", Name: "飼料", Icon: "cookie", Swatch: 2}, localOnly))
	must[cliproto.RecurringWriteResult](t)(f.RecurringAdd(f.ctx, cliproto.RecurringAddRequest{ID: new("fee"), RecurringInput: subscription("TWD")}, online))
	move := cliproto.SubcategoryEditRequest{ID: "subscriptions", Category: new("寵物")}
	before := f.version(t)
	for _, ops := range [][]cliproto.Operation{
		{cliproto.CategoryArchiveRequest{ID: "pets"}, move},
		{cliproto.CategoryArchiveRequest{ID: "pets"}, cliproto.SubcategoryAddRequest{Category: "pets", Name: "玩具", Icon: "cookie", Swatch: 2}},
	} {
		_, err := f.BatchApply(f.ctx, cliproto.BatchApplyRequest{Operations: ops}, online)
		f.wantCommandError(t, err, cliproto.CodeInvalidCategory, 2)
	}
	_, err := f.BatchApply(f.ctx, cliproto.BatchApplyRequest{Operations: []cliproto.Operation{move, cliproto.CategoryArchiveRequest{ID: "pets"}}}, online)
	f.wantCommandError(t, err, cliproto.CodeRecurringInUse, 2)
	f.wantUnchanged(t, before)

	must[cliproto.CategoryWriteResult](t)(f.CategoryArchive(f.ctx, cliproto.CategoryArchiveRequest{ID: "pets"}, localOnly))
	_, err = f.SubcategoryEdit(f.ctx, move, localOnly)
	f.wantCommandError(t, err, cliproto.CodeInvalidCategory, 2)
	_, err = f.SubcategoryAdd(f.ctx, cliproto.SubcategoryAddRequest{Category: "pets", Name: "玩具", Icon: "cookie", Swatch: 2}, localOnly)
	f.wantCommandError(t, err, cliproto.CodeInvalidCategory, 2)
	sub := must[cliproto.SubcategoryWriteResult](t)(f.SubcategoryEdit(f.ctx, cliproto.SubcategoryEditRequest{ID: "cat-food", Category: new("pets"), Name: new("貓糧"), Icon: new("heart"), Swatch: new(3)}, localOnly)).Subcategory
	if sub.Name != "貓糧" || sub.Icon != "heart" || sub.Swatch != 3 || sub.CategoryID != "pets" {
		t.Errorf("原地修改 = %+v", sub)
	}
	if got := must[cliproto.RecurringGenerateResult](t)(f.RecurringGenerate(f.ctx, cliproto.RecurringGenerateRequest{})); got.GeneratedCount != 2 {
		t.Errorf("定期交易產生 %d 筆", got.GeneratedCount)
	}
	must[cliproto.BatchApplyResult](t)(f.BatchApply(f.ctx, cliproto.BatchApplyRequest{Operations: []cliproto.Operation{cliproto.CategoryUnarchiveRequest{ID: "pets"}, move}}, online))
}

func TestSubcategoryAddNeverLandsInAConcurrentlyArchivedCategory(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	before := f.version(t)
	f.fetch.before = func(context.Context) {
		f.commit(t, "test", rules.SaveCategory{Category: rules.Category{ID: "food", Kind: rules.KindExpense, Name: "飲食", Icon: "utensils", SortOrder: 1, Archived: true}})
	}
	_, err := f.BatchApply(f.ctx, cliproto.BatchApplyRequest{Operations: []cliproto.Operation{
		cliproto.SubcategoryAddRequest{Category: "food", Name: "便當", Icon: "utensils", Swatch: 1}, cliproto.TxAddRequest{TxInput: yenOnCard()},
	}}, online)
	f.wantCommandError(t, err, cliproto.CodeVersionConflict, 1)
	f.wantUnchanged(t, before+1)
	if got := f.subcategoriesNamed(t, "便當"); len(got) != 0 {
		t.Errorf("封存的主類別底下多了 %+v", got)
	}
	if txs := must[cliproto.TxListResult](t)(f.TxList(f.ctx, cliproto.TxListRequest{})).Transactions; len(txs) != 0 {
		t.Errorf("衝突的批次留下 %+v", txs)
	}
}

func TestCategoryIDsReservedForTheBudgetTotal(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	before := f.version(t)
	for _, id := range []string{"__total__", "total"} {
		req := cliproto.CategoryAddRequest{ID: &id, Kind: "expense", Name: "合計"}
		_, err := f.CategoryAdd(f.ctx, req, localOnly)
		f.wantCommandError(t, err, cliproto.CodeInvalidName, 2)
		_, err = f.BatchApply(f.ctx, cliproto.BatchApplyRequest{Operations: []cliproto.Operation{req}}, online)
		f.wantCommandError(t, err, cliproto.CodeInvalidName, 2)
	}
	f.wantUnchanged(t, before)

	f.commit(t, "test", rules.SaveCategory{Category: rules.Category{ID: "__total__", Kind: rules.KindExpense, Name: "合計", Icon: "heart", SortOrder: 99}})
	_, err := f.BudgetSet(f.ctx, cliproto.BudgetSetRequest{Budget: cliproto.Budget{TotalMilli: dollars(9), Categories: []cliproto.CategoryBudget{{CategoryID: "__total__", LimitMilli: 1}}}}, localOnly)
	f.wantCommandError(t, err, cliproto.CodeInternal, 1)
	if strings.Contains(err.Error(), "刪除過的交易") {
		t.Errorf("預算的主鍵衝突不得說成交易 ID 衝突：%v", err)
	}
}

func TestMerchantAndTagCommandsReportUses(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	in := lunch()
	in.MerchantID, in.TagIDs = "bic", []string{"trip"}
	must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: in}, online))
	shop := must[cliproto.MerchantWriteResult](t)(f.MerchantAdd(f.ctx, cliproto.MerchantAddRequest{Name: " 全家 "}, localOnly)).Merchant
	tag := must[cliproto.TagWriteResult](t)(f.TagAdd(f.ctx, cliproto.TagAddRequest{ID: new("work"), Name: "工作"}, localOnly)).Tag
	if shop.Name != "全家" || *tag != (cliproto.NamedRef{ID: "work", Name: "工作"}) {
		t.Errorf("新增 = %+v %+v", shop, tag)
	}
	must[cliproto.MerchantWriteResult](t)(f.MerchantEdit(f.ctx, cliproto.MerchantEditRequest{ID: "bic", Name: "電器行"}, localOnly))
	f.mustRun(t, "tag", "edit", "--id", "trip", "--name", "出國")

	used := "2026-11-12T04:00:00Z"
	merchants := must[cliproto.MerchantListResult](t)(f.MerchantList(f.ctx, cliproto.MerchantListRequest{}))
	if want := []cliproto.UsedItem{{ID: "bic", Name: "電器行", UseCount: 1, LastUsedAt: &used}, {ID: shop.ID, Name: "全家"}}; !reflect.DeepEqual(merchants.Merchants, want) || merchants.LedgerVersion != f.version(t) {
		t.Errorf("merchant list = %+v", merchants)
	}
	tags := must[cliproto.TagListResult](t)(f.TagList(f.ctx, cliproto.TagListRequest{}))
	if len(tags.Tags) != 3 || !reflect.DeepEqual(tags.Tags[0], cliproto.UsedItem{ID: "trip", Name: "出國", UseCount: 1, LastUsedAt: &used}) {
		t.Errorf("tag list = %+v", tags)
	}
	f.wantCommandError(t, errorOf(f.MerchantEdit(f.ctx, cliproto.MerchantEditRequest{ID: "nope", Name: "x"}, localOnly)), cliproto.CodeNotFound, 1)
	f.wantCommandError(t, errorOf(f.TagAdd(f.ctx, cliproto.TagAddRequest{Name: "出國"}, localOnly)), cliproto.CodeDuplicateName, 2)
}

func TestBudgetCommands(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: lunch()}, online))
	set := must[cliproto.BudgetWriteResult](t)(f.BudgetSet(f.ctx, cliproto.BudgetSetRequest{Budget: cliproto.Budget{
		TotalMilli: dollars(1000), Categories: []cliproto.CategoryBudget{{CategoryID: "food", LimitMilli: 200000}, {CategoryID: "health"}},
	}}, localOnly))
	if *set.Budget.TotalMilli != 1000000 || !slices.Equal(set.Budget.Categories, []cliproto.CategoryBudget{{CategoryID: "food", LimitMilli: 200000}}) {
		t.Errorf("budget set = %+v", set.Budget)
	}
	got := must[cliproto.BudgetGetResult](t)(f.BudgetGet(f.ctx, cliproto.BudgetGetRequest{Month: "2026-11", Today: "2026-11-30"}))
	want := cliproto.BudgetGetResult{LedgerVersion: 3, BudgetStatus: cliproto.BudgetStatus{Month: "2026-11", TotalLimitMilli: 1000000, TotalSpentMilli: 180000, RemainingMilli: 820000, DailyAvailableMilli: 820000,
		Categories: []cliproto.CategoryBudgetStatus{{CategoryID: "food", Name: "飲食", LimitMilli: 200000, SpentMilli: 180000, UsedRatio: 0.9}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("budget get = %+v，要 %+v", got, want)
	}
	if got = must[cliproto.BudgetGetResult](t)(f.BudgetGet(f.ctx, cliproto.BudgetGetRequest{Month: "2026-11"})); got.DailyAvailableMilli != 820000/19 {
		t.Errorf("預設用台灣今天 = %+v", got)
	}
	for _, tc := range []struct {
		budget cliproto.Budget
		code   cliproto.Code
	}{
		{cliproto.Budget{}, cliproto.CodeUsage},
		{cliproto.Budget{TotalMilli: dollars(0)}, cliproto.CodeInvalidBudget},
		{cliproto.Budget{TotalMilli: dollars(1), Categories: []cliproto.CategoryBudget{{CategoryID: "food", LimitMilli: 2000}}}, cliproto.CodeBudgetExceeded},
		{cliproto.Budget{TotalMilli: dollars(9), Categories: []cliproto.CategoryBudget{{CategoryID: "food", LimitMilli: 1}, {CategoryID: "food", LimitMilli: 2}}}, cliproto.CodeUsage},
		{cliproto.Budget{TotalMilli: dollars(9), Categories: []cliproto.CategoryBudget{{CategoryID: "pay", LimitMilli: 1}}}, cliproto.CodeInvalidBudget},
	} {
		_, err := f.BudgetSet(f.ctx, cliproto.BudgetSetRequest{Budget: tc.budget}, localOnly)
		f.wantCommandError(t, err, tc.code, 2)
	}
	f.wantUnchanged(t, 3)
	cleared := must[cliproto.BudgetWriteResult](t)(f.BudgetClear(f.ctx, localOnly))
	if *cleared.Budget.TotalMilli != 0 || cleared.Budget.Categories == nil || len(cleared.Budget.Categories) != 0 {
		t.Errorf("budget clear = %+v", cleared.Budget)
	}
	if got = must[cliproto.BudgetGetResult](t)(f.BudgetGet(f.ctx, cliproto.BudgetGetRequest{Month: "2026-11"})); got.TotalLimitMilli != 0 || got.Categories == nil || len(got.Categories) != 0 {
		t.Errorf("清除後 = %+v", got)
	}
	_, err := f.BudgetGet(f.ctx, cliproto.BudgetGetRequest{Month: "2026-11", Today: "bad"})
	f.wantCommandError(t, err, cliproto.CodeUsage, 2)
}

func subscription(currency string) cliproto.RecurringInput {
	return cliproto.RecurringInput{
		Kind: new("expense"), SubcategoryID: new("subscriptions"), AccountID: new("bank"), Item: new("月費"), AmountMilli: dollars(100), Currency: &currency,
		Freq: new("weekly"), Weekdays: []int{4}, StartDate: new("2026-11-01"),
	}
}

func TestRecurringAddBackfillsPastDatesInOneCommit(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	plain := must[cliproto.RecurringWriteResult](t)(f.RecurringAdd(f.ctx, cliproto.RecurringAddRequest{RecurringInput: subscription("TWD")}, online))
	if plain.BackfilledCount != 0 || plain.Recurring.GeneratedCount != 0 || *plain.Recurring.PaymentMethod != "card" || plain.Recurring.Interval != 1 || plain.Recurring.EndKind != "never" || plain.LedgerVersion != 2 {
		t.Errorf("不補產生 = %+v", plain)
	}

	data := must[cliproto.RecurringWriteResult](t)(f.RecurringAdd(f.ctx, cliproto.RecurringAddRequest{ID: new("fee"), RecurringInput: subscription("JPY"), BackfillPast: true}, online))
	if data.BackfilledCount != 2 || data.LedgerVersion != 3 || data.Recurring.GeneratedCount != 2 || *data.Recurring.LastGenerated != "2026-11-12" {
		t.Fatalf("補產生 = %+v", data)
	}
	list := must[cliproto.RecurringListResult](t)(f.RecurringList(f.ctx, cliproto.RecurringListRequest{}))
	if len(list.Recurring) != 2 || !reflect.DeepEqual(list.Recurring[1], *data.Recurring) || list.LedgerVersion != 3 {
		t.Errorf("recurring list = %+v", list)
	}
	txs := must[cliproto.TxListResult](t)(f.TxList(f.ctx, cliproto.TxListRequest{})).Transactions
	if len(txs) != 2 || *txs[0].RecurringID != "fee" || *txs[0].ScheduledDate != "2026-11-12" || !txs[0].PendingFill || *txs[1].MarketRate != 0.21 {
		t.Errorf("補上的交易 = %+v", txs)
	}
	if again := must[cliproto.RecurringGenerateResult](t)(f.RecurringGenerate(f.ctx, cliproto.RecurringGenerateRequest{})); again.GeneratedCount != 2 {
		t.Errorf("只有沒補產生的規則還有到期的排定日：%+v", again)
	}
}

func TestRecurringEditStopAndResume(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	must[cliproto.RecurringWriteResult](t)(f.RecurringAdd(f.ctx, cliproto.RecurringAddRequest{ID: new("fee"), RecurringInput: subscription("TWD")}, online))
	edit := func(in cliproto.RecurringInput) (cliproto.Result[cliproto.RecurringWriteResult], error) {
		return f.RecurringEdit(f.ctx, cliproto.RecurringEditRequest{ID: "fee", RecurringInput: in}, localOnly)
	}
	got := must[cliproto.RecurringWriteResult](t)(edit(cliproto.RecurringInput{Freq: new("monthly"), MonthDays: []int{5}, TagIDs: []string{"trip"}})).Recurring
	if got.Freq != "monthly" || len(got.Weekdays) != 0 || !slices.Equal(got.MonthDays, []int{5}) || got.Item != "月費" || !slices.Equal(got.TagIDs, []string{"trip"}) {
		t.Errorf("換週期 = %+v", got)
	}
	got = must[cliproto.RecurringWriteResult](t)(edit(cliproto.RecurringInput{AccountID: new("yen"), TagIDs: []string{}})).Recurring
	if got.Currency != "JPY" || *got.PaymentMethod != "card" || len(got.TagIDs) != 0 {
		t.Errorf("換帳戶 = %+v", got)
	}
	got = must[cliproto.RecurringWriteResult](t)(edit(cliproto.RecurringInput{Kind: new("transfer"), AccountID: new("bank"), ToAccountID: new("cash")})).Recurring
	if got.SubcategoryID != nil || got.PaymentMethod != nil || *got.ToAccountID != "cash" || got.Currency != "TWD" {
		t.Errorf("改成轉帳 = %+v", got)
	}

	before := f.version(t)
	for _, tc := range []struct {
		in   cliproto.RecurringInput
		code cliproto.Code
	}{
		{cliproto.RecurringInput{MerchantID: new("bic")}, cliproto.CodeUsage},
		{cliproto.RecurringInput{Weekdays: []int{1}}, cliproto.CodeUsage},
		{cliproto.RecurringInput{EndCount: new(3)}, cliproto.CodeUsage},
		{cliproto.RecurringInput{Kind: new("cash_count")}, cliproto.CodeUsage},
		{cliproto.RecurringInput{MonthDays: []int{32}}, cliproto.CodeInvalidRecurring},
		{cliproto.RecurringInput{StartDate: new("")}, cliproto.CodeInvalidDate},
	} {
		_, err := edit(tc.in)
		f.wantCommandError(t, err, tc.code, 2)
	}
	_, err := f.RecurringResume(f.ctx, cliproto.RecurringResumeRequest{ID: "fee"}, online)
	f.wantCommandError(t, err, cliproto.CodeInvalidRecurring, 2)
	f.wantUnchanged(t, before)

	if got := must[cliproto.RecurringWriteResult](t)(f.RecurringStop(f.ctx, cliproto.RecurringStopRequest{ID: "fee"}, localOnly)).Recurring; !got.Stopped {
		t.Errorf("停止 = %+v", got)
	}
	if got := must[cliproto.RecurringWriteResult](t)(f.RecurringResume(f.ctx, cliproto.RecurringResumeRequest{ID: "fee"}, online)).Recurring; got.Stopped || *got.ResumedFrom != "2026-11-13" {
		t.Errorf("重新開始 = %+v，要從明天開始", got)
	}
	for _, err := range []error{
		errorOf(f.RecurringEdit(f.ctx, cliproto.RecurringEditRequest{ID: "nope"}, localOnly)),
		errorOf(f.RecurringStop(f.ctx, cliproto.RecurringStopRequest{ID: "nope"}, localOnly)),
		errorOf(f.RecurringResume(f.ctx, cliproto.RecurringResumeRequest{ID: "nope"}, online)),
	} {
		f.wantCommandError(t, err, cliproto.CodeNotFound, 1)
	}
}

func TestRecurringEditCannotReviveAnEndedRuleOnArchivedItems(t *testing.T) {
	t.Parallel()
	once, until := subscription("TWD"), subscription("TWD")
	once.EndKind, once.EndCount = new("count"), new(1)
	until.EndKind, until.EndDate = new("until"), new("2026-11-06")
	moved := cliproto.RecurringInput{Kind: new("transfer"), AccountID: new("bank"), ToAccountID: new("cash"), Item: new("存錢"), AmountMilli: dollars(1),
		Freq: new("weekly"), Weekdays: []int{4}, StartDate: new("2026-11-01"), EndKind: new("count"), EndCount: new(1)}
	category := cliproto.CategoryArchiveRequest{ID: "entertainment"}
	forever := cliproto.RecurringInput{EndKind: new("never")}
	for _, tc := range []struct {
		name    string
		rule    cliproto.RecurringInput
		archive cliproto.Operation
		revive  cliproto.RecurringInput
		code    cliproto.Code
	}{
		{"次數改成無限", once, category, forever, cliproto.CodeInvalidSubcategory},
		{"增加次數", once, category, cliproto.RecurringInput{EndCount: new(2)}, cliproto.CodeInvalidSubcategory},
		{"延後迄日", until, category, cliproto.RecurringInput{EndDate: new("2026-12-31")}, cliproto.CodeInvalidSubcategory},
		{"子類別封存", once, cliproto.SubcategoryArchiveRequest{ID: "subscriptions"}, forever, cliproto.CodeInvalidSubcategory},
		{"付款帳戶封存", moved, cliproto.AccountArchiveRequest{ID: "bank"}, forever, cliproto.CodeArchivedAccount},
		{"轉入帳戶封存", moved, cliproto.AccountArchiveRequest{ID: "cash"}, forever, cliproto.CodeArchivedAccount},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCRUD(t)
			f.commit(t, "test", rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "stock", Name: "證券", Kind: rules.AccountInvestment, Currency: "TWD", Icon: "trending-up", SettlementAccountID: "bank", SortOrder: 4, Archived: true}})
			must[cliproto.RecurringWriteResult](t)(f.RecurringAdd(f.ctx, cliproto.RecurringAddRequest{ID: new("fee"), RecurringInput: tc.rule}, online))
			if got := must[cliproto.RecurringGenerateResult](t)(f.RecurringGenerate(f.ctx, cliproto.RecurringGenerateRequest{Today: "2026-11-05"})); got.GeneratedCount != 1 {
				t.Fatalf("產生 %d 筆", got.GeneratedCount)
			}
			must[cliproto.BatchApplyResult](t)(f.BatchApply(f.ctx, cliproto.BatchApplyRequest{Operations: []cliproto.Operation{tc.archive}}, online))

			before := f.version(t)
			_, err := f.RecurringEdit(f.ctx, cliproto.RecurringEditRequest{ID: "fee", RecurringInput: tc.revive}, localOnly)
			f.wantCommandError(t, err, tc.code, 2)
			f.wantUnchanged(t, before)
			if got := must[cliproto.RecurringGenerateResult](t)(f.RecurringGenerate(f.ctx, cliproto.RecurringGenerateRequest{})); got.GeneratedCount != 0 {
				t.Errorf("結束的定期交易又產生 %d 筆", got.GeneratedCount)
			}

			rename := cliproto.RecurringEditRequest{ID: "fee", RecurringInput: cliproto.RecurringInput{Item: new("舊月費")}}
			if r := must[cliproto.RecurringWriteResult](t)(f.RecurringEdit(f.ctx, rename, localOnly)).Recurring; r.Item != "舊月費" {
				t.Errorf("結束後改名 = %+v", r)
			}
			must[cliproto.RecurringWriteResult](t)(f.RecurringStop(f.ctx, cliproto.RecurringStopRequest{ID: "fee"}, localOnly))
			tc.revive.Item = new("停止後改名")
			if r := must[cliproto.RecurringWriteResult](t)(f.RecurringEdit(f.ctx, cliproto.RecurringEditRequest{ID: "fee", RecurringInput: tc.revive}, localOnly)).Recurring; r.Item != "停止後改名" || !r.Stopped {
				t.Errorf("停止後改名 = %+v", r)
			}
		})
	}

	f := newCRUD(t)
	must[cliproto.RecurringWriteResult](t)(f.RecurringAdd(f.ctx, cliproto.RecurringAddRequest{ID: new("fee"), RecurringInput: once}, online))
	must[cliproto.RecurringGenerateResult](t)(f.RecurringGenerate(f.ctx, cliproto.RecurringGenerateRequest{}))
	must[cliproto.RecurringWriteResult](t)(f.RecurringEdit(f.ctx, cliproto.RecurringEditRequest{ID: "fee", RecurringInput: forever}, localOnly))
	if got := must[cliproto.RecurringGenerateResult](t)(f.RecurringGenerate(f.ctx, cliproto.RecurringGenerateRequest{})); got.GeneratedCount != 1 {
		t.Errorf("沒有封存時延長後產生 %d 筆", got.GeneratedCount)
	}
}

func TestRecurringEditKeepsAnArchivedAccountOnlyInItsOwnField(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	rule := cliproto.RecurringInput{Kind: new("transfer"), AccountID: new("bank"), ToAccountID: new("cash"), AmountMilli: dollars(1),
		Freq: new("weekly"), Weekdays: []int{4}, StartDate: new("2026-11-01")}
	must[cliproto.RecurringWriteResult](t)(f.RecurringAdd(f.ctx, cliproto.RecurringAddRequest{ID: new("save"), RecurringInput: rule}, online))
	must[cliproto.RecurringWriteResult](t)(f.RecurringStop(f.ctx, cliproto.RecurringStopRequest{ID: "save"}, localOnly))
	must[cliproto.AccountWriteResult](t)(f.AccountArchive(f.ctx, cliproto.AccountArchiveRequest{ID: "cash"}, localOnly))
	before := f.version(t)
	for name, in := range map[string]cliproto.RecurringInput{
		"改成支出": {Kind: new("expense"), AccountID: new("cash"), SubcategoryID: new("lunch")},
		"互換帳戶": {AccountID: new("cash"), ToAccountID: new("bank")},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.RecurringEdit(f.ctx, cliproto.RecurringEditRequest{ID: "save", RecurringInput: in}, localOnly)
			f.wantCommandError(t, err, cliproto.CodeArchivedAccount, 2)
		})
	}
	f.wantUnchanged(t, before)
	if r := must[cliproto.RecurringWriteResult](t)(f.RecurringEdit(f.ctx, cliproto.RecurringEditRequest{ID: "save", RecurringInput: cliproto.RecurringInput{Item: new("存錢")}}, localOnly)).Recurring; *r.ToAccountID != "cash" || r.Item != "存錢" {
		t.Errorf("保留轉入帳戶 = %+v", r)
	}
}

func TestRecurringGenerate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	due := func(t *testing.T) *writeHarness {
		h := newWriteHarness(t)
		h.pair(t)
		h.commit(t, "test", monthlyFee("TWD")...)
		return h
	}
	t.Run("預設只寫本機", func(t *testing.T) {
		h := due(t)
		early := must[cliproto.RecurringGenerateResult](t)(h.client(t).RecurringGenerate(ctx, cliproto.RecurringGenerateRequest{Today: "2026-11-04"}))
		if want := (cliproto.RecurringGenerateResult{LedgerVersion: 1, Today: "2026-11-04"}); early != want {
			t.Errorf("排定日之前 = %+v", early)
		}
		if out := h.mustRun(t, "recurring", "generate"); out != "已產生 1 筆定期交易（排定日到 2026-11-12 為止），已寫入本機，尚未上傳。\n" {
			t.Errorf("文字 = %q", out)
		}
		if out := h.mustRun(t, "recurring", "generate"); !strings.Contains(out, "已產生 0 筆") || !strings.Contains(out, "帳本沒有變更") {
			t.Errorf("再產生 1 次 = %q", out)
		}
		h.wantNoCloudRequests(t)
	})
	t.Run("同步", func(t *testing.T) {
		first := due(t)
		first.mustRun(t, "subcategory", "add", "--sync", "--category", "food", "--name", "便當", "--icon", "utensils", "--swatch", "1")
		h := first.device(t)
		res, err := h.client(t).RecurringGenerate(ctx, cliproto.RecurringGenerateRequest{Sync: true})
		if err != nil || res.Outcome != cliproto.OutcomeOK || res.Data.GeneratedCount != 1 || !res.Sync.PullUpdated || !res.Sync.Uploaded || res.Sync.Seq != 2 {
			t.Errorf("= %+v（%v）", res, err)
		}
	})
	t.Run("產生後上傳失敗是 partial", func(t *testing.T) {
		h := due(t)
		h.hook.putErr = errors.New("connection reset")
		env := h.mustPartial(t, cliproto.CodeSyncFailed, "recurring", "generate", "--sync")
		if string(env.Data) != `{"ledger_version":2,"today":"2026-11-12","generated_count":1}` {
			t.Errorf("data = %s", env.Data)
		}
	})
	t.Run("拉取後產生失敗是 partial", func(t *testing.T) {
		first := pendingCountWithDueFee(t)
		first.hook = hookedS3{}
		first.mustRun(t, "subcategory", "add", "--sync", "--category", "food", "--name", "便當", "--icon", "utensils", "--swatch", "1")
		h := first.device(t)
		env := h.mustPartial(t, cliproto.CodeMissingData, "recurring", "generate", "--sync")
		if !env.Sync.PullUpdated || env.Sync.Uploaded || !strings.Contains(string(env.Data), `"generated_count":0`) {
			t.Errorf("data = %s，sync = %+v", env.Data, env.Sync)
		}
	})
	t.Run("拉取失敗時不產生", func(t *testing.T) {
		h := newWriteHarness(t)
		h.commit(t, "test", monthlyFee("TWD")...)
		_, err := h.client(t).RecurringGenerate(ctx, cliproto.RecurringGenerateRequest{Sync: true})
		h.wantCommandError(t, err, cliproto.CodeSyncNotPaired, 1)
		if v := h.storedVersion(t); v != 1 {
			t.Errorf("ledger_version = %d", v)
		}
	})
}

func TestBatchApplyCommitsEveryOperationOnce(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	f.pair(t)
	old := must[cliproto.TxWriteResult](t)(f.TxAdd(f.ctx, cliproto.TxAddRequest{ID: new("old"), TxInput: lunch()}, online))
	onPost := lunch()
	onPost.AccountID, onPost.PaymentMethod, onPost.SubcategoryID, onPost.MerchantID, onPost.TagIDs = "post", "remit", "cat-food", "family-mart", []string{"work"}
	edited := lunch()
	edited.AmountMilli = dollars(200)
	ops := []cliproto.Operation{
		cliproto.AccountAddRequest{ID: new("post"), Name: "郵局", Kind: "bank", OpeningDate: "2026-11-01", OpeningAmountMilli: 5000},
		cliproto.CategoryAddRequest{ID: new("pets"), Kind: "expense", Name: "寵物"},
		cliproto.SubcategoryAddRequest{ID: new("cat-food"), Category: "寵物", Name: "飼料", Icon: "cookie", Swatch: 2},
		cliproto.MerchantAddRequest{ID: new("family-mart"), Name: "全家"},
		cliproto.TagAddRequest{ID: new("work"), Name: "工作"},
		cliproto.TxAddRequest{ID: new("new"), TxInput: onPost},
		cliproto.TxEditRequest{ID: "old", TxInput: edited},
		cliproto.CashCountAddRequest{ID: new("count"), AccountID: "post", Date: "2026-11-09", ActualAmountMilli: dollars(0)},
		cliproto.OpeningBalanceSetRequest{AccountID: "cash", Date: "2026-11-01", AmountMilli: dollars(500)},
		cliproto.BudgetSetRequest{Budget: cliproto.Budget{TotalMilli: dollars(900), Categories: []cliproto.CategoryBudget{{CategoryID: "pets", LimitMilli: 1000}}}},
		cliproto.RecurringAddRequest{ID: new("fee"), RecurringInput: subscription("TWD"), BackfillPast: true},
		cliproto.AccountEditRequest{ID: "yen", Name: new("日圓活存")},
		cliproto.CategoryEditRequest{ID: "food", Name: new("吃喝")},
		cliproto.SubcategoryArchiveRequest{ID: "snacks"},
		cliproto.MerchantEditRequest{ID: "bic", Name: "電器行"},
		cliproto.TagEditRequest{ID: "trip", Name: "出國"},
	}
	applied := map[cliproto.OperationName]bool{}
	apply := func(ops ...cliproto.Operation) {
		t.Helper()
		for _, r := range must[cliproto.BatchApplyResult](t)(f.BatchApply(f.ctx, cliproto.BatchApplyRequest{Operations: ops}, online)).Results {
			applied[r.Op] = true
		}
	}
	res, err := f.BatchApply(f.ctx, cliproto.BatchApplyRequest{Operations: ops}, withSync)
	data := must[cliproto.BatchApplyResult](t)(res, err)
	if data.LedgerVersion != old.LedgerVersion+1 || data.AppliedCount != len(ops) || len(data.Results) != len(ops) || len(data.ChangedTransactionIDs) != 7 {
		t.Errorf("= %+v", data)
	}
	if keys := f.srv.Keys(); len(keys) != 1 || !res.Sync.Uploaded || res.Sync.Seq != 1 {
		t.Errorf("雲端快照 = %v，要剛好 1 份（%+v）", keys, res.Sync)
	}
	for i, op := range ops {
		if r := data.Results[i]; r.Op != op.Operation() || r.IdempotentReplay {
			t.Errorf("第 %d 筆 = %+v", i+1, r)
		}
		applied[op.Operation()] = true
	}
	tx := must[cliproto.TxGetResult](t)(f.TxGet(f.ctx, cliproto.TxGetRequest{ID: "new"})).Transaction
	if tx.Account.Name != "郵局" || tx.Category.Name != "寵物" || tx.Merchant.Name != "全家" || tx.Tags[0].Name != "工作" {
		t.Errorf("引用同一批的新資料 = %+v", tx)
	}
	post := must[cliproto.AccountDetailResult](t)(f.AccountDetail(f.ctx, cliproto.AccountDetailRequest{ID: "post"}))
	if post.Account.BalanceMilli != 0 {
		t.Errorf("盤點後的餘額 = %d", post.Account.BalanceMilli)
	}

	apply(cliproto.CashCountEditRequest{ID: "count", ActualAmountMilli: dollars(7)}, cliproto.TagEditRequest{ID: "trip", Name: "旅遊"})
	if got := must[cliproto.TxGetResult](t)(f.TxGet(f.ctx, cliproto.TxGetRequest{ID: "count"})).Transaction; *got.ActualAmountMilli != 7000 {
		t.Errorf("修改盤點 = %+v", got)
	}
	apply(cliproto.TxDeleteRequest{ID: "new"}, cliproto.CashCountDeleteRequest{ID: "count"}, cliproto.BudgetClearRequest{}, cliproto.RecurringStopRequest{ID: "fee"},
		cliproto.SubcategoryUnarchiveRequest{ID: "snacks"}, cliproto.SubcategoryEditRequest{ID: "cat-food", Swatch: new(4)},
		cliproto.CategoryArchiveRequest{ID: "pets"}, cliproto.AccountArchiveRequest{ID: "post"})
	apply(cliproto.RecurringResumeRequest{ID: "fee"}, cliproto.CategoryUnarchiveRequest{ID: "pets"}, cliproto.AccountUnarchiveRequest{ID: "post"})
	apply(cliproto.RecurringEditRequest{ID: "fee", RecurringInput: cliproto.RecurringInput{Item: new("年費")}})
	f.wantUnchanged(t, old.LedgerVersion+5)
	if len(applied) != 29 {
		t.Errorf("batch 只套用過 %d 種操作，要 29：%v", len(applied), applied)
	}
}

func TestBatchApplyRollsBackEverythingWhenOneOperationFails(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	before := f.version(t)
	good := cliproto.TxAddRequest{ID: new("good"), TxInput: lunch()}
	bad := lunch()
	bad.SubcategoryID = "nope"
	tooEarly := cliproto.TxInput{Kind: "transfer", Date: "2026-10-01", AccountID: "bank", ToAccountID: "stock", AmountMilli: dollars(1)}
	oversold := cliproto.TxInput{Kind: "investment_sale", Date: "2026-11-06", AccountID: "stock", ToAccountID: "bank", AmountMilli: dollars(600), ToAmountMilli: dollars(600)}
	for name, tc := range map[string]struct {
		op     cliproto.Operation
		code   cliproto.Code
		prefix bool
	}{
		"子類別":      {cliproto.TxAddRequest{TxInput: bad}, cliproto.CodeInvalidSubcategory, true},
		"找不到交易":    {cliproto.TxDeleteRequest{ID: "nope"}, cliproto.CodeNotFound, true},
		"修改的不是盤點":  {cliproto.CashCountEditRequest{ID: "opening-balance-stock", ActualAmountMilli: dollars(1)}, cliproto.CodeUsage, true},
		"同一筆交易":    {cliproto.TxDeleteRequest{ID: "good"}, cliproto.CodeUsage, true},
		"缺少金額":     {cliproto.TxAddRequest{TxInput: cliproto.TxInput{Kind: "expense"}}, cliproto.CodeUsage, true},
		"重複名稱":     {cliproto.TagAddRequest{Name: "旅行"}, cliproto.CodeDuplicateName, true},
		"早於開帳日":    {cliproto.TxAddRequest{TxInput: tooEarly}, cliproto.CodeBeforeOpeningDate, false},
		"缺少修改的 id": {cliproto.TagEditRequest{Name: "x"}, cliproto.CodeUsage, true},
	} {
		_, err := f.BatchApply(f.ctx, cliproto.BatchApplyRequest{Operations: []cliproto.Operation{
			cliproto.TagAddRequest{ID: new("fresh"), Name: "新的"}, good, tc.op,
		}}, online)
		wantCode(t, err, tc.code)
		if got := strings.Contains(err.Error(), "第 3 筆操作（"+string(tc.op.Operation())+"）"); got != tc.prefix {
			t.Errorf("%s 的錯誤 = %v", name, err)
		}
	}
	_, err := f.BatchApply(f.ctx, cliproto.BatchApplyRequest{Operations: []cliproto.Operation{
		cliproto.TxAddRequest{TxInput: oversold}, cliproto.TxAddRequest{TxInput: oversold},
	}}, online)
	f.wantCommandError(t, err, cliproto.CodeInvalidSaleCost, 2)
	_, err = f.BatchApply(f.ctx, cliproto.BatchApplyRequest{Operations: []cliproto.Operation{
		cliproto.AccountAddRequest{ID: new("fund"), Name: "基金", Kind: "investment", SettlementAccountID: "bank", OpeningDate: "2026-11-01", OpeningAmountMilli: 1000},
		cliproto.TxAddRequest{TxInput: cliproto.TxInput{Kind: "investment_sale", Date: "2026-11-06", AccountID: "fund", ToAccountID: "bank", AmountMilli: dollars(1), ToAmountMilli: dollars(1)}},
	}}, online)
	f.wantCommandError(t, err, cliproto.CodeUsage, 2)
	_, err = f.BatchApply(f.ctx, cliproto.BatchApplyRequest{Operations: []cliproto.Operation{good}}, atVersion(before+1))
	f.wantCommandError(t, err, cliproto.CodeVersionConflict, 1)
	_, err = f.BatchApply(f.ctx, cliproto.BatchApplyRequest{}, online)
	f.wantCommandError(t, err, cliproto.CodeUsage, 2)

	for _, raw := range []string{
		`{"operations":[{"op":"tx_erase","input":{"id":"x"}}]}`,
		`{"operations":[{"op":"tx_delete"}]}`,
		`{"operations":[{"op":"tx_delete","input":{"id":"x","force":true}}]}`,
		`{"operations":[{"op":"tx_delete","input":{"id":"x"},"force":true}]}`,
		`{"operation":[]}`,
	} {
		f.stdin = strings.NewReader(raw)
		code, out, errOut := f.run("batch", "apply", "--env", "test", "--json", "--input", "-")
		if env := mustEnvelope(t, code, out, errOut); code != 2 || env.Error.Code != cliproto.CodeUsage {
			t.Errorf("%s = %d %s", raw, code, out)
		}
	}
	f.wantUnchanged(t, before)
	if tags := must[cliproto.TagListResult](t)(f.TagList(f.ctx, cliproto.TagListRequest{})).Tags; len(tags) != 2 {
		t.Errorf("失敗的批次留下標籤：%+v", tags)
	}
	f.wantCommandError(t, errorOf(f.TxGet(f.ctx, cliproto.TxGetRequest{ID: "good"})), cliproto.CodeNotFound, 1)
}

func TestBatchApplyHandlesOneHundredTransactionsAndReplays(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	var req cliproto.BatchApplyRequest
	for i := range 100 {
		in := yenOnCard()
		if i%2 == 0 {
			in = lunch()
		}
		in.Item = fmt.Sprintf("品項 %d", i)
		req.Operations = append(req.Operations, cliproto.TxAddRequest{ID: new(fmt.Sprintf("row-%03d", i)), TxInput: in})
	}
	before := f.version(t)
	data := must[cliproto.BatchApplyResult](t)(f.BatchApply(f.ctx, req, atVersion(before)))
	if data.LedgerVersion != before+1 || data.AppliedCount != 100 || len(data.ChangedTransactionIDs) != 100 || len(f.fetch.asked) != 1 {
		t.Errorf("= v%d，套用 %d 筆，查詢 %v", data.LedgerVersion, data.AppliedCount, f.fetch.asked)
	}
	if txs := must[cliproto.TxListResult](t)(f.TxList(f.ctx, cliproto.TxListRequest{Limit: 200})).Transactions; len(txs) != 100 {
		t.Errorf("帳本有 %d 筆", len(txs))
	}
	again := must[cliproto.BatchApplyResult](t)(f.BatchApply(f.ctx, req, atVersion(before)))
	if again.LedgerVersion != before+1 || again.AppliedCount != 0 || !again.Results[99].IdempotentReplay || len(again.ChangedTransactionIDs) != 0 {
		t.Errorf("整批重送 = v%d，套用 %d 筆", again.LedgerVersion, again.AppliedCount)
	}
	req.Operations = append(req.Operations, cliproto.TagAddRequest{Name: "新的"})
	if mixed := must[cliproto.BatchApplyResult](t)(f.BatchApply(f.ctx, req, online)); mixed.LedgerVersion != before+2 || mixed.AppliedCount != 1 {
		t.Errorf("部分重送 = v%d，套用 %d 筆", mixed.LedgerVersion, mixed.AppliedCount)
	}
}

func TestTxAddWithSyncReportsPartialAndCanBeResent(t *testing.T) {
	t.Parallel()
	f := newCRUD(t)
	f.pair(t)
	f.hook.putErr = errors.New("connection reset")
	req := cliproto.TxAddRequest{ID: new("send-1"), TxInput: lunch()}
	res, err := f.TxAdd(f.ctx, req, withSync)
	if err != nil || res.Outcome != cliproto.OutcomePartial || res.Data.Transaction == nil || res.Sync.Uploaded || res.Error.Code != cliproto.CodeSyncIncomplete || res.Sync.Error.Code != cliproto.CodeSyncFailed {
		t.Fatalf("上傳失敗 = %+v（%v）", res, err)
	}
	f.hook.putErr = nil
	res, err = f.TxAdd(f.ctx, req, withSync)
	if err != nil || res.Outcome != cliproto.OutcomeOK || !res.Data.IdempotentReplay || !res.Sync.Uploaded || res.Data.LedgerVersion != 2 {
		t.Errorf("重送 = %+v（%v）", res, err)
	}

	f.hook.listErr = errors.New("dial tcp: no route")
	_, err = f.TxAdd(f.ctx, cliproto.TxAddRequest{TxInput: lunch()}, withSync)
	f.wantCommandError(t, err, cliproto.CodeSyncFailed, 1)
	f.wantUnchanged(t, 2)
}

func TestAWriteThatCannotBeReadBackIsPartial(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	c := newCLI(deps{
		stdout: &h.stdout, stderr: &h.stderr, now: func() time.Time { return h.now },
		dataDir:   func() (string, error) { return h.dir, nil },
		credStore: func(string) (kuramaisync.CredStore, error) { return h.creds, nil },
	})
	c.env.val, c.json = "test", true
	exit := c.finish(runWrite(context.Background(), c, false, func(version int64) cliproto.TxWriteResult {
		return cliproto.TxWriteResult{LedgerVersion: version}
	}, func(context.Context, *envContext) (cliproto.TxWriteResult, error) {
		return cliproto.TxWriteResult{LedgerVersion: 4, ID: "send-1"}, &readBackError{errors.New("磁碟讀取失敗")}
	}, func(io.Writer, cliproto.TxWriteResult, *cliproto.SyncResult) {}))
	env := mustEnvelope(t, exit, h.stdout.String(), h.stderr.String())
	var data cliproto.TxWriteResult
	if err := json.Unmarshal(env.Data, &data); err != nil || exit != 5 || data.ID != "send-1" || data.Transaction != nil || env.Error.Code != cliproto.CodeInternal {
		t.Errorf("= %d %s（%v）", exit, h.stdout.String(), err)
	}
}

func TestRootHelpListsEveryResource(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	_, out, _ := h.run("help")
	for _, want := range []string{
		"tx get", "tx list", "tx search", "tx add|edit", "tx delete", "tx cash-count add|edit|delete", "tx opening-balance set",
		"account list", "account detail", "account balance", "account add|edit|archive|unarchive", "category list|add|edit|archive|unarchive",
		"subcategory list|add|edit|archive|unarchive", "merchant list|add|edit", "tag list|add|edit", "budget get", "budget set", "budget clear",
		"recurring list|add|edit|stop|resume", "recurring generate", "batch apply",
		"view home", "view overview", "view calendar", "view stats ", "view stats-drill --tab <分頁> --period <期間> [--anchor YYYY-MM|YYYY | --start YYYY-MM-DD --end YYYY-MM-DD]", "view prefill", "snapshot inspect --seq N",
	} {
		if !strings.Contains(out, "\n  "+want) {
			t.Errorf("說明缺少 %q", want)
		}
	}
	if matches, err := filepath.Glob(filepath.Join(h.dir, "*")); err != nil || len(matches) != 0 {
		t.Errorf("help 不得建立檔案：%v（%v）", matches, err)
	}
}
