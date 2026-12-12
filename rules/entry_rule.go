package rules

import (
	"fmt"
	"slices"
	"strings"
)

type ErrorCode string

const (
	CodeCurrencyLocked            ErrorCode = "CURRENCY_LOCKED"
	CodeCurrencyMismatch          ErrorCode = "CURRENCY_MISMATCH"
	CodeForeignCurrencyNotAllowed ErrorCode = "FOREIGN_CURRENCY_NOT_ALLOWED"
	CodeSameAccount               ErrorCode = "SAME_ACCOUNT"
	CodeInvalidPaymentMethod      ErrorCode = "INVALID_PAYMENT_METHOD"
	CodeInvalidPaymentAccount     ErrorCode = "INVALID_PAYMENT_ACCOUNT"
	CodeInvalidSubcategory        ErrorCode = "INVALID_SUBCATEGORY"
	CodeInvalidAmount             ErrorCode = "INVALID_AMOUNT"
	CodeInvalidDate               ErrorCode = "INVALID_DATE"
	CodeKindChanged               ErrorCode = "KIND_CHANGED"
	CodeArchiveInstead            ErrorCode = "ARCHIVE_INSTEAD"
	CodeSystemSubcategory         ErrorCode = "SYSTEM_SUBCATEGORY"
	CodeInvalidCategory           ErrorCode = "INVALID_CATEGORY"
	CodeCurrencyChanged           ErrorCode = "CURRENCY_CHANGED"
	CodeLastPaymentAccount        ErrorCode = "LAST_PAYMENT_ACCOUNT"
	CodeDuplicateName             ErrorCode = "DUPLICATE_NAME"
	CodeInvalidName               ErrorCode = "INVALID_NAME"
	CodeUnsupportedCurrency       ErrorCode = "UNSUPPORTED_CURRENCY"
	CodeInvalidAccountKind        ErrorCode = "INVALID_ACCOUNT_KIND"
	CodeAccountKindChanged        ErrorCode = "ACCOUNT_KIND_CHANGED"
	CodeInvalidSettlementAccount  ErrorCode = "INVALID_SETTLEMENT_ACCOUNT"
	CodeSettlementChanged         ErrorCode = "SETTLEMENT_CHANGED"
	CodeInvalidIcon               ErrorCode = "INVALID_ICON"
	CodeInvalidSwatch             ErrorCode = "INVALID_SWATCH"
	CodeInvalidMerchant           ErrorCode = "INVALID_MERCHANT"
	CodeInvalidHomeAmount         ErrorCode = "INVALID_HOME_AMOUNT"
	CodeInvalidToAmount           ErrorCode = "INVALID_TO_AMOUNT"
	CodeNotCountable              ErrorCode = "NOT_COUNTABLE"
	CodeArchivedAccount           ErrorCode = "ARCHIVED_ACCOUNT"
	CodeBeforeOpeningDate         ErrorCode = "BEFORE_OPENING_DATE"
	CodeOpeningAfterTransaction   ErrorCode = "OPENING_AFTER_TRANSACTION"
	CodeNotDeletable              ErrorCode = "NOT_DELETABLE"
	CodeInvalidTag                ErrorCode = "INVALID_TAG"
	CodeMarketRateUnavailable     ErrorCode = "MARKET_RATE_UNAVAILABLE"
	CodeInvalidSaleCost           ErrorCode = "INVALID_SALE_COST"
	CodeAccountInUse              ErrorCode = "ACCOUNT_IN_USE"
	CodeInvalidRecurring          ErrorCode = "INVALID_RECURRING"
	CodeRecurringInUse            ErrorCode = "RECURRING_IN_USE"
	CodeRecurringEnded            ErrorCode = "RECURRING_ENDED"
	CodeBudgetExceeded            ErrorCode = "BUDGET_EXCEEDED"
	CodeInvalidBudget             ErrorCode = "INVALID_BUDGET"
)

func rateUnavailable(days []RateDay) *InputError {
	parts := make([]string, len(days))
	for i, d := range days {
		parts[i] = d.Currency + " " + d.Date
	}
	return inputError(CodeMarketRateUnavailable, "取不到這些市場匯率，這次修改要用它們重算："+strings.Join(parts, "、")+"。請連上網路補算後再試")
}

type InputError struct {
	Code    ErrorCode
	Message string
}

func (e *InputError) Error() string { return fmt.Sprintf("%s：%s", e.Code, e.Message) }

