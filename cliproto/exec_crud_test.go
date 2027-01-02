package cliproto

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func batchOf(t *testing.T, ops ...Operation) string {
	t.Helper()
	raw, err := json.Marshal(BatchApplyRequest{Operations: ops})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestEveryOperationSurvivesTheWireFormat(t *testing.T) {
	t.Parallel()
	if len(operationDecoders) != 29 {
		t.Errorf("batch 支援 %d 種操作，要 29", len(operationDecoders))
	}
	for name, decode := range operationDecoders {
		op, err := decode(json.RawMessage(`{}`))
		if err != nil || op.Operation() != name {
			t.Errorf("%s 解成 %T（%v）", name, op, err)
			continue
		}
		var back BatchApplyRequest
		if err := json.Unmarshal([]byte(batchOf(t, op)), &back); err != nil || !reflect.DeepEqual(back.Operations, []Operation{op}) {
			t.Errorf("%s 來回一次後 = %+v（%v）", name, back, err)
		}
	}
	full := []Operation{
		TxAddRequest{ID: new("a"), TxInput: TxInput{Kind: TxKindExpense, Date: "2026-11-05", AmountMilli: new(int64(1)), TagIDs: []string{"t"}}, SettledHomeAmountMilli: new(int64(0))},
		TxEditRequest{ID: "a", TxInput: TxInput{Kind: TxKindExpense, Currency: new("")}, SettledHomeAmountMilli: SetInt64(0)},
		TxEditRequest{ID: "a", TxInput: TxInput{Kind: TxKindIncome}, SettledHomeAmountMilli: ClearInt64()},
		RecurringEditRequest{ID: "r", RecurringInput: RecurringInput{TagIDs: []string{}, MonthDays: []int{1}}},
		BudgetSetRequest{Budget: Budget{TotalMilli: new(int64(5)), Categories: []CategoryBudget{{CategoryID: "food", LimitMilli: 2}}}},
	}
	var back BatchApplyRequest
	if err := json.Unmarshal([]byte(batchOf(t, full...)), &back); err != nil || !reflect.DeepEqual(back.Operations, full) {
		t.Errorf("來回一次後 = %+v（%v）", back, err)
	}
	if err := json.Unmarshal([]byte(`{"operations":[{"op":"budget_clear"}]}`), &back); err != nil || !reflect.DeepEqual(back.Operations, []Operation{BudgetClearRequest{}}) {
		t.Errorf("budget_clear 可以省略 input：%+v（%v）", back, err)
	}
}

func TestBatchApplyRejectsNilOperationsBeforeRunning(t *testing.T) {
	t.Parallel()
	for name, op := range map[string]Operation{"沒有型別": nil, "有型別的指標": (*TxAddRequest)(nil), "沒有欄位的操作": (*BudgetClearRequest)(nil)} {
		r := &stubRunner{}
		_, err := stubClient(t, r).BatchApply(context.Background(), BatchApplyRequest{Operations: []Operation{BudgetClearRequest{}, op}}, RatedWriteOptions{})
		if err == nil || !strings.Contains(err.Error(), "第 2 筆操作是 nil") || r.got.Args != nil {
			t.Errorf("%s = %v，執行了 %v", name, err, r.got.Args)
		}
	}
	if raw := batchOf(t, &TxDeleteRequest{ID: "x"}); raw != `{"operations":[{"op":"tx_delete","input":{"id":"x"}}]}` {
		t.Errorf("非 nil 的指標 = %s", raw)
	}
}

func TestTxEditSettlementHasThreeStatesOnTheWire(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]OptionalInt64{
		`{"id":"a"}`: {},
		`{"id":"a","settled_home_amount_milli":null}`: ClearInt64(),
		`{"id":"a","settled_home_amount_milli":0}`:    SetInt64(0),
		`{"id":"a","settled_home_amount_milli":-5}`:   SetInt64(-5),
	} {
		op, err := decodeOperation[TxEditRequest](json.RawMessage(raw))
		if err != nil || !reflect.DeepEqual(op.(TxEditRequest).SettledHomeAmountMilli, want) {
			t.Errorf("%s 解成 %+v（%v）", raw, op, err)
			continue
		}
		if sent := strings.Contains(batchOf(t, op), "settled_home_amount_milli"); sent != want.Set {
			t.Errorf("%s 送出時帶欄位 = %t", raw, sent)
		}
	}
	for _, raw := range []string{`1.5`, `"5"`, `{}`} {
		if _, err := decodeOperation[TxEditRequest](json.RawMessage(`{"settled_home_amount_milli":` + raw + `}`)); err == nil {
			t.Errorf("%s 應拒絕", raw)
		}
	}
}

