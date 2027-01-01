package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/reconcile"
	"github.com/JayWu07291/kuramai/rules"
)

var (
	statementFormats = []string{cliproto.StatementFormatJSON, cliproto.StatementFormatCSV, cliproto.StatementFormatPDF}
	reconcileActions = []string{
		cliproto.ReconcileActionMatch, cliproto.ReconcileActionAdjustAmount, cliproto.ReconcileActionSettleFX,
		cliproto.ReconcileActionBackfill, cliproto.ReconcileActionIgnore,
	}
)

func (c *cli) runReconcile(ctx context.Context, args []string) error {
	return c.runResource(ctx, "reconcile", args,
		action{"start", c.runReconcileStart}, action{"show", c.runReconcileShow}, action{"resolve", c.runReconcileResolve},
		action{"refresh", c.runReconcileRefresh}, action{"commit", c.runReconcileCommit}, action{"abort", c.runReconcileAbort},
		action{"nickname", c.runNickname}, action{"profile", c.runProfile}, action{"password", c.runPassword})
}

func (c *cli) openReconcileStore() (*reconcile.Store, error) {
	dir, err := c.d.dataDir()
	if err != nil {
		return nil, err
	}
	return reconcile.OpenStore(dir, reconcile.Env(c.env.val))
}

func addAccountFlag(fs *flag.FlagSet) *string {
	return fs.String("account", "", "要對帳的付款帳戶 ID（必填）")
}

func (c *cli) parseRequired(fs *flag.FlagSet, args []string, names ...string) error {
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	for _, name := range names {
		if strings.TrimSpace(fs.Lookup(name).Value.String()) == "" {
			return usageErrorf("%s 必須指定 --%s", strings.TrimPrefix(fs.Name(), "kuramai "), name)
		}
	}
	return nil
}

func (c *cli) readSecret(flagName, label string) (string, error) {
	piped, err := c.readStdinText()
	if err != nil {
		return "", err
	}
	secret := strings.TrimRight(piped, "\r\n")
	if secret == "" {
		return "", usageErrorf("%s 必須從標準輸入提供%s", flagName, label)
	}
	return secret, nil
}

type accountLedger struct {
	reconcile.LedgerState
	settings rules.Settings
}

func readAccountLedger(ctx context.Context, store *ledger.Store, accountID string) (accountLedger, error) {
	if err := requireAccount(ctx, store, accountID); err != nil {
		return accountLedger{}, err
	}
	res, err := store.ReadAccount(ctx, view.AccountRequest{AccountID: accountID})
	if err != nil {
		return accountLedger{}, err
	}
	l := accountLedger{settings: res.Settings}
	l.Version, l.Accounts = res.Stamp.Version, map[string]rules.PaymentAccount{}
	for _, a := range res.Settings.PaymentAccounts {
		l.Accounts[a.ID] = a
	}
	l.Account = l.Accounts[accountID]
	if res.Detail.OpeningRow != nil {
		l.Rows = append(l.Rows, res.Detail.OpeningRow.Row)
	}
	for _, g := range res.Detail.MonthGroups {
		for _, tx := range g.Transactions {
			l.Rows = append(l.Rows, tx.Row)
		}
	}
	return l, nil
}

func (l accountLedger) checkNewTx(t *reconcile.NewTx) error {
	if t == nil {
		return nil
	}
	d := &draft{set: l.settings}
	if _, ok := subcategorySettings.find(d.set, t.SubcategoryID); !ok && t.SubcategoryID != "" {
		return &rules.InputError{Code: rules.CodeInvalidSubcategory, Message: fmt.Sprintf("找不到子類別 %q", t.SubcategoryID)}
	}
	return cmp.Or(
		d.checkSelectable(t.SubcategoryID),
		d.checkArchived(references{}, references{[]string{l.Account.ID, t.OtherAccountID}, t.SubcategoryID}),
	)
}

func (l accountLedger) fillDefaultItem(t *reconcile.NewTx) {
	if t == nil || strings.TrimSpace(t.Item) != "" {
		return
	}
	if sub, ok := subcategorySettings.find(l.settings, t.SubcategoryID); ok {
		t.Item = sub.Name
	}
}

