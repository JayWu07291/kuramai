package cliproto

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

type Category string

const (
	CategoryUsage      Category = "usage"
	CategoryValidation Category = "validation"
	CategoryMissing    Category = "missing"
	CategoryConflict   Category = "conflict"
	CategorySync       Category = "sync"
	CategoryAuth       Category = "auth"
	CategoryInternal   Category = "internal"
)

var categories = []Category{
	CategoryUsage,
	CategoryValidation,
	CategoryMissing,
	CategoryConflict,
	CategorySync,
	CategoryAuth,
	CategoryInternal,
}

type Code string

const (
	CodeUsage               Code = "USAGE_ERROR"
	CodeInternal            Code = "INTERNAL_ERROR"
	CodeMissingData         Code = "MISSING_DATA"
	CodeNotFound            Code = "NOT_FOUND"
	CodeVersionConflict     Code = "VERSION_CONFLICT"
	CodeUnsupportedSchema   Code = "UNSUPPORTED_SCHEMA"
	CodeSyncDiverged        Code = "SYNC_DIVERGED"
	CodeSyncStateUnknown    Code = "SYNC_STATE_UNKNOWN"
	CodeSyncFailed          Code = "SYNC_FAILED"
	CodeSyncIncomplete      Code = "SYNC_INCOMPLETE"
	CodeCorruptSnapshot     Code = "CORRUPT_SNAPSHOT"
	CodeSnapshotNotFound    Code = "SNAPSHOT_NOT_FOUND"
	CodeSyncAuthFailed      Code = "SYNC_AUTH_FAILED"
	CodeSyncNotPaired       Code = "SYNC_NOT_PAIRED"
	CodeRecoveryKeyRequired Code = "RECOVERY_KEY_REQUIRED"
	CodeCorruptRecoveryKey  Code = "CORRUPT_RECOVERY_KEY"
	CodeInvalidPairing      Code = "INVALID_PAIRING"
	CodeEnvMismatch         Code = "ENV_MISMATCH"
)

const (
	CodeCurrencyLocked            Code = "CURRENCY_LOCKED"
	CodeCurrencyMismatch          Code = "CURRENCY_MISMATCH"
	CodeForeignCurrencyNotAllowed Code = "FOREIGN_CURRENCY_NOT_ALLOWED"
	CodeSameAccount               Code = "SAME_ACCOUNT"
	CodeInvalidPaymentMethod      Code = "INVALID_PAYMENT_METHOD"
	CodeInvalidPaymentAccount     Code = "INVALID_PAYMENT_ACCOUNT"
	CodeInvalidSubcategory        Code = "INVALID_SUBCATEGORY"
	CodeInvalidAmount             Code = "INVALID_AMOUNT"
	CodeInvalidDate               Code = "INVALID_DATE"
	CodeKindChanged               Code = "KIND_CHANGED"
	CodeArchiveInstead            Code = "ARCHIVE_INSTEAD"
	CodeSystemSubcategory         Code = "SYSTEM_SUBCATEGORY"
	CodeInvalidCategory           Code = "INVALID_CATEGORY"
	CodeCurrencyChanged           Code = "CURRENCY_CHANGED"
	CodeLastPaymentAccount        Code = "LAST_PAYMENT_ACCOUNT"
	CodeDuplicateName             Code = "DUPLICATE_NAME"
	CodeInvalidName               Code = "INVALID_NAME"
	CodeUnsupportedCurrency       Code = "UNSUPPORTED_CURRENCY"
	CodeInvalidAccountKind        Code = "INVALID_ACCOUNT_KIND"
	CodeAccountKindChanged        Code = "ACCOUNT_KIND_CHANGED"
	CodeInvalidSettlementAccount  Code = "INVALID_SETTLEMENT_ACCOUNT"
	CodeSettlementChanged         Code = "SETTLEMENT_CHANGED"
	CodeInvalidIcon               Code = "INVALID_ICON"
	CodeInvalidSwatch             Code = "INVALID_SWATCH"
	CodeInvalidMerchant           Code = "INVALID_MERCHANT"
	CodeInvalidHomeAmount         Code = "INVALID_HOME_AMOUNT"
	CodeInvalidToAmount           Code = "INVALID_TO_AMOUNT"
	CodeNotCountable              Code = "NOT_COUNTABLE"
	CodeArchivedAccount           Code = "ARCHIVED_ACCOUNT"
	CodeBeforeOpeningDate         Code = "BEFORE_OPENING_DATE"
	CodeOpeningAfterTransaction   Code = "OPENING_AFTER_TRANSACTION"
	CodeNotDeletable              Code = "NOT_DELETABLE"
	CodeInvalidTag                Code = "INVALID_TAG"
	CodeMarketRateUnavailable     Code = "MARKET_RATE_UNAVAILABLE"
	CodeInvalidSaleCost           Code = "INVALID_SALE_COST"
	CodeAccountInUse              Code = "ACCOUNT_IN_USE"
	CodeInvalidRecurring          Code = "INVALID_RECURRING"
	CodeRecurringInUse            Code = "RECURRING_IN_USE"
	CodeRecurringEnded            Code = "RECURRING_ENDED"
	CodeBudgetExceeded            Code = "BUDGET_EXCEEDED"
	CodeInvalidBudget             Code = "INVALID_BUDGET"
)

