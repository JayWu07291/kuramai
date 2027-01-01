package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/plugins/sqlite"
)

const sqlitePrimaryKeyTaken = 1555

var reservedCategoryIDs = []string{"__total__", "total"}

func checkOperation(op cliproto.Operation) error {
	switch op := op.(type) {
	case cliproto.TxAddRequest:
		return cmp.Or(checkNewID(op.ID, transactionLabel), checkTxInput(op.TxInput, op.SettledHomeAmountMilli))
	case cliproto.TxEditRequest:
		return checkTxInput(op.TxInput, op.SettledHomeAmountMilli.Value)
	case cliproto.CashCountAddRequest:
		if op.ActualAmountMilli == nil {
			return usageErrorf("盤點必須提供 actual_amount_milli")
		}
		return cmp.Or(checkNewID(op.ID, transactionLabel), requireFields(field{"account_id", op.AccountID}, field{"date", op.Date}))
	case cliproto.OpeningBalanceSetRequest:
		if op.AmountMilli == nil {
			return usageErrorf("期初餘額必須提供 amount_milli")
		}
		return requireFields(field{"account_id", op.AccountID}, field{"date", op.Date})
	case cliproto.AccountAddRequest:
		return cmp.Or(checkNewID(op.ID, accountSettings.label), requireFields(field{"kind", op.Kind}, field{"name", op.Name}))
	case cliproto.CategoryAddRequest:
		return cmp.Or(checkNewID(op.ID, categorySettings.label), checkCategoryID(op.ID), requireFields(field{"kind", op.Kind}, field{"name", op.Name}))
	case cliproto.SubcategoryAddRequest:
		_, _, err := parseNewSubcategory(op)
		return cmp.Or(err, checkNewID(op.ID, subcategorySettings.label))
	case cliproto.MerchantAddRequest:
		return cmp.Or(checkNewID(op.ID, merchantSettings.label), requireFields(field{"name", op.Name}))
	case cliproto.MerchantEditRequest:
		return requireFields(field{"name", op.Name})
	case cliproto.TagAddRequest:
		return cmp.Or(checkNewID(op.ID, tagSettings.label), requireFields(field{"name", op.Name}))
	case cliproto.TagEditRequest:
		return requireFields(field{"name", op.Name})
	case cliproto.BudgetSetRequest:
		return checkBudget(op)
	case cliproto.RecurringAddRequest:
		if op.Kind == nil || op.AmountMilli == nil {
			return usageErrorf("新增定期交易必須提供 kind 與 amount_milli")
		}
		return cmp.Or(checkNewID(op.ID, recurringSettings.label), checkRecurringKind(op.Kind), checkCurrency(op.Currency))
	case cliproto.RecurringEditRequest:
		return cmp.Or(checkRecurringKind(op.Kind), checkCurrency(op.Currency))
	}
	return nil
}

type field struct{ name, value string }

func requireFields(fields ...field) error {
	for _, f := range fields {
		if strings.TrimSpace(f.value) == "" {
			return usageErrorf("必須提供 %s", f.name)
		}
	}
	return nil
}

func checkCategoryID(id *string) error {
	if id != nil && slices.Contains(reservedCategoryIDs, *id) {
		return &rules.InputError{Code: rules.CodeInvalidName, Message: fmt.Sprintf("主類別的 id 不得使用每月總預算專用的 %q", *id)}
	}
	return nil
}

func checkCurrency(currency *string) error {
	if currency != nil && !slices.Contains(rules.Currencies, *currency) {
		return &rules.InputError{Code: rules.CodeUnsupportedCurrency, Message: fmt.Sprintf("不支援幣別 %q，要用付款帳戶的幣別時請省略 currency", *currency)}
	}
	return nil
}

