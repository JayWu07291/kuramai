package main

import (
	"errors"
	"strings"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

var validationCodes = map[rules.ErrorCode]cliproto.Code{
	rules.CodeCurrencyLocked:            cliproto.CodeCurrencyLocked,
	rules.CodeCurrencyMismatch:          cliproto.CodeCurrencyMismatch,
	rules.CodeForeignCurrencyNotAllowed: cliproto.CodeForeignCurrencyNotAllowed,
	rules.CodeSameAccount:               cliproto.CodeSameAccount,
	rules.CodeInvalidPaymentMethod:      cliproto.CodeInvalidPaymentMethod,
	rules.CodeInvalidPaymentAccount:     cliproto.CodeInvalidPaymentAccount,
	rules.CodeInvalidSubcategory:        cliproto.CodeInvalidSubcategory,
	rules.CodeInvalidAmount:             cliproto.CodeInvalidAmount,
	rules.CodeInvalidDate:               cliproto.CodeInvalidDate,
	rules.CodeKindChanged:               cliproto.CodeKindChanged,
	rules.CodeArchiveInstead:            cliproto.CodeArchiveInstead,
	rules.CodeSystemSubcategory:         cliproto.CodeSystemSubcategory,
	rules.CodeInvalidCategory:           cliproto.CodeInvalidCategory,
	rules.CodeCurrencyChanged:           cliproto.CodeCurrencyChanged,
	rules.CodeLastPaymentAccount:        cliproto.CodeLastPaymentAccount,
	rules.CodeDuplicateName:             cliproto.CodeDuplicateName,
	rules.CodeInvalidName:               cliproto.CodeInvalidName,
	rules.CodeUnsupportedCurrency:       cliproto.CodeUnsupportedCurrency,
	rules.CodeInvalidAccountKind:        cliproto.CodeInvalidAccountKind,
	rules.CodeAccountKindChanged:        cliproto.CodeAccountKindChanged,
	rules.CodeInvalidSettlementAccount:  cliproto.CodeInvalidSettlementAccount,
	rules.CodeSettlementChanged:         cliproto.CodeSettlementChanged,
	rules.CodeInvalidIcon:               cliproto.CodeInvalidIcon,
	rules.CodeInvalidSwatch:             cliproto.CodeInvalidSwatch,
	rules.CodeInvalidMerchant:           cliproto.CodeInvalidMerchant,
	rules.CodeInvalidHomeAmount:         cliproto.CodeInvalidHomeAmount,
	rules.CodeInvalidToAmount:           cliproto.CodeInvalidToAmount,
	rules.CodeNotCountable:              cliproto.CodeNotCountable,
	rules.CodeArchivedAccount:           cliproto.CodeArchivedAccount,
	rules.CodeBeforeOpeningDate:         cliproto.CodeBeforeOpeningDate,
	rules.CodeOpeningAfterTransaction:   cliproto.CodeOpeningAfterTransaction,
	rules.CodeNotDeletable:              cliproto.CodeNotDeletable,
	rules.CodeInvalidTag:                cliproto.CodeInvalidTag,
	rules.CodeMarketRateUnavailable:     cliproto.CodeMarketRateUnavailable,
	rules.CodeInvalidSaleCost:           cliproto.CodeInvalidSaleCost,
	rules.CodeAccountInUse:              cliproto.CodeAccountInUse,
	rules.CodeInvalidRecurring:          cliproto.CodeInvalidRecurring,
	rules.CodeRecurringInUse:            cliproto.CodeRecurringInUse,
	rules.CodeRecurringEnded:            cliproto.CodeRecurringEnded,
	rules.CodeBudgetExceeded:            cliproto.CodeBudgetExceeded,
	rules.CodeInvalidBudget:             cliproto.CodeInvalidBudget,
}

var sentinelErrors = []struct {
	err     error
	code    cliproto.Code
	message string
}{
	{kuramaisync.ErrCorruptRecoveryKey, cliproto.CodeCorruptRecoveryKey, "復原金鑰損毀"},
	{kuramaisync.ErrAuthFailed, cliproto.CodeSyncAuthFailed, "R2 憑證驗證失敗（403）"},
	{kuramaisync.ErrDiverged, cliproto.CodeSyncDiverged, "本機與雲端的帳本版本分歧"},
	{kuramaisync.ErrPreconditionFailed, cliproto.CodeSyncDiverged, "雲端已有相同序號的快照"},
	{kuramaisync.ErrCorruptSnapshot, cliproto.CodeCorruptSnapshot, "雲端快照損毀"},
	{kuramaisync.ErrEnvMismatch, cliproto.CodeEnvMismatch, "配對環境不符"},
	{kuramaisync.ErrInvalidPairing, cliproto.CodeInvalidPairing, "配對字串無效"},
	{kuramaisync.ErrObjectNotFound, cliproto.CodeSnapshotNotFound, "雲端沒有這份快照"},
	{kuramaisync.ErrNotPaired, cliproto.CodeSyncNotPaired, "這個環境尚未配對"},
	{view.ErrNotFound, cliproto.CodeNotFound, "找不到指定的資料"},
	{view.ErrVersionConflict, cliproto.CodeVersionConflict, "帳本版本已經改變"},
	{view.ErrUnsupportedUserVersion, cliproto.CodeUnsupportedSchema, "帳本格式比這版 kuramai 新"},
	{kuramaisync.ErrStateUnknown, cliproto.CodeSyncStateUnknown, "同步狀態不明"},
}

func classifyExit(err error) int {
	var partial *partialError
	if errors.As(err, &partial) {
		return exitPartial
	}
	return protoError(err).ExitCode()
}

func protoError(err error) *cliproto.Error { return redactError(classifyError(err)) }

func classifyError(err error) *cliproto.Error {
	var usage usageError
	if errors.As(err, &usage) {
		return cliproto.NewError(cliproto.CodeUsage, err.Error())
	}
	var conflict conflictError
	if errors.As(err, &conflict) {
		return cliproto.NewError(cliproto.CodeVersionConflict, err.Error())
	}
	var input *rules.InputError
	if errors.As(err, &input) {
		code, ok := validationCodes[input.Code]
		if !ok {
			code = cliproto.CodeInternal
		}
		return cliproto.NewError(code, strings.Replace(err.Error(), input.Error(), input.Message, 1))
	}
	var missing *rules.MissingError
	if errors.As(err, &missing) {
		return missingError(err, missing)
	}
	return syncOrLedgerError(err)
}

func missingError(err error, missing *rules.MissingError) *cliproto.Error {
	items := make([]cliproto.MissingItem, len(missing.Items))
	for i, it := range missing.Items {
		items[i] = cliproto.MissingItem{Kind: string(it.Kind), ID: it.ID, Date: it.Date, Required: it.Required}
	}
	e := cliproto.NewError(cliproto.CodeMissingData, err.Error())
	e.Details = &cliproto.ErrorDetails{Missing: items}
	return e
}

func syncOrLedgerError(err error) *cliproto.Error {
	var failure *syncFailure
	isSync := errors.As(err, &failure)
	var needKey kuramaisync.ErrRecoveryKeyRequired
	needsKey := errors.As(err, &needKey)
	for _, s := range sentinelErrors {
		if !errors.Is(err, s.err) || (needsKey && s.code != cliproto.CodeSyncDiverged) {
			continue
		}
		e := cliproto.NewError(s.code, describe(s.message, s.err, err))
		if s.code == cliproto.CodeSyncDiverged && isSync {
			e.Details = divergenceDetails(failure.divergence)
		}
		return e
	}
	switch {
	case needsKey:
		e := cliproto.NewError(cliproto.CodeRecoveryKeyRequired, err.Error())
		e.Details = &cliproto.ErrorDetails{KeyID: needKey.KeyID}
		return e
	case isSync:
		return cliproto.NewError(cliproto.CodeSyncFailed, "同步失敗："+err.Error())
	default:
		return cliproto.NewError(cliproto.CodeInternal, "執行失敗："+err.Error())
	}
}

func describe(message string, sentinel, err error) string {
	if err.Error() == sentinel.Error() {
		return message
	}
	return message + "：" + err.Error()
}

func divergenceDetails(info *kuramaisync.DivergenceInfo) *cliproto.ErrorDetails {
	if info == nil {
		return nil
	}
	return &cliproto.ErrorDetails{Divergence: &cliproto.Divergence{
		LocalSeq:      info.LocalSeq,
		LocalTxCount:  info.LocalTxCount,
		RemoteSeq:     info.RemoteSeq,
		RemoteTxCount: info.RemotePreview.TxCount,
		PreviewError:  info.PreviewError,
	}}
}
