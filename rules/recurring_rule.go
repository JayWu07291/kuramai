package rules

import (
	"fmt"
	"slices"
	"time"
)

type SaveRecurringRule struct{ Rule RecurringRule }

type StopRecurringRule struct{ ID string }

type ResumeRecurringRule struct {
	ID          string
	ResumedFrom string
}

func (SaveRecurringRule) change()   {}
func (StopRecurringRule) change()   {}
func (ResumeRecurringRule) change() {}

func (r RecurringRule) EntryOn(date string) (Entry, error) {
	switch r.Kind {
	case KindExpense:
		return Expense{
			Date: date, Item: r.Item, MerchantID: r.MerchantID, Note: r.Note, SubcategoryID: r.SubcategoryID,
			PaymentAccountID: r.AccountID, PaymentMethod: r.PaymentMethod, Amount: r.Amount, Currency: r.Currency, TagIDs: slices.Clone(r.TagIDs),
		}, nil
	case KindIncome:
		return Income{
			Date: date, Item: r.Item, MerchantID: r.MerchantID, Note: r.Note, SubcategoryID: r.SubcategoryID,
			PaymentAccountID: r.AccountID, Amount: r.Amount, Currency: r.Currency, TagIDs: slices.Clone(r.TagIDs),
		}, nil
	case KindTransfer:
		return Transfer{
			Date: date, Item: r.Item, Note: r.Note, FromAccountID: r.AccountID, ToAccountID: r.ToAccountID,
			Amount: r.Amount, TagIDs: slices.Clone(r.TagIDs),
		}, nil
	}
	return nil, inputError(CodeInvalidRecurring, "定期交易只有支出、收入和轉帳")
}

func (r RecurringRule) accounts() []string {
	if r.Kind == KindTransfer {
		return []string{r.AccountID, r.ToAccountID}
	}
	return []string{r.AccountID}
}

func (r RecurringRule) active() bool { return !r.Stopped && !r.finished() }

func (s *settings) saveRecurringRule(r RecurringRule) error {
	if err := s.once("recurring_rules", r.ID); err != nil {
		return err
	}
	if r.ID == "" {
		return fmt.Errorf("定期交易沒有 ID")
	}
	if err := checkDate(r.StartDate, "開始日"); err != nil {
		return err
	}
	if err := checkSchedule(r); err != nil {
		return err
	}
	current, exists := s.rule(r.ID)
	r.LastGenerated, r.GeneratedCount, r.Stopped, r.ResumedFrom = current.LastGenerated, current.GeneratedCount, current.Stopped, current.ResumedFrom
	if err := s.checkRuleContent(&r, current, exists); err != nil {
		return err
	}
	for _, id := range r.accounts() {
		if opening := s.openingDateOf(id); opening != "" && r.StartDate < opening {
			return inputError(CodeBeforeOpeningDate, fmt.Sprintf("%s的開帳日是 %s，開始日不能比它早", s.accountName(id), opening))
		}
	}
	s.putRule(r)
	return nil
}

func (s *settings) checkRuleContent(r *RecurringRule, current RecurringRule, exists bool) error {
	accounts := accountsByID(*s.set)
	switch r.Kind {
	case KindTransfer:
		from, to := accounts[r.AccountID], accounts[r.ToAccountID]
		if from.Kind == AccountInvestment || to.Kind == AccountInvestment {
			return inputError(CodeInvalidPaymentAccount, "定期交易不能用投資帳戶")
		}
		if from.Currency != to.Currency {
			return inputError(CodeCurrencyMismatch, "定期轉帳只能在幣別相同的帳戶之間")
		}
		r.Currency, r.SubcategoryID, r.PaymentMethod, r.MerchantID = from.Currency, "", "", ""
	case KindExpense:
		rule, err := CategorizedRule(KindExpense, accounts[r.AccountID], r.PaymentMethod, r.Currency)
		if err != nil {
			return err
		}
		if rule.Mode == ModePaid {
			return inputError(CodeInvalidPaymentMethod, "定期交易不能從台幣銀行帳戶用電子支付付外幣")
		}
	default:
		r.ToAccountID = ""
	}
	e, err := r.EntryOn(r.StartDate)
	if err != nil {
		return err
	}
	u := usable{Settings: *s.set, kept: map[string]bool{}}
	if exists {
		for _, id := range append(current.accounts(), current.SubcategoryID) {
			u.kept[id] = true
		}
	}
	_, err = build(e, u)
	return err
}