var codeCategories = map[Code]Category{
	CodeUsage:               CategoryUsage,
	CodeInternal:            CategoryInternal,
	CodeMissingData:         CategoryMissing,
	CodeNotFound:            CategoryMissing,
	CodeVersionConflict:     CategoryConflict,
	CodeUnsupportedSchema:   CategoryInternal,
	CodeSyncDiverged:        CategorySync,
	CodeSyncStateUnknown:    CategorySync,
	CodeSyncFailed:          CategorySync,
	CodeSyncIncomplete:      CategorySync,
	CodeCorruptSnapshot:     CategorySync,
	CodeSnapshotNotFound:    CategorySync,
	CodeSyncAuthFailed:      CategoryAuth,
	CodeSyncNotPaired:       CategoryAuth,
	CodeRecoveryKeyRequired: CategoryAuth,
	CodeCorruptRecoveryKey:  CategoryAuth,
	CodeInvalidPairing:      CategoryAuth,
	CodeEnvMismatch:         CategoryAuth,

	CodeCurrencyLocked:            CategoryValidation,
	CodeCurrencyMismatch:          CategoryValidation,
	CodeForeignCurrencyNotAllowed: CategoryValidation,
	CodeSameAccount:               CategoryValidation,
	CodeInvalidPaymentMethod:      CategoryValidation,
	CodeInvalidPaymentAccount:     CategoryValidation,
	CodeInvalidSubcategory:        CategoryValidation,
	CodeInvalidAmount:             CategoryValidation,
	CodeInvalidDate:               CategoryValidation,
	CodeKindChanged:               CategoryValidation,
	CodeArchiveInstead:            CategoryValidation,
	CodeSystemSubcategory:         CategoryValidation,
	CodeInvalidCategory:           CategoryValidation,
	CodeCurrencyChanged:           CategoryValidation,
	CodeLastPaymentAccount:        CategoryValidation,
	CodeDuplicateName:             CategoryValidation,
	CodeInvalidName:               CategoryValidation,
	CodeUnsupportedCurrency:       CategoryValidation,
	CodeInvalidAccountKind:        CategoryValidation,
	CodeAccountKindChanged:        CategoryValidation,
	CodeInvalidSettlementAccount:  CategoryValidation,
	CodeSettlementChanged:         CategoryValidation,
	CodeInvalidIcon:               CategoryValidation,
	CodeInvalidSwatch:             CategoryValidation,
	CodeInvalidMerchant:           CategoryValidation,
	CodeInvalidHomeAmount:         CategoryValidation,
	CodeInvalidToAmount:           CategoryValidation,
	CodeNotCountable:              CategoryValidation,
	CodeArchivedAccount:           CategoryValidation,
	CodeBeforeOpeningDate:         CategoryValidation,
	CodeOpeningAfterTransaction:   CategoryValidation,
	CodeNotDeletable:              CategoryValidation,
	CodeInvalidTag:                CategoryValidation,
	CodeMarketRateUnavailable:     CategoryValidation,
	CodeInvalidSaleCost:           CategoryValidation,
	CodeAccountInUse:              CategoryValidation,
	CodeInvalidRecurring:          CategoryValidation,
	CodeRecurringInUse:            CategoryValidation,
	CodeRecurringEnded:            CategoryValidation,
	CodeBudgetExceeded:            CategoryValidation,
	CodeInvalidBudget:             CategoryValidation,
}

type Error struct {
	Category Category      `json:"category"`
	Code     Code          `json:"code"`
	Message  string        `json:"message"`
	Details  *ErrorDetails `json:"details,omitempty"`
}

type ErrorDetails struct {
	Missing    []MissingItem `json:"missing,omitempty"`
	Divergence *Divergence   `json:"divergence,omitempty"`
	KeyID      string        `json:"key_id,omitempty"`
}

type MissingItem struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	Date     string `json:"date"`
	Required bool   `json:"required"`
}

type Divergence struct {
	LocalSeq      uint64 `json:"local_seq"`
	LocalTxCount  int    `json:"local_tx_count"`
	RemoteSeq     uint64 `json:"remote_seq"`
	RemoteTxCount int    `json:"remote_tx_count"`
	PreviewError  string `json:"preview_error,omitempty"`
}

func NewError(code Code, message string) *Error {
	category, ok := codeCategories[code]
	if !ok {
		category = CategoryInternal
	}
	return &Error{Category: category, Code: code, Message: message}
}

func (e *Error) Error() string { return fmt.Sprintf("%s：%s", e.Code, e.Message) }

func (e *Error) ExitCode() int {
	switch {
	case e.Code == CodeSyncDiverged:
		return ExitDiverged
	case e.Code == CodeSyncAuthFailed:
		return ExitAuthFailed
	case e.Code == CodeCorruptRecoveryKey, e.Category == CategoryUsage, e.Category == CategoryValidation:
		return ExitUsage
	default:
		return ExitError
	}
}

func (e *Error) validate() error {
	if e.Code == "" || strings.TrimSpace(e.Message) == "" {
		return errors.New("錯誤物件必須帶 code 與 message")
	}
	if !slices.Contains(categories, e.Category) {
		return fmt.Errorf("錯誤碼 %s 的 category %q 不在固定清單", e.Code, e.Category)
	}
	if want, known := codeCategories[e.Code]; known && e.Category != want {
		return fmt.Errorf("錯誤碼 %s 的 category 是 %s，要 %s", e.Code, e.Category, want)
	}
	return nil
}

var (
	ErrInvalidOutput        = errors.New("kuramai 的標準輸出不是單一 JSON 封套")
	ErrTruncatedOutput      = errors.New("kuramai 的標準輸出不完整")
	ErrUnsupportedProtocol  = errors.New("不支援的 protocol_version")
	ErrInconsistentEnvelope = errors.New("kuramai 的封套內容不一致")
)

type ProtocolError struct {
	Reason   error
	ExitCode int
	Stderr   string
}

func (e *ProtocolError) Error() string {
	return fmt.Sprintf("%v（exit code %d）", e.Reason, e.ExitCode)
}

func (e *ProtocolError) Unwrap() error { return e.Reason }