func checkTxInput(in cliproto.TxInput, settled *int64) error {
	expense, income := in.Kind == cliproto.TxKindExpense, in.Kind == cliproto.TxKindIncome
	twoAmounts := in.Kind == cliproto.TxKindExchange || in.Kind == cliproto.TxKindInvestmentSale
	transfer := in.Kind == cliproto.TxKindTransfer || twoAmounts
	switch {
	case !expense && !income && !transfer:
		return usageErrorf("kind 只接受 expense、income、transfer、exchange 或 investment_sale，收到 %q", in.Kind)
	case in.AmountMilli == nil:
		return usageErrorf("交易必須提供 amount_milli")
	case twoAmounts && in.ToAmountMilli == nil:
		return usageErrorf("kind=%s 的交易必須提供 to_amount_milli", in.Kind)
	}
	if err := checkCurrency(in.Currency); err != nil {
		return err
	}
	for _, f := range []struct {
		name        string
		used, given bool
	}{
		{"to_account_id", transfer, in.ToAccountID != ""},
		{"to_amount_milli", transfer, in.ToAmountMilli != nil},
		{"subcategory_id", !transfer, in.SubcategoryID != ""},
		{"merchant_id", !transfer, in.MerchantID != ""},
		{"currency", !transfer, in.Currency != nil},
		{"settled_home_amount_milli", !transfer, settled != nil},
		{"payment_method", expense, in.PaymentMethod != ""},
		{"home_amount_milli", expense, in.HomeAmountMilli != nil},
	} {
		if f.given && !f.used {
			return usageErrorf("kind=%s 的交易不使用 %s", in.Kind, f.name)
		}
	}
	return nil
}

func checkRecurringKind(kind *string) error {
	if kind == nil || slices.Contains([]string{cliproto.TxKindExpense, cliproto.TxKindIncome, cliproto.TxKindTransfer}, *kind) {
		return nil
	}
	return usageErrorf("定期交易的 kind 只接受 expense、income 或 transfer，收到 %q", *kind)
}

func checkBudget(req cliproto.BudgetSetRequest) error {
	if req.TotalMilli == nil {
		return usageErrorf("預算必須提供 total_milli")
	}
	if *req.TotalMilli <= 0 {
		return &rules.InputError{Code: rules.CodeInvalidBudget, Message: "每月總預算必須大於 0，要清除預算請改用 budget clear"}
	}
	seen := map[string]bool{}
	for _, c := range req.Categories {
		if seen[c.CategoryID] {
			return usageErrorf("主類別 %q 的預算重複指定", c.CategoryID)
		}
		seen[c.CategoryID] = true
	}
	return nil
}

func (d *draft) apply(ctx context.Context, op cliproto.Operation) (draftedOperation, error) {
	switch op := op.(type) {
	case cliproto.TxAddRequest:
		e, err := d.entry(op.TxInput, op.SettledHomeAmountMilli)
		if err != nil {
			return draftedOperation{}, err
		}
		return d.addTransaction(ctx, op.ID, e)
	case cliproto.TxEditRequest:
		return d.editTransaction(ctx, op)
	case cliproto.TxDeleteRequest:
		return d.deleteTransaction(ctx, op.ID, "")
	case cliproto.CashCountAddRequest:
		return d.addTransaction(ctx, op.ID, rules.CashCount{Date: op.Date, PaymentAccountID: op.AccountID, ActualAmount: *op.ActualAmountMilli})
	case cliproto.CashCountEditRequest:
		return d.editCashCount(ctx, op)
	case cliproto.CashCountDeleteRequest:
		return d.deleteTransaction(ctx, op.ID, rules.KindCashCount)
	case cliproto.OpeningBalanceSetRequest:
		return d.setOpeningBalance(ctx, op)
	case cliproto.BudgetSetRequest:
		return draftedOperation{}, d.setBudget(op)
	case cliproto.BudgetClearRequest:
		return draftedOperation{}, d.saveBudget(rules.Budget{})
	}
	return d.applySetting(op)
}