func settleHome(entry rules.Entry, homeMilli int64) (rules.Entry, error) {
	switch e := entry.(type) {
	case rules.Expense:
		e.SettledHomeAmount = &homeMilli
		return e, nil
	case rules.Income:
		e.SettledHomeAmount = &homeMilli
		return e, nil
	}
	return nil, fmt.Errorf("%w：只有支出和收入可以核銷估算金額", reconcile.ErrInvalidResolution)
}

type statementSource struct {
	file          string
	format        string
	profileID     string
	accountID     string
	passwordStdin bool
	savedPassword bool
}

func (s *statementSource) addFlags(fs *flag.FlagSet) {
	fs.StringVar(&s.file, "file", "", "對帳單檔案路徑（必填）")
	fs.StringVar(&s.profileID, "profile", "", "對帳單設定檔 ID（csv 和 pdf 必填）")
	fs.BoolVar(&s.passwordStdin, "password-stdin", false, "從標準輸入讀取 PDF 密碼")
	fs.BoolVar(&s.savedPassword, "use-saved-password", false, "使用保存在 Windows DPAPI 的 PDF 密碼")
}

func (s *statementSource) check() error {
	switch {
	case s.format != "" && !slices.Contains(statementFormats, s.format):
		return usageErrorf("--format 只接受 json、csv 或 pdf，收到 %q", s.format)
	case s.profileID == "" && s.format != "" && s.format != cliproto.StatementFormatJSON:
		return usageErrorf("%s 對帳單必須用 --profile 指定設定檔", s.format)
	case s.passwordStdin && s.savedPassword:
		return usageErrorf("--password-stdin 不得與 --use-saved-password 同時傳入")
	}
	return nil
}

func (s *statementSource) checkProfile(p reconcile.Profile) error {
	switch {
	case s.accountID != "" && s.profileID != "" && p.AccountID != s.accountID:
		return usageErrorf("設定檔 %q 屬於付款帳戶 %q，不是 %q", p.ID, p.AccountID, s.accountID)
	case s.format != "" && s.format != string(p.Format):
		return usageErrorf("設定檔 %q 的格式是 %s，不是 --format 指定的 %s", p.ID, p.Format, s.format)
	case (s.passwordStdin || s.savedPassword) && p.Format != reconcile.FormatPDF:
		return usageErrorf("只有 PDF 對帳單使用密碼，這份對帳單的格式是 %s", p.Format)
	}
	return nil
}

func (c *cli) readStatement(store *reconcile.Store, src statementSource) (reconcile.Statement, reconcile.Profile, error) {
	var none reconcile.Statement
	if err := src.check(); err != nil {
		return none, reconcile.Profile{}, err
	}
	profile := reconcile.Profile{AccountID: src.accountID, Format: reconcile.FormatJSON}
	if src.profileID != "" {
		var err error
		if profile, err = store.Profile(src.profileID); err != nil {
			return none, profile, err
		}
	}
	if err := src.checkProfile(profile); err != nil {
		return none, profile, err
	}
	raw, err := readBounded(src.file, "對帳單檔案", reconcile.MaxStatementBytes)
	if err != nil {
		return none, profile, err
	}
	password, err := c.pdfPassword(store, src)
	if err != nil {
		return none, profile, err
	}
	var statement reconcile.Statement
	if src.profileID == "" {
		statement, err = reconcile.ParseJSON(raw)
	} else {
		statement, err = reconcile.ParseStatement(raw, profile, password)
	}
	if errors.Is(err, reconcile.ErrIncorrectPassword) && password == "" {
		err = &codedError{cliproto.CodePDFPasswordRequired, errors.New("這份 PDF 對帳單有密碼，要用 --password-stdin 提供，或先用 reconcile password set 保存後改用 --use-saved-password")}
	}
	return statement, profile, withFallbackCode(cliproto.CodeInvalidStatement, err)
}

func (c *cli) pdfPassword(store *reconcile.Store, src statementSource) (string, error) {
	switch {
	case src.passwordStdin:
		return c.readSecret("--password-stdin", " PDF 密碼")
	case src.savedPassword:
		passwords, err := c.passwordStore(store)
		if err != nil {
			return "", err
		}
		password, _, err := passwords.Get(src.profileID)
		return password, withFallbackCode(cliproto.CodeSavedPasswordUnreadable, err)
	}
	return "", nil
}

