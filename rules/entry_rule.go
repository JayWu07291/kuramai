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
	CodeCashChanged               ErrorCode = "CASH_CHANGED"
	CodeInvalidIcon               ErrorCode = "INVALID_ICON"
	CodeInvalidColor              ErrorCode = "INVALID_COLOR"
	CodeInvalidMerchant           ErrorCode = "INVALID_MERCHANT"
	CodeInvalidHomeAmount         ErrorCode = "INVALID_HOME_AMOUNT"
	CodeInvalidToAmount           ErrorCode = "INVALID_TO_AMOUNT"
	CodeNotCashAccount            ErrorCode = "NOT_CASH_ACCOUNT"
	CodeArchivedAccount           ErrorCode = "ARCHIVED_ACCOUNT"
	CodeBeforeOpeningDate         ErrorCode = "BEFORE_OPENING_DATE"
	CodeNotDeletable              ErrorCode = "NOT_DELETABLE"
	CodeInvalidTag                ErrorCode = "INVALID_TAG"
	CodeMarketRateUnavailable     ErrorCode = "MARKET_RATE_UNAVAILABLE"
)

func rateUnavailable(days []RateDay) *InputError {
	parts := make([]string, len(days))
	for i, d := range days {
		parts[i] = d.Currency + " " + d.Date
	}
	return inputError(CodeMarketRateUnavailable, "取不到這些市場匯率，這次修改需要它們，請稍後再試："+strings.Join(parts, "、"))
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
	ModeHome     EntryMode = "home"
	ModeEstimate EntryMode = "estimate"
	ModePaid     EntryMode = "paid"
	ModeFxCost   EntryMode = "fxCost"
	ModeTransfer EntryMode = "transfer"
	ModeMoved    EntryMode = "moved"
	ModeExchange EntryMode = "exchange"
)

type CurrencyLock struct {
	Currency string
	Reason   string
	Fixed    bool
}

type AmountBox struct {
	Currency string
	Decimals int
}

type EntryAllowed struct {
	Mode     EntryMode
	Lock     *CurrencyLock
	Currency string
	Decimals int
	Second   *AmountBox
}

func DecimalsOf(currency string) int {
	switch currency {
	case HomeCurrency, "JPY", "KRW":
		return 0
	}
	return 2
}

func allowed(mode EntryMode, lock *CurrencyLock, currency string, second string) EntryAllowed {
	a := EntryAllowed{Mode: mode, Lock: lock, Currency: currency, Decimals: DecimalsOf(currency)}
	if second != "" {
		a.Second = &AmountBox{Currency: second, Decimals: DecimalsOf(second)}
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
	if account.IsCash {
		return &CurrencyLock{Currency: HomeCurrency, Reason: fmt.Sprintf("%s是%s，只能記台幣", role, account.Name)}
	}
	return nil
}

func CategorizedRule(kind Kind, account PaymentAccount, method PaymentMethod, currency string) (EntryAllowed, error) {
	if method != "" {
		if !method.valid() {
			return EntryAllowed{}, inputError(CodeInvalidPaymentMethod, "付款方式只有現金（cash）、刷卡（card）、轉帳（transfer）、電子支付（epay）")
		}
		if kind == KindIncome {
			return EntryAllowed{}, inputError(CodeInvalidPaymentMethod, "收入沒有付款方式")
		}
		if !slices.Contains(AllowedMethods(account.IsCash), method) {
			return EntryAllowed{}, inputError(CodeInvalidPaymentMethod, fmt.Sprintf("%s，不能用%s", MethodRule(account.IsCash), method.Label()))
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
		return allowed(ModeFxCost, lock, currency, ""), nil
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