func (d *draft) applySetting(op cliproto.Operation) (draftedOperation, error) {
	switch op := op.(type) {
	case cliproto.AccountAddRequest:
		return d.addAccount(op)
	case cliproto.AccountEditRequest:
		return editSetting(d, accountSettings, op.ID, func(a *rules.PaymentAccount) error {
			assign(&a.Name, op.Name)
			assign(&a.Kind, (*rules.AccountKind)(op.Kind))
			assign(&a.Currency, op.Currency)
			assign(&a.SettlementAccountID, op.SettlementAccountID)
			assign(&a.Icon, op.Icon)
			assign(&a.SortOrder, op.SortOrder)
			return nil
		})
	case cliproto.AccountArchiveRequest:
		return d.setAccountArchived(op.ID, true)
	case cliproto.AccountUnarchiveRequest:
		return d.setAccountArchived(op.ID, false)
	case cliproto.CategoryAddRequest:
		return d.addCategory(op)
	case cliproto.CategoryEditRequest:
		return editSetting(d, categorySettings, op.ID, func(c *rules.Category) error {
			assign(&c.Kind, (*rules.Kind)(op.Kind))
			assign(&c.Name, op.Name)
			assign(&c.Icon, op.Icon)
			assign(&c.SortOrder, op.SortOrder)
			return nil
		})
	case cliproto.CategoryArchiveRequest:
		return d.setCategoryArchived(op.ID, true)
	case cliproto.CategoryUnarchiveRequest:
		return d.setCategoryArchived(op.ID, false)
	case cliproto.SubcategoryAddRequest:
		return d.addSubcategory(op)
	case cliproto.SubcategoryEditRequest:
		return d.editSubcategory(op)
	case cliproto.SubcategoryArchiveRequest:
		return d.setSubcategoryArchived(op.ID, true)
	case cliproto.SubcategoryUnarchiveRequest:
		return d.setSubcategoryArchived(op.ID, false)
	case cliproto.MerchantAddRequest:
		return addSetting(d, merchantSettings, op.ID, func(id string) (rules.Merchant, error) { return rules.Merchant{ID: id, Name: op.Name}, nil })
	case cliproto.MerchantEditRequest:
		return editSetting(d, merchantSettings, op.ID, func(m *rules.Merchant) error {
			m.Name = op.Name
			return nil
		})
	case cliproto.TagAddRequest:
		return addSetting(d, tagSettings, op.ID, func(id string) (rules.Tag, error) { return rules.Tag{ID: id, Name: op.Name}, nil })
	case cliproto.TagEditRequest:
		return editSetting(d, tagSettings, op.ID, func(t *rules.Tag) error {
			t.Name = op.Name
			return nil
		})
	case cliproto.RecurringAddRequest:
		return d.addRecurring(op)
	case cliproto.RecurringEditRequest:
		return editSetting(d, recurringSettings, op.ID, func(r *rules.RecurringRule) error {
			next, err := d.recurringRule(*r, op.RecurringInput)
			*r = next
			return err
		})
	case cliproto.RecurringStopRequest:
		return d.stopRecurring(op.ID)
	case cliproto.RecurringResumeRequest:
		return d.resumeRecurring(op.ID)
	}
	return draftedOperation{}, fmt.Errorf("不支援的操作 %T", op)
}

type committed struct {
	version int64
	txIDs   []string
	set     rules.Settings
}