func inputError(code ErrorCode, message string) *InputError {
	return &InputError{Code: code, Message: message}
}

type EntryMode string

const (
	ModeHome           EntryMode = "home"
	ModeEstimate       EntryMode = "estimate"
	ModePaid           EntryMode = "paid"
	ModeForeignAccount EntryMode = "foreignAccount"
	ModeTransfer       EntryMode = "transfer"
	ModeMoved          EntryMode = "moved"
	ModeExchange       EntryMode = "exchange"
)

type CurrencyLock struct {
	Currency string
	Reason   string
	Fixed    bool
}

type AmountBox struct {
	Currency string
}

type EntryAllowed struct {
	Mode     EntryMode
	Lock     *CurrencyLock
	Currency string
	Second   *AmountBox
}

func allowed(mode EntryMode, lock *CurrencyLock, currency string, second string) EntryAllowed {
	a := EntryAllowed{Mode: mode, Lock: lock, Currency: currency}
	if second != "" {
		a.Second = &AmountBox{Currency: second}
	}
	return a
}

func CurrencyLockOf(kind Kind, account PaymentAccount) *CurrencyLock {
	role := "付款帳戶"
	if kind == KindIncome {
		role = "存入帳戶"
	}
	if account.Currency != HomeCurrency {
		return &CurrencyLock{Currency: account.Currency, Reason: fmt.Sprintf("%s是%s，幣別固定為 %s", role, account.Name, account.Currency), Fixed: true}
	}
	if account.Kind == AccountCash || account.Kind == AccountICCard {
		return &CurrencyLock{Currency: HomeCurrency, Reason: fmt.Sprintf("%s是%s，只能記台幣", role, account.Name)}
	}
	return nil
}

func CategorizedRule(kind Kind, account PaymentAccount, method PaymentMethod, currency string) (EntryAllowed, error) {
	if account.Kind == AccountInvestment {
		return EntryAllowed{}, inputError(CodeInvalidPaymentAccount, MethodRule(AccountInvestment))
	}
	if method != "" {
		if !method.valid() {
			return EntryAllowed{}, inputError(CodeInvalidPaymentMethod, "付款方式只有現金（cash）、刷卡（card）、匯款（remit）、電子支付（epay）、感應（tap）")
		}
		if kind == KindIncome {
			return EntryAllowed{}, inputError(CodeInvalidPaymentMethod, "收入沒有付款方式")
		}
		if !slices.Contains(AllowedMethods(account.Kind), method) {
			return EntryAllowed{}, inputError(CodeInvalidPaymentMethod, fmt.Sprintf("%s，不能用%s", MethodRule(account.Kind), method.Label()))
		}
	}
	lock := CurrencyLockOf(kind, account)
	if lock != nil && currency != lock.Currency {
		code := CodeForeignCurrencyNotAllowed
		if lock.Fixed {
			code = CodeCurrencyLocked
		}
		return EntryAllowed{}, inputError(code, lock.Reason)
	}
	switch {
	case lock != nil && lock.Fixed:
		return allowed(ModeForeignAccount, lock, currency, ""), nil
	case currency == HomeCurrency:
		return allowed(ModeHome, lock, currency, ""), nil
	case kind == KindExpense && method == MethodEPay:
		return allowed(ModePaid, lock, currency, HomeCurrency), nil
	default:
		return allowed(ModeEstimate, lock, currency, ""), nil
	}
}

func TransferRule(from, to PaymentAccount) (EntryAllowed, error) {
	if from.ID == to.ID {
		return EntryAllowed{}, sameAccount()
	}
	if from.Kind == AccountInvestment || to.Kind == AccountInvestment {
		return investRule(from, to)
	}
	if from.Currency == to.Currency {
		mode := ModeMoved
		if from.Currency == HomeCurrency {
			mode = ModeTransfer
		}
		return allowed(mode, nil, from.Currency, ""), nil
	}
	if from.Currency != HomeCurrency && to.Currency != HomeCurrency {
		return EntryAllowed{}, inputError(CodeCurrencyMismatch, "不同外幣之間不能直接兌換，請經過台幣帳戶")
	}
	return allowed(ModeExchange, nil, from.Currency, to.Currency), nil
}

func sameAccount() *InputError {
	return inputError(CodeSameAccount, "轉出和轉入不能是同一個帳戶")
}
