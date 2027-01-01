package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

func (c *cli) runAccount(ctx context.Context, args []string) error {
	return c.runResource(ctx, "account", args,
		action{"list", c.runAccountList}, action{"detail", c.runAccountDetail}, action{"balance", c.runAccountBalance},
		action{"add", c.runAccountAdd}, action{"edit", c.runAccountEdit},
		action{"archive", c.runAccountArchive}, action{"unarchive", c.runAccountUnarchive})
}

func optionalRef[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}

func protoAccount(a rules.PaymentAccount) cliproto.AccountItem {
	return cliproto.AccountItem{
		ID: a.ID, Name: a.Name, Kind: string(a.Kind), Currency: a.Currency, SettlementAccountID: optionalRef(a.SettlementAccountID),
		Icon: a.Icon, SortOrder: a.SortOrder, Archived: a.Archived,
	}
}

func protoAccountSummary(s view.AccountSummary) cliproto.AccountSummary {
	return cliproto.AccountSummary{AccountItem: protoAccount(s.Account), BalanceMilli: s.Balance, OpeningDate: optionalRef(s.OpeningDate)}
}

func protoAccountSummaries(list []view.AccountSummary) []cliproto.AccountSummary {
	out := make([]cliproto.AccountSummary, len(list))
	for i, s := range list {
		out[i] = protoAccountSummary(s)
	}
	return out
}

func (c *cli) runAccountList(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai account list")
	doSync := addReadSyncFlag(fs)
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	return runRead(ctx, c, *doSync, func(version int64) cliproto.AccountListResult {
		return cliproto.AccountListResult{LedgerVersion: version}
	}, func(ec *envContext) (cliproto.AccountListResult, error) {
		accounts, stamp, err := ec.store.ReadAccounts(ctx)
		return cliproto.AccountListResult{LedgerVersion: stamp.Version, AccountGroups: protoAccountGroups(accounts)}, err
	}, func(w io.Writer, data cliproto.AccountListResult) { printAccounts(w, data.AccountGroups) })
}

func protoAccountGroups(accounts view.AccountsData) cliproto.AccountGroups {
	return cliproto.AccountGroups{
		CashAndBank: protoAccountSummaries(accounts.CashAndBank),
		Foreign:     protoAccountSummaries(accounts.Foreign),
		ICCard:      protoAccountSummaries(accounts.ICCard),
		Investment:  protoAccountSummaries(accounts.Investment),
		Archived:    protoAccountSummaries(accounts.Archived),
	}
}

func printAccounts(w io.Writer, data cliproto.AccountGroups) {
	empty := true
	for _, group := range [][]cliproto.AccountSummary{data.CashAndBank, data.Foreign, data.ICCard, data.Investment, data.Archived} {
		for _, a := range group {
			empty = false
			printAccount(w, a)
		}
	}
	if empty {
		_, _ = fmt.Fprintln(w, "還沒有付款帳戶。")
	}
}

func printAccount(w io.Writer, a cliproto.AccountSummary) {
	suffix := ""
	if a.Archived {
		suffix = " [封存]"
	}
	_, _ = fmt.Fprintf(w, "%s (%s)\t%s\t%s %s%s\n", a.Name, a.ID, rules.AccountKind(a.Kind).Label(), formatMilli(a.BalanceMilli), a.Currency, suffix)
}

func requireAccount(ctx context.Context, store *ledger.Store, id string) error {
	set, err := store.Settings(ctx)
	if err != nil {
		return err
	}
	if _, ok := accountSettings.find(set, id); !ok {
		return notFound(accountSettings.label, id)
	}
	return nil
}

func (c *cli) runAccountDetail(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai account detail")
	id := fs.String("id", "", "付款帳戶 ID（必填）")
	doSync := addReadSyncFlag(fs)
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(*id) == "" {
		return usageErrorf("account detail 必須指定 --id")
	}
	var detail view.AccountDetailData
	return runRead(ctx, c, *doSync, func(version int64) cliproto.AccountDetailResult {
		return cliproto.AccountDetailResult{LedgerVersion: version}
	}, func(ec *envContext) (cliproto.AccountDetailResult, error) {
		var none cliproto.AccountDetailResult
		if err := requireAccount(ctx, ec.store, *id); err != nil {
			return none, err
		}
		res, err := ec.store.ReadAccount(ctx, view.AccountRequest{AccountID: *id})
		if err != nil {
			return none, err
		}
		detail = res.Detail
		summary := protoAccountSummary(detail.Summary)
		data := cliproto.AccountDetailResult{
			LedgerVersion: res.Stamp.Version, Account: &summary, Months: make([]cliproto.AccountMonth, len(detail.MonthGroups)),
		}
		if detail.OpeningRow != nil {
			opening := protoTransaction(*detail.OpeningRow)
			data.OpeningBalance = &opening
		}
		for i, g := range detail.MonthGroups {
			data.Months[i] = cliproto.AccountMonth{Month: g.Month, NetMilli: g.MonthNet, Transactions: protoTransactions(g.Transactions)}
		}
		return data, nil
	}, func(w io.Writer, data cliproto.AccountDetailResult) {
		printAccount(w, *data.Account)
		if detail.OpeningRow != nil {
			printTransactions(w, []view.TransactionView{*detail.OpeningRow})
		}
		for _, g := range detail.MonthGroups {
			_, _ = fmt.Fprintf(w, "%s\t%s %s\n", g.Month, formatMilli(g.MonthNet), data.Account.Currency)
			printTransactions(w, g.Transactions)
		}
	})
}