func checkSchedule(r RecurringRule) error {
	bad := func(message string) error { return inputError(CodeInvalidRecurring, message) }
	if r.Interval < 1 {
		return bad("週期的間隔至少是 1")
	}
	switch r.Freq {
	case FreqWeekly:
		if !allIn(r.Weekdays, 1, 7) {
			return bad("每週要選星期一到星期日中的幾天")
		}
	case FreqMonthly:
		if !allIn(r.MonthDays, 1, 31) {
			return bad("每月要選 1 到 31 日中的幾天")
		}
	case FreqYearly:
		if r.YearMonth < 1 || r.YearMonth > 12 || r.YearDay < 1 || r.YearDay > longestMonth(time.Month(r.YearMonth)) {
			return bad("每年要選 1 個存在的月日")
		}
	default:
		return bad("週期只有每週（weekly）、每月（monthly）和每年（yearly）")
	}
	switch r.EndKind {
	case EndNever:
	case EndUntil:
		if err := checkDate(r.EndDate, "迄日"); err != nil {
			return err
		}
		if r.EndDate < r.StartDate {
			return bad("迄日不能早於開始日")
		}
	case EndCount:
		if r.EndCount < 1 {
			return bad("結束的次數至少是 1")
		}
	default:
		return bad("結束條件只有無限（never）、迄日（until）和次數（count）")
	}
	return nil
}

func allIn(values []int, lo, hi int) bool {
	return len(values) > 0 && !slices.ContainsFunc(values, func(v int) bool { return v < lo || v > hi })
}

func longestMonth(m time.Month) int {
	const leapYear = 2000
	return clampedDate(leapYear, m, 31).Day()
}

func (s *settings) changeRule(id string) (RecurringRule, error) {
	if err := s.once("recurring_rules", id); err != nil {
		return RecurringRule{}, err
	}
	return s.existingRule(id)
}

func (s *settings) existingRule(id string) (RecurringRule, error) {
	r, ok := s.rule(id)
	if !ok {
		return RecurringRule{}, fmt.Errorf("找不到定期交易 %s", id)
	}
	return r, nil
}

func (s *settings) stopRecurringRule(id string) error {
	r, err := s.changeRule(id)
	if err != nil {
		return err
	}
	r.Stopped = true
	s.putRule(r)
	return nil
}

func (s *settings) resumeRecurringRule(c ResumeRecurringRule) error {
	r, err := s.changeRule(c.ID)
	if err != nil {
		return err
	}
	if !r.Stopped {
		return inputError(CodeInvalidRecurring, "定期交易沒有停止，不用重新開始")
	}
	if err := checkDate(c.ResumedFrom, "重新開始日"); err != nil {
		return err
	}
	if c.ResumedFrom < r.StartDate {
		return inputError(CodeInvalidRecurring, "重新開始日不能早於開始日")
	}
	u := usable{Settings: *s.set}
	for _, id := range r.accounts() {
		if _, ok := u.paymentAccount(id); !ok {
			return inputError(CodeArchivedAccount, s.accountName(id)+"已經封存，要先取消封存才能重新開始")
		}
	}
	if r.Kind != KindTransfer {
		if _, err := u.checkSubcategory(r.Kind, r.SubcategoryID); err != nil {
			return inputError(CodeInvalidSubcategory, "定期交易的子類別或主類別已經封存，要先取消封存才能重新開始")
		}
	}
	r.Stopped, r.ResumedFrom = false, c.ResumedFrom
	if r.finished() {
		return inputError(CodeRecurringEnded, "定期交易已經到了結束條件，不能重新開始")
	}
	s.putRule(r)
	return nil
}

type generation struct {
	ruleID        string
	scheduledDate string
}

func (s *settings) advance(g generation) error {
	r, err := s.existingRule(g.ruleID)
	if err != nil {
		return err
	}
	r.LastGenerated = max(r.LastGenerated, g.scheduledDate)
	r.GeneratedCount++
	s.putRule(r)
	return nil
}

func (s *settings) rule(id string) (RecurringRule, bool) {
	return find(s.set.RecurringRules, func(r RecurringRule) bool { return r.ID == id })
}

func (s *settings) putRule(r RecurringRule) {
	s.set.RecurringRules = upsert(s.set.RecurringRules, r, func(x RecurringRule) string { return x.ID })
	if !slices.Contains(s.rules, r.ID) {
		s.rules = append(s.rules, r.ID)
	}
}

func (s *settings) recurringRows() []RecurringRule {
	var out []RecurringRule
	for _, id := range s.rules {
		r, _ := s.rule(id)
		out = append(out, r)
	}
	return out
}

func (s *settings) ruleUsing(uses func(RecurringRule) bool) error {
	for _, r := range s.set.RecurringRules {
		if r.active() && uses(r) {
			return inputError(CodeRecurringInUse, fmt.Sprintf("定期交易「%s」還在產生中，要先停止它", s.ruleName(r)))
		}
	}
	return nil
}

func (s *settings) ruleName(r RecurringRule) string {
	if r.Item != "" {
		return r.Item
	}
	if sub, ok := find(s.set.Subcategories, func(x Subcategory) bool { return x.ID == r.SubcategoryID }); ok {
		return sub.Name
	}
	return "轉帳"
}
