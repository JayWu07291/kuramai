package rules

import (
	"fmt"
	"slices"
	"strings"
)

// 記帳規則：一筆交易能不能這樣記、台幣金額怎麼來。從 worker/src/entry-rules.ts 移植，訊息相同。
// APP 用它決定記帳頁的金額框和幣別，組裝用它擋下不合規則的輸入。

// ErrorCode 是不能記的原因代碼。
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
	// CodeArchiveInstead：主類別、子類別和付款帳戶不能刪除，不再使用時改用封存。
	CodeArchiveInstead ErrorCode = "ARCHIVE_INSTEAD"
	// CodeSystemSubcategory：系統子類別和含有系統子類別的主類別不能封存。
	CodeSystemSubcategory  ErrorCode = "SYSTEM_SUBCATEGORY"
	CodeInvalidCategory    ErrorCode = "INVALID_CATEGORY"
	CodeCurrencyChanged    ErrorCode = "CURRENCY_CHANGED"
	CodeLastPaymentAccount ErrorCode = "LAST_PAYMENT_ACCOUNT"
	// CodeDuplicateName：同一種的付款帳戶、主類別、子類別或標籤不能同名（包含封存的），畫面上才分得出來。
	CodeDuplicateName       ErrorCode = "DUPLICATE_NAME"
	CodeInvalidName         ErrorCode = "INVALID_NAME"
	CodeUnsupportedCurrency ErrorCode = "UNSUPPORTED_CURRENCY"
	CodeCashChanged         ErrorCode = "CASH_CHANGED"
	CodeInvalidIcon         ErrorCode = "INVALID_ICON"
	CodeInvalidColor        ErrorCode = "INVALID_COLOR"
	// CodeInvalidMerchant：店家不存在，或轉帳、兌換填了店家。
	CodeInvalidMerchant ErrorCode = "INVALID_MERCHANT"
	// CodeInvalidHomeAmount：電子支付從台幣銀行帳戶付外幣時沒帶實際台幣金額，或別的支出帶了。
	CodeInvalidHomeAmount ErrorCode = "INVALID_HOME_AMOUNT"
	// CodeInvalidToAmount：兌換沒帶換到的金額，或幣別相同的轉帳帶了。
	CodeInvalidToAmount ErrorCode = "INVALID_TO_AMOUNT"
	// CodeNotCashAccount：現金盤點的帳戶不是現金帳戶。
	CodeNotCashAccount ErrorCode = "NOT_CASH_ACCOUNT"
	// CodeArchivedAccount：封存的現金帳戶不能做現金盤點。
	CodeArchivedAccount ErrorCode = "ARCHIVED_ACCOUNT"
	// CodeBeforeOpeningDate：盤點日早於帳戶的開帳日，或外幣帳戶上依換匯成本計算的交易早於開帳日。
	CodeBeforeOpeningDate ErrorCode = "BEFORE_OPENING_DATE"
	// CodeNotDeletable：期初餘額不能刪除，要歸零時把金額改成 0。
	CodeNotDeletable ErrorCode = "NOT_DELETABLE"
	// CodeMarketRateUnavailable：必要的市場匯率（補算、連帶交易需要的）呼叫方回報取不到，這次操作失敗。
	CodeMarketRateUnavailable ErrorCode = "MARKET_RATE_UNAVAILABLE"
)

// rateUnavailable 是必要的市場匯率 days 取不到的錯誤。
func rateUnavailable(days []RateDay) *InputError {
	parts := make([]string, len(days))
	for i, d := range days {
		parts[i] = d.Currency + " " + d.Date
	}
	return inputError(CodeMarketRateUnavailable, "取不到這些市場匯率，這次修改需要它們，請稍後再試："+strings.Join(parts, "、"))
}

// InputError 是不合規則的輸入。Message 是給使用者看的訊息。
type InputError struct {
	Code    ErrorCode
	Message string
}

func (e *InputError) Error() string { return fmt.Sprintf("%s：%s", e.Code, e.Message) }

func inputError(code ErrorCode, message string) *InputError {
	return &InputError{Code: code, Message: message}
}

// EntryMode 是台幣金額怎麼來。
type EntryMode string

const (
	// ModeHome：台幣交易，輸入的就是台幣金額。
	ModeHome EntryMode = "home"
	// ModeEstimate：GLOSSARY「估算金額」，台幣銀行帳戶付或收外幣，依交易日匯率換算。
	ModeEstimate EntryMode = "estimate"
	// ModePaid：GLOSSARY「電子支付」，從台幣銀行帳戶用電子支付付外幣，照 App 顯示的實際台幣金額記。
	ModePaid EntryMode = "paid"
	// ModeFxCost：GLOSSARY「換匯成本」，記在外幣帳戶上，依換匯成本換算。
	ModeFxCost EntryMode = "fxCost"
	// ModeTransfer：台幣帳戶之間的轉帳。
	ModeTransfer EntryMode = "transfer"
	// ModeMoved：同幣別外幣帳戶之間的轉帳（ADR-0007），金額是原幣，換匯成本不變。
	ModeMoved EntryMode = "moved"
	// ModeExchange：GLOSSARY「兌換」，幣別不同的兩個付款帳戶之間，兩邊的金額都照實際成交的數字記。
	ModeExchange EntryMode = "exchange"
)

// CurrencyLock 是幣別不能自由選時的規則：只能是 Currency。Fixed 表示外幣帳戶，幣別固定成帳戶的幣別。
type CurrencyLock struct {
	Currency string
	Reason   string
	Fixed    bool
}

// AmountBox 是一個金額框的幣別和小數位。
type AmountBox struct {
	Currency string
	Decimals int
}

// EntryAllowed 是可以記時的結果。
type EntryAllowed struct {
	Mode EntryMode
	// Lock 是幣別不能自由選時的規則；可以自由選或是轉帳時是 nil。
	Lock *CurrencyLock
	// Currency 是第一個金額框的幣別；轉帳是轉出帳戶的幣別。
	Currency string
	Decimals int
	// Second 是第二個金額框：兌換換到的金額，或電子支付付外幣的實際台幣金額。沒有時是 nil。
	Second *AmountBox
}

// DecimalsOf 是金額框的小數位：台幣、日圓和韓圓沒有小數，其他外幣最多兩位小數。
// 外幣的儲存仍是百分之一單位：日圓的金額框沒有小數，存的值是 100 的倍數。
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

// CurrencyLockOf 是支出或收入的幣別規則；可以自由選時是 nil。外幣帳戶的幣別固定是帳戶的幣別；
// 台幣現金帳戶只能記台幣；台幣銀行帳戶可以記外幣。原因依付款帳戶或存入帳戶寫。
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

// CategorizedRule 是支出或收入能不能這樣記。method 是空字串表示還沒選（支出時由 FitMethod 決定）；收入不能有付款方式。
// 付款方式先檢查，再檢查幣別。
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

// TransferRule 是轉帳能不能這樣記：轉出和轉入必須是兩個不同的帳戶。幣別相同時是轉帳（外幣是同幣別外幣帳戶之間的轉帳），
// 不同時是兌換，其中一邊必須是台幣；不同外幣之間不能直接兌換。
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