func summaryOf[T any](lines []T, at func(T) (date string, amount int64)) cliproto.StatementSummary {
	out := cliproto.StatementSummary{LineCount: len(lines)}
	var first, last string
	for _, line := range lines {
		date, amount := at(line)
		if first == "" || date < first {
			first = date
		}
		last = max(last, date)
		if amount > 0 {
			out.InflowMilli += amount
		} else {
			out.OutflowMilli -= amount
		}
	}
	out.FirstDate, out.LastDate = optionalRef(first), optionalRef(last)
	return out
}

func protoStatementLine(l reconcile.SanitizedLine) cliproto.StatementLine {
	return cliproto.StatementLine{
		Date: l.Date, Description: l.Description, CounterpartyNickname: optionalRef(l.CounterpartyNickname), AmountMilli: l.AmountMilli,
		Currency: l.Currency, BalanceAfterMilli: l.BalanceAfterMilli, Note: optionalRef(l.Note),
		OrigCurrency: optionalRef(l.OrigCurrency), OrigAmountMilli: l.OrigAmountMilli,
	}
}

func protoDecision(r *reconcile.Resolution) *cliproto.ReconcileDecision {
	if r == nil {
		return nil
	}
	out := &cliproto.ReconcileDecision{Action: string(r.Action), TxID: r.TxID}
	if r.Action == reconcile.ActionAddTx {
		out.Action, out.TxID, out.BackfillTxID = cliproto.ReconcileActionBackfill, "", r.TxID
	}
	if t := r.NewTx; t != nil {
		out.NewTx = &cliproto.ReconcileNewTx{
			Kind: string(t.Kind), Date: t.Date, Item: t.Item, Note: t.Note, SubcategoryID: t.SubcategoryID, MerchantID: t.MerchantID,
			PaymentMethod: string(t.PaymentMethod), UseOriginalCurrency: t.UseOriginalCurrency,
			OtherAccountID: t.OtherAccountID, OtherAmountMilli: t.OtherAmountMilli, TagIDs: t.TagIDs,
		}
	}
	return out
}

func resolutionInput(r cliproto.ReconcileResolution) reconcile.ResolutionInput {
	out := reconcile.ResolutionInput{Action: reconcile.Action(r.Action), TxID: r.TxID}
	if r.Action == cliproto.ReconcileActionBackfill {
		out.Action = reconcile.ActionAddTx
	}
	if t := r.NewTx; t != nil {
		out.NewTx = &reconcile.NewTx{
			Kind: rules.Kind(t.Kind), Date: t.Date, Item: t.Item, Note: t.Note, SubcategoryID: t.SubcategoryID, MerchantID: t.MerchantID,
			PaymentMethod: rules.PaymentMethod(t.PaymentMethod), UseOriginalCurrency: t.UseOriginalCurrency,
			OtherAccountID: t.OtherAccountID, OtherAmountMilli: t.OtherAmountMilli, TagIDs: t.TagIDs,
		}
	}
	return out
}

func protoCounts(s reconcile.Session) cliproto.ReconcileCounts {
	out := cliproto.ReconcileCounts{Total: len(s.Items), AlreadyCommitted: s.AlreadyCommitted}
	for _, it := range s.Items {
		switch it.Status {
		case reconcile.StatusMatchedAuto:
			out.MatchedAuto++
		case reconcile.StatusPending:
			out.Pending++
		case reconcile.StatusResolved:
			out.Resolved++
		case reconcile.StatusIgnored:
			out.Ignored++
		}
		if it.Invalidated {
			out.Invalidated++
		}
	}
	return out
}

func protoSession(s reconcile.Session) cliproto.ReconcileSessionResult {
	out := cliproto.ReconcileSessionResult{
		LedgerVersion: s.LedgerVersion, SessionID: s.SessionID, Revision: s.Revision, RevisionID: s.RevisionID, AccountID: s.AccountID,
		ProfileID: optionalRef(s.ProfileID), CreatedAt: s.CreatedAt, EndingDate: optionalRef(s.EndingDate), EndingBalanceMilli: s.EndingBalanceMilli,
		StatementSummary: summaryOf(s.Items, func(it reconcile.SessionItem) (string, int64) { return it.Line.Date, it.Line.AmountMilli }),
		Counts:           protoCounts(s), Items: make([]cliproto.ReconcileItem, len(s.Items)),
	}
	for i, it := range s.Items {
		out.Items[i] = cliproto.ReconcileItem{
			ID: it.ID, Status: string(it.Status), Invalidated: it.Invalidated, Line: protoStatementLine(it.Line),
			CandidateTxIDs: append([]string{}, it.CandidateTxIDs...), ExactTxIDs: append([]string{}, it.ExactTxIDs...),
			Resolution: protoDecision(it.Resolution),
		}
	}
	return out
}