func TestWriteMethodsBuildTheirCommands(t *testing.T) {
	t.Parallel()
	ctx, version := context.Background(), int64(4)
	plain := WriteOptions{Sync: true, ExpectedVersion: &version}
	rated := RatedWriteOptions{WriteOptions: plain, RateOptions: RateOptions{Offline: true, Rates: []RateOverride{{RateQuery: RateQuery{Currency: "JPY", Date: "2026-11-05"}, Rate: 0.21}}}}
	plainArgs := []string{"--sync", "--expected-version=4"}
	ratedArgs := append(slices.Clone(plainArgs), "--offline", "--rate=JPY:2026-11-05=0.21")
	input := []string{"--input", "-"}
	for command, tc := range map[string]struct {
		call func(*Client) error
		args []string
	}{
		"tx get --id=x --sync": {func(c *Client) error { _, err := c.TxGet(ctx, TxGetRequest{ID: "x", Sync: true}); return err }, nil},
		"tx list --sync --month=2026-11 --from=a --to=b --kind=expense --account=c --category=d --subcategory=e --merchant=f --tag=g --pending-fill=true --is-estimate=false --include-opening --limit=3 --offset=4": {func(c *Client) error {
			_, err := c.TxList(ctx, TxListRequest{Sync: true, Month: "2026-11", From: "a", To: "b", Kind: "expense", AccountID: "c", CategoryID: "d", SubcategoryID: "e",
				MerchantID: "f", TagID: "g", PendingFill: new(true), IsEstimate: new(false), IncludeOpening: true, Limit: 3, Offset: 4})
			return err
		}, nil},
		"tx search --query=q --limit=2": {func(c *Client) error { _, err := c.TxSearch(ctx, TxSearchRequest{Query: "q", Limit: 2}); return err }, nil},
		"tx add":                        {func(c *Client) error { _, err := c.TxAdd(ctx, TxAddRequest{}, rated); return err }, slices.Concat(ratedArgs, input)},
		"tx edit":                       {func(c *Client) error { _, err := c.TxEdit(ctx, TxEditRequest{ID: "x"}, rated); return err }, slices.Concat(ratedArgs, input)},
		"tx delete --id=x":              {func(c *Client) error { _, err := c.TxDelete(ctx, TxDeleteRequest{ID: "x"}, rated); return err }, ratedArgs},
		"tx cash-count add":             {func(c *Client) error { _, err := c.CashCountAdd(ctx, CashCountAddRequest{}, rated); return err }, slices.Concat(ratedArgs, input)},
		"tx cash-count edit":            {func(c *Client) error { _, err := c.CashCountEdit(ctx, CashCountEditRequest{}, rated); return err }, slices.Concat(ratedArgs, input)},
		"tx cash-count delete --id=x": {func(c *Client) error {
			_, err := c.CashCountDelete(ctx, CashCountDeleteRequest{ID: "x"}, rated)
			return err
		}, ratedArgs},
		"tx opening-balance set": {func(c *Client) error {
			_, err := c.OpeningBalanceSet(ctx, OpeningBalanceSetRequest{}, rated)
			return err
		}, slices.Concat(ratedArgs, input)},
		"account balance --id=x --date=d --mode=count --exclude-tx=t": {func(c *Client) error {
			_, err := c.AccountBalance(ctx, AccountBalanceRequest{ID: "x", Date: "d", Mode: BalanceModeCount, ExcludeTx: "t"})
			return err
		}, nil},
		"account archive --id=x": {func(c *Client) error {
			_, err := c.AccountArchive(ctx, AccountArchiveRequest{ID: "x"}, plain)
			return err
		}, plainArgs},
		"category edit":        {func(c *Client) error { _, err := c.CategoryEdit(ctx, CategoryEditRequest{}, plain); return err }, slices.Concat(plainArgs, input)},
		"budget get --month=m": {func(c *Client) error { _, err := c.BudgetGet(ctx, BudgetGetRequest{Month: "m"}); return err }, nil},
		"budget clear":         {func(c *Client) error { _, err := c.BudgetClear(ctx, plain); return err }, plainArgs},
		"recurring resume --id=x": {func(c *Client) error {
			_, err := c.RecurringResume(ctx, RecurringResumeRequest{ID: "x"}, rated)
			return err
		}, ratedArgs},
		"recurring generate --today=d --sync": {func(c *Client) error {
			_, err := c.RecurringGenerate(ctx, RecurringGenerateRequest{Today: "d", Sync: true})
			return err
		}, nil},
		"batch apply": {func(c *Client) error { _, err := c.BatchApply(ctx, BatchApplyRequest{}, rated); return err }, slices.Concat(ratedArgs, input)},
	} {
		r := &stubRunner{stdout: `{"protocol_version":2,"outcome":"ok","sync":null,"error":null,"data":{}}`}
		if err := tc.call(stubClient(t, r)); err != nil {
			t.Errorf("%s：%v", command, err)
		}
		if want := slices.Concat([]string{"--env", "test", "--json"}, strings.Fields(command), tc.args); !slices.Equal(r.got.Args, want) {
			t.Errorf("引數 = %v\n要 %v", r.got.Args, want)
		}
	}
}

