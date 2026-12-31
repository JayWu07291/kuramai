package reconcile

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

var reRevisionID = regexp.MustCompile(`^[0-9a-f]{32}$`)

type StartInput struct {
	Statement Statement
	Profile   Profile
	Ledger    LedgerState
	Now       time.Time
}

type SettleHome func(entry rules.Entry, homeMilli int64) (rules.Entry, error)

type CommitOptions struct {
	Now                  time.Time
	AllowBalanceMismatch bool
	SettleHome           SettleHome
	Nicknames            *NicknameConfig
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

type sanitizedStatement struct {
	Statement
	lines []sanitizedLine
}

func (in StartInput) sanitized(names NicknameConfig) (sanitizedStatement, error) {
	statement, err := in.Statement.forAccount(in.Ledger.Account)
	if err != nil {
		return sanitizedStatement{}, err
	}
	masker, err := pseudonymizerFor(names, in.Profile.CounterpartyPatterns)
	if err != nil {
		return sanitizedStatement{}, err
	}
	lines, err := sanitize(statement.Lines, masker)
	return sanitizedStatement{statement, lines}, err
}

func pseudonymizerFor(names NicknameConfig, patterns []string) (pseudonymizer, error) {
	compiled, err := compilePatterns(patterns)
	if err != nil {
		return pseudonymizer{}, err
	}
	return newPseudonymizer(names, compiled)
}

func newSession(env Env, in StartInput, statement sanitizedStatement, history History) (Session, error) {
	all, err := fingerprints(statement.AccountID, statement.lines)
	if err != nil {
		return Session{}, err
	}
	fresh, err := withoutCommitted(all, history)
	if err != nil {
		return Session{}, err
	}
	s := Session{
		SchemaVersion: schemaVersion, Env: env, SessionID: newID(), Revision: 1, AccountID: statement.AccountID,
		ProfileID: in.Profile.ID, CounterpartyPatterns: slices.Clone(in.Profile.CounterpartyPatterns),
		LedgerVersion: in.Ledger.Version, LedgerDigest: in.Ledger.digest(), CreatedAt: in.Now.UTC(), DateWindowDays: in.Profile.dateWindowDays(),
		EndingDate: statement.EndingDate, EndingBalanceMilli: statement.EndingBalanceMilli,
		AlreadyCommitted: len(all) - len(fresh), Items: make([]SessionItem, len(fresh)),
	}
	for i, line := range fresh {
		s.Items[i] = SessionItem{ID: fmt.Sprintf("line-%03d", i+1), Line: line, Status: StatusPending}
	}
	newMatcher(in.Ledger, s.DateWindowDays, history.reconciledTxIDs()).autoMatch(s.Items)
	return s.sealed(), nil
}

func (s Session) validate() error {
	if s.SessionID == "" || s.Revision < 1 || !reRevisionID.MatchString(s.RevisionID) || s.DateWindowDays < 0 || (s.EndingBalanceMilli == nil) != (s.EndingDate == "") || s.EndingDate != "" && !validDate(s.EndingDate) {
		return errors.New("對帳草稿的內容無效")
	}
	if _, err := compilePatterns(s.CounterpartyPatterns); err != nil {
		return err
	}
	ids, fingerprints, txIDs := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for i, it := range s.Items {
		valid := it.ID != "" && !ids[it.ID] && reDigest.MatchString(it.Line.Fingerprint) && !fingerprints[it.Line.Fingerprint] && validDate(it.Line.Date)
		ids[it.ID], fingerprints[it.Line.Fingerprint] = true, true
		if !valid || !it.consistent() {
			return fmt.Errorf("對帳草稿第 %d 筆明細的內容無效", i+1)
		}
		if it.Resolution == nil || it.Resolution.TxID == "" {
			continue
		}
		if txIDs[it.Resolution.TxID] {
			return fmt.Errorf("對帳草稿第 %d 筆明細和別的明細配對到同一筆交易", i+1)
		}
		txIDs[it.Resolution.TxID] = true
	}
	if s.DecisionDigest != s.decisions() {
		return errors.New("對帳草稿的決定和它的摘要不同")
	}
	return nil
}

func (it SessionItem) consistent() bool {
	r := it.Resolution
	switch it.Status {
	case StatusPending:
		return r == nil && it.Target == nil && it.Expected == nil
	case StatusIgnored:
		return r != nil && r.Action == ActionIgnore && r.TxID == "" && r.NewTx == nil && it.Target == nil && it.Expected == nil
	case StatusMatchedAuto, StatusResolved:
	default:
		return false
	}
	if r == nil || r.TxID == "" || it.Expected == nil || it.Expected.AccountDelta != it.Line.AmountMilli {
		return false
	}
	switch r.Action {
	case ActionAddTx:
		return it.Status == StatusResolved && r.NewTx != nil && it.Target == nil
	case ActionMatch:
		return r.NewTx == nil && it.Target != nil
	case ActionAdjustAmount, ActionSettleFX:
		return it.Status == StatusResolved && r.NewTx == nil && it.Target != nil
	}
	return false
}

func (s Session) clone() Session {
	s.Items = slices.Clone(s.Items)
	return s
}

func (s Session) next() Session {
	s.Revision++
	return s.sealed()
}

func (s Session) sealed() Session {
	var id [16]byte
	_, _ = rand.Read(id[:])
	s.RevisionID, s.DecisionDigest = hex.EncodeToString(id[:]), s.decisions()
	return s
}

func (s Session) decisions() string {
	type decided struct {
		ID          string
		Fingerprint string
		Status      ItemStatus
		Resolution  *Resolution
		Target      *TxSnapshot
		Expected    *TxSnapshot
	}
	out := make([]decided, len(s.Items))
	for i, it := range s.Items {
		out[i] = decided{it.ID, it.Line.Fingerprint, it.Status, it.Resolution, it.Target, it.Expected}
	}
	return digestOf(out)
}

func (s Session) sameRevision(other Session) bool {
	return s.SessionID == other.SessionID && s.Revision == other.Revision && s.RevisionID == other.RevisionID &&
		s.DecisionDigest == other.DecisionDigest && s.DecisionDigest == other.decisions()
}

func (in ResolutionInput) checkExpected(s Session) error {
	if in.ExpectedSessionID == "" || in.ExpectedRevisionID == "" || in.ExpectedSessionID != s.SessionID || in.ExpectedRevisionID != s.RevisionID {
		return ErrSessionConflict
	}
	return nil
}

func (s Session) checkLedger(l LedgerState) error {
	if l.Account.ID != s.AccountID {
		return errors.New("帳本資料和這次對帳的付款帳戶不同")
	}
	if l.Version != s.LedgerVersion || l.digest() != s.LedgerDigest {
		return ErrStaleSession
	}
	return nil
}

func (s Session) resolve(itemID string, in ResolutionInput, l LedgerState, history History, names NicknameConfig) (Session, error) {
	if err := in.checkExpected(s); err != nil {
		return Session{}, err
	}
	if err := s.checkLedger(l); err != nil {
		return Session{}, err
	}
	at := slices.IndexFunc(s.Items, func(it SessionItem) bool { return it.ID == itemID })
	if at < 0 {
		return Session{}, ErrItemNotFound
	}
	out := s.clone()
	item := &out.Items[at]
	var r Resolution
	switch in.Action {
	case ActionIgnore:
		r = Resolution{Action: ActionIgnore}
	case ActionAddTx:
		if in.NewTx == nil {
			return Session{}, invalidResolution("新增交易要有交易內容")
		}
		masker, err := pseudonymizerFor(names, s.CounterpartyPatterns)
		if err != nil {
			return Session{}, err
		}
		tx, err := in.NewTx.sanitized(masker)
		if err != nil {
			return Session{}, err
		}
		r = Resolution{Action: ActionAddTx, TxID: newID(), NewTx: &tx}
	default:
		r = Resolution{Action: in.Action, TxID: in.TxID}
	}
	used := usedTxIDs(out.Items, func(it SessionItem) bool { return it.ID != itemID })
	if r.TxID != "" && used[r.TxID] {
		return Session{}, invalidResolution("這筆交易已經配對到另一筆明細")
	}
	m := newMatcher(l, s.DateWindowDays, history.reconciledTxIDs())
	decided, err := m.decide(item.Line, r, l, nil, s.CreatedAt)
	if err != nil {
		return Session{}, err
	}
	item.CandidateTxIDs, item.ExactTxIDs = m.candidates(item.Line, used), m.exactIDs(item.Line, used)
	item.Status, item.Resolution, item.Invalidated = StatusResolved, &r, false
	item.Target, item.Expected = decided.target, decided.expected
	if r.Action == ActionIgnore {
		item.Status = StatusIgnored
	}
	m.refreshCandidates(out.Items)
	return out.next(), nil
}

func entryWithAmount(row rules.TransactionRow, account rules.PaymentAccount, delta int64, settle SettleHome) (rules.Entry, error) {
	decoded, err := rules.DecodeRow(row, account.Currency)
	if err != nil {
		return nil, err
	}
	foreign := row.OrigCurrency != account.Currency
	switch e := decoded.(type) {
	case rules.Expense:
		home := rules.Signed(rules.KindExpense, delta)
		if foreign && e.PaymentMethod != rules.MethodEPay {
			return settle(e, home)
		}
		if foreign {
			e.HomeAmount = home
		} else {
			e.Amount = home
		}
		return e, nil
	case rules.Income:
		home := rules.Signed(rules.KindIncome, delta)
		if foreign {
			return settle(e, home)
		}
		e.Amount = home
		return e, nil
	case rules.Transfer:
		switch {
		case e.FromAccountID == account.ID:
			e.Amount = -delta
		case row.ToOrigAmount != nil:
			e.ToAmount = delta
		default:
			e.Amount = delta
		}
		return e, nil
	}
	return nil, invalidResolution("只有支出、收入和轉帳可以改金額")
}

func (t NewTx) sanitized(masker pseudonymizer) (NewTx, error) {
	item, note := masker.apply(t.Item, false), masker.apply(t.Note, false)
	if err := unmappedError(slices.Concat(item.unmapped, note.unmapped)); err != nil {
		return NewTx{}, err
	}
	t.Item, t.Note, t.TagIDs = strings.TrimSpace(item.text), strings.TrimSpace(note.text), slices.Clone(t.TagIDs)
	return t, masker.checkClean(t.Item, t.Note)
}

func (t NewTx) entry(line SanitizedLine, l LedgerState, settle SettleHome) (rules.Entry, error) {
	account, date := l.Account, t.Date
	if date == "" {
		date = line.Date
	}
	if !validDate(date) {
		return nil, invalidResolution("交易日必須是 YYYY-MM-DD 格式的日期")
	}
	if t.Kind == rules.KindTransfer {
		return t.transfer(date, line, l)
	}
	if t.Kind != rules.KindExpense && t.Kind != rules.KindIncome {
		return nil, invalidResolution("只可以新增支出、收入或轉帳")
	}
	if t.SubcategoryID == "" {
		return nil, invalidResolution("支出和收入要有子類別")
	}
	if t.OtherAccountID != "" || t.OtherAmountMilli != nil {
		return nil, invalidResolution("只有轉帳有另一個付款帳戶")
	}
	if t.Kind == rules.KindIncome && t.PaymentMethod != "" {
		return nil, invalidResolution("收入沒有付款方式")
	}
	home := rules.Signed(t.Kind, line.AmountMilli)
	amount, currency := home, account.Currency
	if t.UseOriginalCurrency {
		if line.OrigAmountMilli == nil || line.OrigCurrency == account.Currency || account.Currency != rules.HomeCurrency {
			return nil, invalidResolution("這筆明細沒有可以記帳的原幣金額")
		}
		amount, currency = abs(*line.OrigAmountMilli), line.OrigCurrency
		if home < 0 {
			amount = -amount
		}
	}
	if t.Kind == rules.KindIncome {
		e := rules.Income{
			Date: date, Item: t.Item, MerchantID: t.MerchantID, Note: t.Note, SubcategoryID: t.SubcategoryID,
			PaymentAccountID: account.ID, Amount: amount, Currency: currency, TagIDs: t.TagIDs,
		}
		if t.UseOriginalCurrency {
			return settle(e, home)
		}
		return e, nil
	}
	e := rules.Expense{
		Date: date, Item: t.Item, MerchantID: t.MerchantID, Note: t.Note, SubcategoryID: t.SubcategoryID,
		PaymentAccountID: account.ID, PaymentMethod: t.PaymentMethod, Amount: amount, Currency: currency, TagIDs: t.TagIDs,
	}
	if !t.UseOriginalCurrency {
		return e, nil
	}
	if t.PaymentMethod == rules.MethodEPay {
		e.HomeAmount = home
		return e, nil
	}
	return settle(e, home)
}

func (t NewTx) transfer(date string, line SanitizedLine, l LedgerState) (rules.Entry, error) {
	if t.OtherAccountID == "" || t.OtherAccountID == l.Account.ID {
		return nil, invalidResolution("轉帳要有另一個付款帳戶")
	}
	if t.SubcategoryID != "" || t.MerchantID != "" || t.PaymentMethod != "" || t.UseOriginalCurrency {
		return nil, invalidResolution("轉帳沒有子類別、店家、付款方式和原幣金額")
	}
	other, ok := l.account(t.OtherAccountID)
	if !ok {
		return nil, invalidResolution("找不到轉帳的另一個付款帳戶")
	}
	if other.Archived {
		return nil, invalidResolution("轉帳的另一個付款帳戶已經封存")
	}
	from, to, amount := l.Account, other, abs(line.AmountMilli)
	if line.AmountMilli > 0 || line.AmountMilli == 0 && t.OtherAmountMilli != nil {
		from, to = other, l.Account
	}
	rule, err := rules.TransferRule(from, to)
	if err != nil {
		return nil, fmt.Errorf("%w：%w", ErrInvalidResolution, err)
	}
	e := rules.Transfer{Date: date, Item: t.Item, Note: t.Note, FromAccountID: from.ID, ToAccountID: to.ID, Amount: amount, TagIDs: t.TagIDs}
	switch rule.Mode {
	case rules.ModeInvestSell:
		if t.OtherAmountMilli == nil || *t.OtherAmountMilli < 0 {
			return nil, invalidResolution("賣出投資要在 other_amount_milli 填賣掉的成本，而且不得是負數")
		}
		e.Amount, e.ToAmount = *t.OtherAmountMilli, amount
	case rules.ModeExchange:
		if t.OtherAmountMilli == nil || *t.OtherAmountMilli <= 0 || amount == 0 {
			return nil, invalidResolution("兌換要在 other_amount_milli 填另一個付款帳戶的金額，而且兩邊都要大於 0")
		}
		e.ToAmount = *t.OtherAmountMilli
		if to.ID == l.Account.ID {
			e.Amount, e.ToAmount = *t.OtherAmountMilli, amount
		}
	default:
		if t.OtherAmountMilli != nil {
			return nil, invalidResolution("只有兌換和賣出投資可以填 other_amount_milli")
		}
	}
	return e, nil
}

func (s Session) refresh(l LedgerState, history History) (Session, error) {
	if l.Account.ID != s.AccountID {
		return Session{}, s.checkLedger(l)
	}
	out := s.clone()
	committed := history.committed()
	out.Items = slices.DeleteFunc(out.Items, func(it SessionItem) bool { return committed[it.Line.Fingerprint] })
	out.AlreadyCommitted += len(s.Items) - len(out.Items)
	m := newMatcher(l, s.DateWindowDays, history.reconciledTxIDs())
	for i := range out.Items {
		it := &out.Items[i]
		if it.Status != StatusResolved {
			continue
		}
		if !m.renew(it, l, s.CreatedAt) {
			it.reopen(true)
		}
	}
	for {
		m.autoMatch(out.Items)
		if !m.reopenNewlyExact(out.Items) {
			break
		}
	}
	out.LedgerVersion, out.LedgerDigest = l.Version, l.digest()
	return out.next(), nil
}

func (m matcher) reopenNewlyExact(items []SessionItem) bool {
	reopened := false
	for i := range items {
		it := &items[i]
		if it.Status != StatusResolved || it.Resolution.Action == ActionMatch {
			continue
		}
		used := usedTxIDs(items, func(other SessionItem) bool { return other.ID != it.ID })
		if slices.ContainsFunc(m.exactIDs(it.Line, used), func(id string) bool { return !slices.Contains(it.ExactTxIDs, id) }) {
			it.reopen(true)
			reopened = true
		}
	}
	return reopened
}

func (m matcher) renew(it *SessionItem, l LedgerState, now time.Time) bool {
	r := *it.Resolution
	row, found := m.find(r.TxID)
	if found {
		current := snapshotOf(row, m.accountID)
		if r.Action != ActionMatch && it.Expected.writtenAs(current) {
			it.Resolution, it.Target, it.Expected = &Resolution{Action: ActionMatch, TxID: r.TxID}, &current, &current
			return true
		}
		if it.Target == nil || *it.Target != current {
			return false
		}
	}
	if r.Action == ActionAddTx && slices.ContainsFunc(l.Rows, func(row rules.TransactionRow) bool { return row.ID == r.TxID }) {
		return false
	}
	decided, err := m.decide(it.Line, r, l, nil, now)
	if err != nil {
		return false
	}
	it.Target, it.Expected = decided.target, decided.expected
	return true
}

func (s Session) plan(l LedgerState, opts CommitOptions) ([]rules.Change, map[string]rules.TransactionRow, error) {
	if err := s.checkLedger(l); err != nil {
		return nil, nil, err
	}
	settle := opts.SettleHome
	if settle == nil {
		settle = func(rules.Entry, int64) (rules.Entry, error) { return nil, ErrSettleUnsupported }
	}
	now := opts.Now
	if now.IsZero() {
		now = s.CreatedAt
	}
	m := newMatcher(l, s.DateWindowDays, nil)
	var changes []rules.Change
	after := map[string]rules.TransactionRow{}
	for _, it := range s.Items {
		if it.Status != StatusResolved && it.Status != StatusMatchedAuto {
			continue
		}
		if !it.consistent() {
			return nil, nil, invalidResolution("草稿裡的決定不完整")
		}
		if it.Target != nil {
			if row, ok := m.find(it.Resolution.TxID); !ok || snapshotOf(row, m.accountID) != *it.Target {
				return nil, nil, ErrStaleSession
			}
		}
		decided, err := m.decide(it.Line, *it.Resolution, l, settle, now)
		if err != nil {
			return nil, nil, err
		}
		if !it.Expected.writtenAs(*decided.expected) {
			return nil, nil, invalidResolution("產生的交易和當時的決定不同")
		}
		after[it.Resolution.TxID] = decided.row
		if decided.change != nil {
			changes = append(changes, decided.change)
		}
	}
	return changes, after, nil
}

func (s Session) CheckBalanceAssertion(l LedgerState, opts CommitOptions) (*BalanceAssertion, error) {
	_, after, err := s.plan(l, opts)
	if err != nil {
		return nil, err
	}
	return s.assertBalance(l, after), nil
}

func (s Session) assertBalance(l LedgerState, after map[string]rules.TransactionRow) *BalanceAssertion {
	if s.EndingBalanceMilli == nil {
		return nil
	}
	rows := maps.Clone(after)
	for _, row := range l.Rows {
		if _, planned := after[row.ID]; !planned && row.DeletedAt == nil && touches(row, s.AccountID) {
			rows[row.ID] = row
		}
	}
	entries := make([]rules.BookEntry, 0, len(rows))
	for _, row := range rows {
		entries = append(entries, rules.BookEntry{ID: row.ID, Date: row.Date, Kind: row.Kind, CreatedAt: row.CreatedAt, Delta: row.DeltaOn(s.AccountID), ActualAmount: row.ActualAmount})
	}
	computed := rules.BookBalanceFromLastCount(entries, rules.DayEndPosition(s.EndingDate))
	diff := *s.EndingBalanceMilli - computed
	return &BalanceAssertion{
		EndingDate: s.EndingDate, ExpectedEndingMilli: *s.EndingBalanceMilli, ComputedEndingMilli: computed,
		DiffMilli: diff, Matched: diff == 0,
	}
}

func (s Session) checkNames(names *NicknameConfig) error {
	var texts []string
	for _, it := range s.Items {
		if it.Status == StatusResolved && it.Resolution != nil && it.Resolution.NewTx != nil {
			texts = append(texts, it.Resolution.NewTx.Item, it.Resolution.NewTx.Note)
		}
	}
	if len(texts) == 0 {
		return nil
	}
	if names == nil {
		return errors.New("提交補記的交易前要提供對象暱稱設定，才能檢查真實姓名")
	}
	masker, err := pseudonymizerFor(*names, s.CounterpartyPatterns)
	if err != nil {
		return err
	}
	return masker.checkClean(texts...)
}

func (s Session) BuildCommitChanges(l LedgerState, opts CommitOptions) ([]rules.Change, error) {
	if slices.ContainsFunc(s.Items, func(it SessionItem) bool { return it.Status == StatusPending }) {
		return nil, ErrPendingItems
	}
	if err := s.checkNames(opts.Nicknames); err != nil {
		return nil, err
	}
	changes, after, err := s.plan(l, opts)
	if err != nil {
		return nil, err
	}
	if assertion := s.assertBalance(l, after); assertion != nil && !assertion.Matched && !opts.AllowBalanceMismatch {
		return nil, &BalanceMismatchError{*assertion}
	}
	return changes, nil
}

func (h History) with(s Session, now time.Time) History {
	committed := h.committed()
	h.Entries = slices.Clone(h.Entries)
	for _, it := range s.Items {
		if committed[it.Line.Fingerprint] {
			continue
		}
		entry := HistoryEntry{
			Fingerprint: it.Line.Fingerprint, Date: it.Line.Date, AmountMilli: it.Line.AmountMilli,
			OrigCurrency: it.Line.OrigCurrency, OrigAmountMilli: it.Line.OrigAmountMilli, Status: it.Status, CommittedAt: now.UTC(),
		}
		if it.Resolution != nil {
			entry.TxID = it.Resolution.TxID
		}
		h.Entries = append(h.Entries, entry)
	}
	return h
}