func unchangedSession(version int64) cliproto.ReconcileSessionResult {
	return cliproto.ReconcileSessionResult{LedgerVersion: version, Items: []cliproto.ReconcileItem{}}
}

var reconcileStatusLabels = map[string]string{
	cliproto.ReconcileStatusMatchedAuto: "自動配對", cliproto.ReconcileStatusPending: "待確認",
	cliproto.ReconcileStatusResolved: "已決定", cliproto.ReconcileStatusIgnored: "忽略",
}

func printSession(w io.Writer, s cliproto.ReconcileSessionResult) {
	_, _ = fmt.Fprintf(w, "對帳 %s（付款帳戶 %s，revision_id=%s，帳本版本 %d）\n", s.SessionID, s.AccountID, s.RevisionID, s.LedgerVersion)
	_, _ = fmt.Fprintf(w, "明細 %d 筆：自動配對 %d、已決定 %d、忽略 %d、待確認 %d（其中 %d 筆要重新決定）；另有 %d 筆先前已對過帳。\n",
		s.Counts.Total, s.Counts.MatchedAuto, s.Counts.Resolved, s.Counts.Ignored, s.Counts.Pending, s.Counts.Invalidated, s.Counts.AlreadyCommitted)
	if s.EndingDate != nil && s.EndingBalanceMilli != nil {
		_, _ = fmt.Fprintf(w, "期末餘額 %s：%s\n", *s.EndingDate, formatMilli(*s.EndingBalanceMilli))
	}
	for _, it := range s.Items {
		decision := ""
		switch {
		case it.Resolution != nil:
			decision = strings.TrimSpace(it.Resolution.Action + " " + it.Resolution.TxID + it.Resolution.BackfillTxID)
		case len(it.CandidateTxIDs) > 0:
			decision = "候選：" + strings.Join(it.CandidateTxIDs, "、")
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", it.ID, statementLineText(it.Line), reconcileStatusLabels[it.Status], decision)
	}
}

func statementLineText(l cliproto.StatementLine) string {
	return fmt.Sprintf("%s\t%s %s\t%s", l.Date, formatMilli(l.AmountMilli), l.Currency, l.Description)
}

func (c *cli) runReconcileStart(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai reconcile start")
	account := addAccountFlag(fs)
	var src statementSource
	src.addFlags(fs)
	fs.StringVar(&src.format, "format", "", "對帳單格式 json、csv 或 pdf（選填，預設依設定檔，沒有設定檔時是 json）")
	showUnmapped := fs.Bool("show-unmapped", false, "在本機列出還沒有對象暱稱的真實姓名（預設只回報人數）")
	doSync := addReadSyncFlag(fs)
	if err := c.parseRequired(fs, args, "account", "file"); err != nil {
		return err
	}
	src.accountID = *account
	store, err := c.openReconcileStore()
	if err != nil {
		return err
	}
	if _, err := store.Session(*account); err == nil {
		return reconcile.ErrSessionExists
	} else if !errors.Is(err, reconcile.ErrSessionNotFound) {
		return err
	}
	if _, err := store.Nicknames(); err != nil {
		return err
	}
	if _, err := store.History(*account); err != nil {
		return err
	}
	statement, profile, err := c.readStatement(store, src)
	if err != nil {
		return err
	}
	return runRead(ctx, c, *doSync, unchangedSession, func(ec *envContext) (cliproto.ReconcileSessionResult, error) {
		l, err := readAccountLedger(ctx, ec.store, *account)
		if err != nil {
			return cliproto.ReconcileSessionResult{}, err
		}
		session, err := store.StartSession(reconcile.StartInput{Statement: statement, Profile: profile, Ledger: l.LedgerState, Now: c.d.now()})
		if *showUnmapped {
			err = revealUnmapped(err)
		}
		return protoSession(session), withFallbackCode(cliproto.CodeInvalidStatement, err)
	}, printSession)
}

func (c *cli) runReconcileShow(_ context.Context, args []string) error {
	fs := c.newFlagSet("kuramai reconcile show")
	account := addAccountFlag(fs)
	if err := c.parseRequired(fs, args, "account"); err != nil {
		return err
	}
	store, err := c.openReconcileStore()
	if err != nil {
		return err
	}
	session, err := store.Session(*account)
	if err != nil {
		return err
	}
	data := protoSession(session)
	c.emit(result{data: data, text: func(w io.Writer) { printSession(w, data) }})
	return nil
}

func checkResolutions(req cliproto.ReconcileResolveRequest) error {
	if len(req.Resolutions) == 0 {
		return usageErrorf("resolutions 至少要有 1 個決定")
	}
	seen := map[string]bool{}
	for i, r := range req.Resolutions {
		needsTx := slices.Contains([]string{cliproto.ReconcileActionMatch, cliproto.ReconcileActionAdjustAmount, cliproto.ReconcileActionSettleFX}, r.Action)
		backfill := r.Action == cliproto.ReconcileActionBackfill
		switch {
		case r.ItemID == "":
			return usageErrorf("第 %d 個決定缺少 item_id", i+1)
		case seen[r.ItemID]:
			return usageErrorf("明細 %q 有 2 個決定", r.ItemID)
		case !slices.Contains(reconcileActions, r.Action):
			return usageErrorf("第 %d 個決定的 action 只接受 %s，收到 %q。要改變決定時，直接送出新的決定", i+1, strings.Join(reconcileActions, "、"), r.Action)
		case needsTx != (r.TxID != ""):
			return usageErrorf("第 %d 個決定：match、adjust_amount 和 settle_fx 必須提供 tx_id，其他決定不使用 tx_id", i+1)
		case backfill != (r.NewTx != nil):
			return usageErrorf("第 %d 個決定：backfill 必須提供 new_tx，其他決定不使用 new_tx", i+1)
		}
		seen[r.ItemID] = true
	}
	return nil
}

func (c *cli) runReconcileResolve(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai reconcile resolve")
	account := addAccountFlag(fs)
	in := c.addInputFlag(fs)
	if err := c.parseRequired(fs, args, "account", "input"); err != nil {
		return err
	}
	var req cliproto.ReconcileResolveRequest
	if err := in.read(&req); err != nil {
		return err
	}
	if err := checkResolutions(req); err != nil {
		return err
	}
	store, err := c.openReconcileStore()
	if err != nil {
		return err
	}
	session, err := expectedSession(store, *account, &req.SessionID, &req.RevisionID)
	if err != nil {
		return err
	}
	return runRead(ctx, c, false, unchangedSession, func(ec *envContext) (cliproto.ReconcileSessionResult, error) {
		l, err := readAccountLedger(ctx, ec.store, *account)
		if err != nil {
			return cliproto.ReconcileSessionResult{}, err
		}
		next, err := resolveAll(store, l, session, req)
		return protoSession(next), c.explainStaleSession(err, *account)
	}, printSession)
}

func resolveAll(store *reconcile.Store, l accountLedger, session reconcile.Session, req cliproto.ReconcileResolveRequest) (reconcile.Session, error) {
	inputs := make([]reconcile.ResolutionInput, len(req.Resolutions))
	for i, r := range req.Resolutions {
		at := func(err error) error { return fmt.Errorf("第 %d 個決定（%s）：%w", i+1, r.ItemID, err) }
		if !slices.ContainsFunc(session.Items, func(it reconcile.SessionItem) bool { return it.ID == r.ItemID }) {
			return session, at(reconcile.ErrItemNotFound)
		}
		inputs[i] = resolutionInput(r)
		if err := l.checkNewTx(inputs[i].NewTx); err != nil {
			return session, at(err)
		}
		l.fillDefaultItem(inputs[i].NewTx)
	}
	sessionID, revisionID := req.SessionID, req.RevisionID
	for i, in := range inputs {
		in.ExpectedSessionID, in.ExpectedRevisionID = sessionID, revisionID
		next, err := store.ResolveItem(l.LedgerState, req.Resolutions[i].ItemID, in)
		if err != nil {
			err = fmt.Errorf("第 %d 個決定（%s）：%w", i+1, req.Resolutions[i].ItemID, err)
			if i == 0 {
				return session, err
			}
			data := protoSession(session)
			return session, &partialError{
				result: result{data: data, text: func(w io.Writer) { printSession(w, data) }},
				err:    fmt.Errorf("前 %d 個決定已經存好，其餘沒有存。%w", i, err),
				notice: "請用新的 revision_id 送出還沒存的決定。",
			}
		}
		session, sessionID, revisionID = next, next.SessionID, next.RevisionID
	}
	return session, nil
}

func expectedSession(store *reconcile.Store, accountID string, sessionID, revisionID *string) (reconcile.Session, error) {
	session, err := store.Session(accountID)
	if err != nil {
		return session, err
	}
	if sessionID != nil && *sessionID != session.SessionID || revisionID != nil && *revisionID != session.RevisionID {
		return session, reconcile.ErrSessionConflict
	}
	return session, nil
}

func (c *cli) explainStaleSession(err error, accountID string) error {
	if !errors.Is(err, reconcile.ErrStaleSession) && !errors.Is(err, view.ErrVersionConflict) {
		return err
	}
	return conflictError{fmt.Sprintf("帳本在這次對帳開始後改變過。請先執行 kuramai reconcile refresh --env %s --account %s 重新比對", c.env.val, accountID)}
}

func (c *cli) runReconcileRefresh(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai reconcile refresh")
	account := addAccountFlag(fs)
	doSync := addReadSyncFlag(fs)
	if err := c.parseRequired(fs, args, "account"); err != nil {
		return err
	}
	store, err := c.openReconcileStore()
	if err != nil {
		return err
	}
	if _, err := store.Session(*account); err != nil {
		return err
	}
	return runRead(ctx, c, *doSync, unchangedSession, func(ec *envContext) (cliproto.ReconcileSessionResult, error) {
		l, err := readAccountLedger(ctx, ec.store, *account)
		if err != nil {
			return cliproto.ReconcileSessionResult{}, err
		}
		session, err := store.RefreshSession(l.LedgerState)
		return protoSession(session), err
	}, printSession)
}

func (c *cli) runReconcileAbort(_ context.Context, args []string) error {
	fs := c.newFlagSet("kuramai reconcile abort")
	account := addAccountFlag(fs)
	if err := c.parseRequired(fs, args, "account"); err != nil {
		return err
	}
	store, err := c.openReconcileStore()
	if err != nil {
		return err
	}
	if err := store.AbortSession(*account); err != nil {
		return err
	}
	c.emit(result{data: cliproto.ReconcileAbortResult{AccountID: *account}, text: func(w io.Writer) {
		_, _ = fmt.Fprintf(w, "已放棄付款帳戶 %s 進行中的對帳，帳本沒有變更。\n", *account)
	}})
	return nil
}

type unclosedSessionError struct {
	err       error
	accountID string
	txIDs     []string
}

func (e *unclosedSessionError) Error() string {
	return "帳本已經寫入，但對帳紀錄沒有存好，不得重複提交：" + e.err.Error()
}

func (e *unclosedSessionError) Unwrap() error { return e.err }

func (e *unclosedSessionError) notice(env string, syncing bool) string {
	advice := fmt.Sprintf("請執行 kuramai reconcile refresh --env %s --account %s 重新比對。逐筆檢查待確認的明細，已經寫入的交易用 match 配對，不得再補記一次，最後提交才會存好對帳紀錄。", env, e.accountID)
	if len(e.txIDs) > 0 {
		advice = fmt.Sprintf("請先用 kuramai tx get 檢查已經寫入的交易：%s。", strings.Join(e.txIDs, "、")) + advice
	}
	if syncing {
		advice += fmt.Sprintf("快照還沒有上傳，另外要執行 kuramai sync --env %s。", env)
	}
	return advice
}

type reconcileCommit struct {
	accountID            string
	sessionID            *string
	revisionID           *string
	allowBalanceMismatch bool
	rates                *rateOptions
}

func (c *cli) runReconcileCommit(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai reconcile commit")
	var req reconcileCommit
	fs.StringVar(&req.accountID, "account", "", "要對帳的付款帳戶 ID（必填）")
	for name, dst := range map[string]**string{"expected-session": &req.sessionID, "expected-revision": &req.revisionID} {
		fs.Func(name, "預期的 "+strings.TrimPrefix(name, "expected-")+"_id，不符時不寫入（選填）", func(raw string) error {
			*dst = &raw
			return nil
		})
	}
	fs.BoolVar(&req.allowBalanceMismatch, "allow-balance-mismatch", false, "餘額斷言不符時仍然提交")
	req.rates = addRateFlags(fs)
	doSync := fs.Bool("sync", false, "提交前先從 R2 拉取，提交後上傳（不補算外幣）")
	if err := c.parseRequired(fs, args, "account"); err != nil {
		return err
	}
	store, err := c.openReconcileStore()
	if err != nil {
		return err
	}
	started, err := expectedSession(store, req.accountID, req.sessionID, req.revisionID)
	if err != nil {
		return err
	}
	return runWrite(ctx, c, *doSync, func(version int64) cliproto.ReconcileCommitResult {
		return cliproto.ReconcileCommitResult{LedgerVersion: version, AccountID: req.accountID, ChangedTransactionIDs: []string{}}
	}, func(ctx context.Context, ec *envContext) (cliproto.ReconcileCommitResult, error) {
		data, err := c.commitSession(ctx, ec.store, store, started, req)
		return data, c.explainStaleSession(err, req.accountID)
	}, printReconcileCommit)
}

func (c *cli) commitSession(ctx context.Context, store *ledger.Store, drafts *reconcile.Store, started reconcile.Session, req reconcileCommit) (cliproto.ReconcileCommitResult, error) {
	return retryWithRates(ctx, c, *req.rates, func(known rules.Rates) (cliproto.ReconcileCommitResult, error) {
		var data cliproto.ReconcileCommitResult
		err := drafts.WithLock(func(locked reconcile.LockedStore) error {
			var err error
			data, err = c.commitLocked(ctx, store, locked, started, req, known)
			return err
		})
		return data, err
	})
}

func (c *cli) commitLocked(ctx context.Context, store *ledger.Store, drafts reconcile.LockedStore, started reconcile.Session, req reconcileCommit, known rules.Rates) (cliproto.ReconcileCommitResult, error) {
	var none cliproto.ReconcileCommitResult
	session, err := drafts.Session(req.accountID)
	if err != nil {
		return none, err
	}
	if session.SessionID != started.SessionID || session.RevisionID != started.RevisionID {
		return none, reconcile.ErrSessionConflict
	}
	l, err := readAccountLedger(ctx, store, req.accountID)
	if err != nil {
		return none, err
	}
	if l.Version != session.LedgerVersion {
		return none, reconcile.ErrStaleSession
	}
	for _, it := range session.Items {
		if it.Resolution == nil {
			continue
		}
		if err := l.checkNewTx(it.Resolution.NewTx); err != nil {
			return none, fmt.Errorf("明細 %s：%w", it.ID, err)
		}
	}
	names, err := drafts.Nicknames()
	if err != nil {
		return none, err
	}
	opts := reconcile.CommitOptions{Now: c.d.now(), AllowBalanceMismatch: req.allowBalanceMismatch, SettleHome: settleHome, Nicknames: &names}
	changes, err := session.BuildCommitChanges(l.LedgerState, opts)
	if err != nil {
		return none, err
	}
	balance, err := session.CheckBalanceAssertion(l.LedgerState, opts)
	if err != nil {
		return none, err
	}
	res, err := store.CommitAtVersion(ctx, changes, opts.Now, known, session.LedgerVersion)
	if err != nil {
		return none, err
	}
	data := cliproto.ReconcileCommitResult{
		LedgerVersion: res.LedgerVersion, AccountID: session.AccountID, SessionID: session.SessionID,
		ChangedTransactionIDs: append([]string{}, res.TxIDs...), Counts: protoCounts(session),
	}
	if balance != nil && !balance.Matched {
		data.BalanceMismatch = protoBalanceMismatch(*balance)
	}
	if err := drafts.CommitSession(session, opts.Now); err != nil {
		return data, &unclosedSessionError{err, session.AccountID, data.ChangedTransactionIDs}
	}
	data.SessionClosed = true
	return data, nil
}

func printReconcileCommit(w io.Writer, data cliproto.ReconcileCommitResult, sync *cliproto.SyncResult) {
	_, _ = fmt.Fprintf(w, "已提交付款帳戶 %s 的對帳：%d 筆明細，異動 %d 筆交易（帳本版本 %d），%s。\n",
		data.AccountID, data.Counts.Total, len(data.ChangedTransactionIDs), data.LedgerVersion, uploadStatus(sync))
	if m := data.BalanceMismatch; m != nil {
		_, _ = fmt.Fprintf(w, "餘額斷言不符：%s 的期末餘額是 %s，帳上餘額是 %s。\n", m.EndingDate, formatMilli(m.ExpectedMilli), formatMilli(m.ComputedMilli))
	}
}