func (c *cli) commitDraft(ctx context.Context, store *ledger.Store, w *writeFlags, apply func(*draft) error) (committed, error) {
	d, err := c.newDraft(ctx, store, w.rates.ManualRates)
	if err != nil {
		return committed{}, err
	}
	err = apply(d)
	done := committed{version: d.version, txIDs: []string{}, set: d.set}
	if err == nil && len(d.changes) == 0 {
		return done, nil
	}
	expected := *w.expected
	if err := cmp.Or(expected.matches(d.version), err); err != nil {
		return committed{}, err
	}
	if d.bound && expected.version == nil {
		expected.version = &d.version
	}
	res, err := c.commitWithRates(ctx, store, &expected, d.changes, *w.rates)
	var sqlErr *sqlite.Error
	if errors.As(err, &sqlErr) && sqlErr.ExtendedCode == sqlitePrimaryKeyTaken && strings.Contains(sqlErr.Message, "transactions.id") {
		return committed{}, conflictError{"交易 ID 已經用在刪除過的交易，請換一個 ID"}
	}
	if err != nil {
		return committed{}, err
	}
	done.version, done.txIDs = res.LedgerVersion, append(done.txIDs, res.TxIDs...)
	return done, nil
}

func runOperation[T any](
	ctx context.Context,
	c *cli,
	w *writeFlags,
	op cliproto.Operation,
	unchanged func(version int64) T,
	view func(context.Context, *ledger.Store, committed, draftedOperation) (T, error),
	text func(io.Writer, T, *cliproto.SyncResult),
) error {
	if err := checkOperation(op); err != nil {
		return err
	}
	return runWrite(ctx, c, *w.sync, unchanged, func(ctx context.Context, ec *envContext) (T, error) {
		var drafted draftedOperation
		done, err := c.commitDraft(ctx, ec.store, w, func(d *draft) (err error) {
			drafted, err = d.apply(ctx, op)
			return err
		})
		if err != nil {
			var none T
			return none, err
		}
		data, err := view(context.WithoutCancel(ctx), ec.store, done, drafted)
		if err != nil {
			return data, &readBackError{err}
		}
		return data, nil
	}, text)
}

func (c *cli) runBatchApply(ctx context.Context, args []string) error {
	var req cliproto.BatchApplyRequest
	w := c.newWriteFlags("kuramai batch apply").withRates()
	if err := w.parse(args, &req); err != nil {
		return err
	}
	if len(req.Operations) == 0 {
		return usageErrorf("operations 至少要有 1 筆操作")
	}
	at := func(i int, err error) error {
		if err == nil {
			return nil
		}
		return fmt.Errorf("第 %d 筆操作（%s）：%w", i+1, req.Operations[i].Operation(), err)
	}
	for i, op := range req.Operations {
		if err := checkOperation(op); err != nil {
			return at(i, err)
		}
	}
	return runWrite(ctx, c, *w.sync, func(version int64) cliproto.BatchApplyResult {
		return cliproto.BatchApplyResult{LedgerVersion: version, Results: []cliproto.OperationResult{}, ChangedTransactionIDs: []string{}}
	}, func(ctx context.Context, ec *envContext) (cliproto.BatchApplyResult, error) {
		var data cliproto.BatchApplyResult
		done, err := c.commitDraft(ctx, ec.store, w, func(d *draft) error {
			for i, op := range req.Operations {
				drafted, err := d.apply(ctx, op)
				if err != nil {
					return at(i, err)
				}
				if drafted.replay == nil {
					data.AppliedCount++
				}
				data.Results = append(data.Results, cliproto.OperationResult{Op: op.Operation(), ID: drafted.id, IdempotentReplay: drafted.replay != nil})
			}
			return nil
		})
		data.LedgerVersion, data.ChangedTransactionIDs = done.version, done.txIDs
		return data, err
	}, func(w io.Writer, data cliproto.BatchApplyResult, sync *cliproto.SyncResult) {
		_, _ = fmt.Fprintf(w, "已套用 %d 筆操作（共 %d 筆），%s。\n", data.AppliedCount, len(data.Results), uploadStatus(sync))
	})
}

func settingText(verb, label string, item cliproto.NamedRef, sync *cliproto.SyncResult) string {
	return fmt.Sprintf("已%s%s %s（id=%s），%s。\n", verb, label, strings.TrimSpace(item.Name), item.ID, uploadStatus(sync))
}