func TestClientManagesTheLedgerThroughTheCompiledExecutable(t *testing.T) {
	t.Parallel()
	runner := newScopedRunner(buildKuramaiWithCredStore(t, nil))
	runner.useDataDir(t)
	client := stubClient(t, runner)
	ctx, local := context.Background(), WriteOptions{}
	offline := RatedWriteOptions{RateOptions: RateOptions{Offline: true}}
	check := func(what string, err error, ok bool, got any) {
		t.Helper()
		if err != nil || !ok {
			t.Fatalf("%s = %+v（%v）", what, got, err)
		}
	}

	bank, err := client.AccountAdd(ctx, AccountAddRequest{ID: new("bank"), Name: "銀行「主」", Kind: "bank", OpeningDate: "2026-11-01", OpeningAmountMilli: 1000000}, local)
	check("AccountAdd", err, bank.Data.LedgerVersion == 1 && bank.Data.Account.ID == "bank", bank)
	cash, err := client.AccountAdd(ctx, AccountAddRequest{ID: new("cash"), Name: "現金", Kind: "cash", OpeningDate: "2026-11-01"}, local)
	check("AccountAdd", err, cash.Data.LedgerVersion == 2, cash)
	renamed, err := client.AccountEdit(ctx, AccountEditRequest{ID: "cash", Name: new("皮夾")}, local)
	check("AccountEdit", err, renamed.Data.Account.Name == "皮夾", renamed)

	lunch := TxAddRequest{ID: new("send-1"), TxInput: TxInput{Kind: TxKindExpense, Date: "2026-11-05", Item: "拉麵", SubcategoryID: "lunch", AccountID: "bank", AmountMilli: new(int64(180000))}}
	added, err := client.TxAdd(ctx, lunch, offline)
	check("TxAdd", err, !added.Data.IdempotentReplay && added.Data.Transaction != nil && added.Data.LedgerVersion == 4, added)
	replayed, err := client.TxAdd(ctx, lunch, offline)
	check("重送 TxAdd", err, replayed.Data.IdempotentReplay && replayed.Data.LedgerVersion == 4, replayed)
	lunch.AmountMilli = new(int64(1))
	_, err = client.TxAdd(ctx, lunch, offline)
	wantExit(t, err, CodeVersionConflict, ExitError)

	abroad := TxInput{Kind: TxKindExpense, Date: "2026-11-05", SubcategoryID: "lunch", AccountID: "bank", Currency: new("JPY"), AmountMilli: new(int64(1000000))}
	pending, err := client.TxEdit(ctx, TxEditRequest{ID: "send-1", TxInput: abroad}, offline)
	check("離線 TxEdit", err, pending.Data.Transaction.PendingFill, pending)
	settled, err := client.TxEdit(ctx, TxEditRequest{ID: "send-1", TxInput: abroad, SettledHomeAmountMilli: SetInt64(212000)}, offline)
	check("核銷 TxEdit", err, !settled.Data.Transaction.IsEstimate && settled.Data.Transaction.SubcatAmountMilli == 212000, settled)
	_, err = client.TxGet(ctx, TxGetRequest{ID: "nope"})
	wantExit(t, err, CodeNotFound, ExitError)

	batch, err := client.BatchApply(ctx, BatchApplyRequest{Operations: []Operation{
		MerchantAddRequest{ID: new("shop"), Name: "全家"},
		CashCountAddRequest{ID: new("count"), AccountID: "cash", Date: "2026-11-06", ActualAmountMilli: new(int64(5000))},
		TxAddRequest{TxInput: TxInput{Kind: TxKindTransfer, Date: "2026-11-05", AccountID: "bank", ToAccountID: "cash", AmountMilli: new(int64(8000))}},
		RecurringAddRequest{ID: new("fee"), RecurringInput: RecurringInput{Kind: new("expense"), SubcategoryID: new("subscriptions"), AccountID: new("bank"),
			AmountMilli: new(int64(100000)), Freq: new("monthly"), MonthDays: []int{5}, StartDate: new("2026-10-01")}},
	}}, offline)
	if wantExit(t, err, CodeBeforeOpeningDate, ExitUsage); batch.Data.AppliedCount != 0 {
		t.Errorf("整批失敗 = %+v", batch)
	}
	merchants, err := client.MerchantList(ctx, MerchantListRequest{})
	check("MerchantList", err, len(merchants.Data.Merchants) == 0 && merchants.Data.LedgerVersion == 6, merchants)
	batch, err = client.BatchApply(ctx, BatchApplyRequest{Operations: []Operation{
		MerchantAddRequest{ID: new("shop"), Name: "全家"},
		CashCountAddRequest{ID: new("count"), AccountID: "cash", Date: "2026-11-06", ActualAmountMilli: new(int64(5000))},
		RecurringAddRequest{ID: new("fee"), RecurringInput: RecurringInput{Kind: new("expense"), SubcategoryID: new("subscriptions"), AccountID: new("bank"),
			AmountMilli: new(int64(100000)), Freq: new("monthly"), MonthDays: []int{5}, StartDate: new("2026-11-01")}},
	}}, offline)
	check("BatchApply", err, batch.Data.LedgerVersion == 7 && batch.Data.AppliedCount == 3 && batch.Data.Results[1].ID == "count", batch)

	generated, err := client.RecurringGenerate(ctx, RecurringGenerateRequest{Today: "2026-12-31"})
	check("RecurringGenerate", err, generated.Data.GeneratedCount == 2 && generated.Data.LedgerVersion == 8, generated)
	recurring, err := client.RecurringList(ctx, RecurringListRequest{})
	check("RecurringList", err, len(recurring.Data.Recurring) == 1 && recurring.Data.Recurring[0].GeneratedCount == 2, recurring)
	budget, err := client.BudgetSet(ctx, BudgetSetRequest{Budget: Budget{TotalMilli: new(int64(500000))}}, local)
	check("BudgetSet", err, *budget.Data.Budget.TotalMilli == 500000, budget)
	status, err := client.BudgetGet(ctx, BudgetGetRequest{Month: "2026-11"})
	check("BudgetGet", err, status.Data.TotalSpentMilli == 307000 && status.Data.Categories != nil, status)
	detail, err := client.AccountDetail(ctx, AccountDetailRequest{ID: "bank"})
	check("AccountDetail", err, detail.Data.Account.BalanceMilli == 588000 && len(detail.Data.Months) == 2, detail)
	tag, err := client.TagAdd(ctx, TagAddRequest{Name: "旅行"}, local)
	check("TagAdd", err, tag.Data.Tag.Name == "旅行", tag)
	deleted, err := client.TxDelete(ctx, TxDeleteRequest{ID: "send-1"}, offline)
	check("TxDelete", err, slices.Equal(deleted.Data.ChangedTransactionIDs, []string{"send-1"}), deleted)
	_, err = client.AccountAdd(ctx, AccountAddRequest{Name: "外幣", Kind: "bank"}, WriteOptions{Sync: true})
	wantExit(t, err, CodeSyncNotPaired, ExitError)
}