func (c *cli) runAccountBalance(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai account balance")
	var data cliproto.AccountBalanceResult
	fs.StringVar(&data.AccountID, "id", "", "付款帳戶 ID（必填）")
	fs.StringVar(&data.Date, "date", "", "查詢日 YYYY-MM-DD（必填）")
	fs.Func("mode", "count 是盤點用的帳上餘額，cost 是投資帳戶當天的成本（必填）", func(raw string) error {
		data.Mode = cliproto.BalanceMode(raw)
		if data.Mode != cliproto.BalanceModeCount && data.Mode != cliproto.BalanceModeCost {
			return errors.New("必須是 count 或 cost")
		}
		return nil
	})
	exclude := fs.String("exclude-tx", "", "計算時排除的交易 ID（選填）")
	doSync := addReadSyncFlag(fs)
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(data.AccountID) == "" || data.Date == "" || data.Mode == "" {
		return usageErrorf("account balance 必須指定 --id、--date 與 --mode count|cost")
	}
	if err := checkDateFlag("date", data.Date); err != nil {
		return err
	}
	return runRead(ctx, c, *doSync, func(version int64) cliproto.AccountBalanceResult {
		return cliproto.AccountBalanceResult{LedgerVersion: version, AccountID: data.AccountID, Date: data.Date, Mode: data.Mode}
	}, func(ec *envContext) (cliproto.AccountBalanceResult, error) {
		if err := requireAccount(ctx, ec.store, data.AccountID); err != nil {
			return data, err
		}
		read := ec.store.ReadCountBookBalance
		if data.Mode == cliproto.BalanceModeCost {
			read = ec.store.ReadAccountBalanceAt
		}
		balance, stamp, err := read(ctx, data.AccountID, data.Date, *exclude)
		data.BalanceMilli, data.LedgerVersion = balance, stamp.Version
		return data, err
	}, func(w io.Writer, data cliproto.AccountBalanceResult) {
		_, _ = fmt.Fprintf(w, "%s 在 %s 的帳上餘額（%s）：%s\n", data.AccountID, data.Date, data.Mode, formatMilli(data.BalanceMilli))
	})
}

func (c *cli) writeAccount(ctx context.Context, w *writeFlags, verb string, op cliproto.Operation) error {
	return runOperation(ctx, c, w, op, func(version int64) cliproto.AccountWriteResult {
		return cliproto.AccountWriteResult{LedgerVersion: version}
	}, func(_ context.Context, _ *ledger.Store, done committed, drafted draftedOperation) (cliproto.AccountWriteResult, error) {
		account, _ := accountSettings.find(done.set, drafted.id)
		item := protoAccount(account)
		return cliproto.AccountWriteResult{LedgerVersion: done.version, Account: &item}, nil
	}, func(w io.Writer, data cliproto.AccountWriteResult, sync *cliproto.SyncResult) {
		_, _ = io.WriteString(w, settingText(verb, accountSettings.label, cliproto.NamedRef{ID: data.Account.ID, Name: data.Account.Name}, sync))
	})
}

func (c *cli) runAccountAdd(ctx context.Context, args []string) error {
	var req cliproto.AccountAddRequest
	var opening *int64
	w := c.newWriteFlags("kuramai account add")
	w.optional(&req.ID, "id", "呼叫端指定的付款帳戶 ID（選填）")
	w.text(&req.Name, "name", "付款帳戶名稱（必填）")
	w.text(&req.Kind, "kind", "種類：cash、bank、ic_card 或 investment（必填）")
	w.text(&req.Currency, "currency", "幣別，預設 TWD")
	w.text(&req.SettlementAccountID, "settlement-account", "投資帳戶的交割帳戶 ID（投資帳戶必填）")
	w.text(&req.Icon, "icon", "圖示名稱，預設依種類決定")
	w.optionalNumber(&req.SortOrder, "sort-order", "排列順序，預設排在最後")
	w.text(&req.OpeningDate, "opening-date", "開帳日 YYYY-MM-DD，預設台灣今天")
	w.optionalMilli(&opening, "opening-amount-milli", "期初餘額，千分之一單位的整數，預設 0")
	if err := w.parse(args, &req); err != nil {
		return err
	}
	assign(&req.OpeningAmountMilli, opening)
	return c.writeAccount(ctx, w, "新增", req)
}

func (c *cli) runAccountEdit(ctx context.Context, args []string) error {
	var req cliproto.AccountEditRequest
	w := c.newWriteFlags("kuramai account edit").withTarget(accountSettings.label)
	w.optional(&req.Name, "name", "付款帳戶名稱")
	w.optional(&req.Kind, "kind", "種類（建立後不能修改）")
	w.optional(&req.Currency, "currency", "幣別（建立後不能修改）")
	w.optional(&req.SettlementAccountID, "settlement-account", "交割帳戶 ID（建立後不能修改）")
	w.optional(&req.Icon, "icon", "圖示名稱")
	w.optionalNumber(&req.SortOrder, "sort-order", "排列順序")
	if err := w.parseEdit(args, &req, &req.ID); err != nil {
		return err
	}
	return c.writeAccount(ctx, w, "修改", req)
}

func (c *cli) runAccountArchive(ctx context.Context, args []string) error {
	w := c.newWriteFlags("kuramai account archive").withTarget(accountSettings.label)
	if err := w.parseTarget(args); err != nil {
		return err
	}
	return c.writeAccount(ctx, w, "封存", cliproto.AccountArchiveRequest{ID: w.target})
}

func (c *cli) runAccountUnarchive(ctx context.Context, args []string) error {
	w := c.newWriteFlags("kuramai account unarchive").withTarget(accountSettings.label)
	if err := w.parseTarget(args); err != nil {
		return err
	}
	return c.writeAccount(ctx, w, "取消封存", cliproto.AccountUnarchiveRequest{ID: w.target})
}
