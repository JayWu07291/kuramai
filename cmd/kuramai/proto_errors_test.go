package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/internal/dpapi"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/reconcile"
	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

func parsePackage(t *testing.T, dir string) []*ast.File {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	return files
}

func declaredErrorCodes(t *testing.T) []string {
	t.Helper()
	var codes []string
	for _, f := range parsePackage(t, "../../rules") {
		ast.Inspect(f, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			if typ, ok := spec.Type.(*ast.Ident); !ok || typ.Name != "ErrorCode" {
				return true
			}
			for _, v := range spec.Values {
				code, err := strconv.Unquote(v.(*ast.BasicLit).Value)
				if err != nil {
					t.Fatal(err)
				}
				codes = append(codes, code)
			}
			return true
		})
	}
	return codes
}

func declaredErrors(t *testing.T, dir string, typed bool) []string {
	t.Helper()
	var names []string
	for _, f := range parsePackage(t, dir) {
		for name, obj := range topLevelNames(f) {
			if obj && (strings.HasPrefix(name, "Err") || typed && ast.IsExported(name) && strings.HasSuffix(name, "Error")) {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	return names
}

func topLevelNames(f *ast.File) map[string]bool {
	names := map[string]bool{}
	for _, d := range f.Decls {
		gen, ok := d.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gen.Specs {
			switch spec := spec.(type) {
			case *ast.ValueSpec:
				for _, n := range spec.Names {
					names[n.Name] = true
				}
			case *ast.TypeSpec:
				names[spec.Name.Name] = true
			}
		}
	}
	return names
}

func TestEveryRulesErrorCodeMapsOneToOne(t *testing.T) {
	t.Parallel()
	codes := declaredErrorCodes(t)
	if len(codes) != 41 {
		t.Fatalf("rules 宣告 %d 個 ErrorCode，協定定案 41 個；新增或移除時要一併更新 cliproto", len(codes))
	}
	for _, code := range codes {
		err := fmt.Errorf("第 3 列匯入失敗：%w", &rules.InputError{Code: rules.ErrorCode(code), Message: "原因"})
		got := protoError(err)
		if string(got.Code) != code || got.Category != "validation" || got.Message != "第 3 列匯入失敗：原因" {
			t.Errorf("%s 映射成 %+v", code, got)
		}
		if classifyExit(err) != 2 {
			t.Errorf("%s 的 exit code = %d，要 2", code, classifyExit(err))
		}
	}
	if got := protoError(&rules.InputError{Code: "NOT_IN_PROTOCOL", Message: "x"}); got.Code != "INTERNAL_ERROR" {
		t.Errorf("協定沒有的規則碼映射成 %+v", got)
	}
}

func TestMissingErrorListsEveryItem(t *testing.T) {
	t.Parallel()
	err := fmt.Errorf("寫入：%w", &rules.MissingError{Items: []rules.MissingItem{
		{Kind: rules.MissingMarketRate, ID: "JPY", Date: "2026-11-10", Required: true},
		{Kind: rules.MissingMarketRate, ID: "USD", Date: "2026-11-11"},
	}})
	got := protoError(err)
	want := []cliproto.MissingItem{
		{Kind: "market_rate", ID: "JPY", Date: "2026-11-10", Required: true},
		{Kind: "market_rate", ID: "USD", Date: "2026-11-11"},
	}
	if got.Category != "missing" || got.Code != "MISSING_DATA" || got.Details == nil || !slices.Equal(got.Details.Missing, want) {
		t.Errorf("得到 %+v", got)
	}
	if classifyExit(err) != 1 {
		t.Errorf("exit code = %d，要 1", classifyExit(err))
	}
}

func TestEverySyncAndLedgerErrorMapsToAStableCode(t *testing.T) {
	t.Parallel()
	type mapping struct {
		err      error
		category cliproto.Category
		code     cliproto.Code
		exit     int
	}
	syncErrors := map[string]mapping{
		"ErrPreconditionFailed":     {kuramaisync.ErrPreconditionFailed, "sync", "SYNC_DIVERGED", 3},
		"ErrDiverged":               {kuramaisync.ErrDiverged, "sync", "SYNC_DIVERGED", 3},
		"ErrAuthFailed":             {kuramaisync.ErrAuthFailed, "auth", "SYNC_AUTH_FAILED", 4},
		"ErrNotPaired":              {kuramaisync.ErrNotPaired, "auth", "SYNC_NOT_PAIRED", 1},
		"ErrStateUnknown":           {kuramaisync.ErrStateUnknown, "sync", "SYNC_STATE_UNKNOWN", 1},
		"ErrEnvMismatch":            {kuramaisync.ErrEnvMismatch, "auth", "ENV_MISMATCH", 1},
		"ErrCorruptRecoveryKey":     {kuramaisync.ErrCorruptRecoveryKey, "auth", "CORRUPT_RECOVERY_KEY", 2},
		"ErrCorruptSnapshot":        {kuramaisync.ErrCorruptSnapshot, "sync", "CORRUPT_SNAPSHOT", 1},
		"ErrInvalidPairing":         {kuramaisync.ErrInvalidPairing, "auth", "INVALID_PAIRING", 1},
		"ErrObjectNotFound":         {kuramaisync.ErrObjectNotFound, "sync", "SNAPSHOT_NOT_FOUND", 1},
		"ErrRecoveryKeyRequired":    {kuramaisync.ErrRecoveryKeyRequired{KeyID: "ab12"}, "auth", "RECOVERY_KEY_REQUIRED", 1},
		"ErrUnsupportedUserVersion": {kuramaisync.ErrUnsupportedUserVersion, "internal", "UNSUPPORTED_SCHEMA", 1},
		"ErrVersionConflict":        {kuramaisync.ErrVersionConflict, "conflict", "VERSION_CONFLICT", 1},
	}
	ledgerErrors := map[string]mapping{
		"ErrNotFound":               {view.ErrNotFound, "missing", "NOT_FOUND", 1},
		"ErrUnsupportedUserVersion": {view.ErrUnsupportedUserVersion, "internal", "UNSUPPORTED_SCHEMA", 1},
		"ErrVersionConflict":        {view.ErrVersionConflict, "conflict", "VERSION_CONFLICT", 1},
	}
	reconcileErrors := map[string]mapping{
		"ErrUnmappedCounterparty":   {reconcile.ErrUnmappedCounterparty, "validation", "UNMAPPED_COUNTERPARTY", 2},
		"UnmappedCounterpartyError": {&reconcile.UnmappedCounterpartyError{Names: []string{"王○明"}}, "validation", "UNMAPPED_COUNTERPARTY", 2},
		"ErrBalanceMismatch":        {reconcile.ErrBalanceMismatch, "conflict", "BALANCE_MISMATCH", 1},
		"BalanceMismatchError":      {&reconcile.BalanceMismatchError{}, "conflict", "BALANCE_MISMATCH", 1},
		"ErrSessionExists":          {reconcile.ErrSessionExists, "conflict", "SESSION_EXISTS", 1},
		"ErrSessionNotFound":        {reconcile.ErrSessionNotFound, "missing", "NOT_FOUND", 1},
		"ErrIncorrectPassword":      {reconcile.ErrIncorrectPassword, "auth", "PDF_WRONG_PASSWORD", 1},
		"ErrProfileNotFound":        {reconcile.ErrProfileNotFound, "missing", "NOT_FOUND", 1},
		"ErrPasswordNotFound":       {reconcile.ErrPasswordNotFound, "missing", "NOT_FOUND", 1},
		"ErrNicknameNotFound":       {reconcile.ErrNicknameNotFound, "missing", "NOT_FOUND", 1},
		"ErrInvalidNickname":        {reconcile.ErrInvalidNickname, "validation", "INVALID_NICKNAME", 2},
		"ErrAccountMismatch":        {reconcile.ErrAccountMismatch, "usage", "USAGE_ERROR", 2},
		"ErrItemNotFound":           {reconcile.ErrItemNotFound, "missing", "NOT_FOUND", 1},
		"ErrStaleSession":           {reconcile.ErrStaleSession, "conflict", "VERSION_CONFLICT", 1},
		"ErrPendingItems":           {reconcile.ErrPendingItems, "conflict", "PENDING_ITEMS", 1},
		"ErrInvalidResolution":      {reconcile.ErrInvalidResolution, "validation", "INVALID_RESOLUTION", 2},
		"ErrSettleUnsupported":      {reconcile.ErrSettleUnsupported, "internal", "SETTLE_UNSUPPORTED", 1},
		"ErrEnvMismatch":            {reconcile.ErrEnvMismatch, "auth", "ENV_MISMATCH", 1},
		"ErrStoreNotEmpty":          {reconcile.ErrStoreNotEmpty, "conflict", "RECONCILE_DATA_EXISTS", 1},
		"ErrSessionConflict":        {reconcile.ErrSessionConflict, "conflict", "SESSION_CONFLICT", 1},
		"ErrExternalIDConflict":     {reconcile.ErrExternalIDConflict, "conflict", "EXTERNAL_ID_CONFLICT", 1},
		"ErrUnsafePath":             {reconcile.ErrUnsafePath, "internal", "UNSAFE_PATH", 1},
		"ErrInputTooLarge":          {reconcile.ErrInputTooLarge, "validation", "INPUT_TOO_LARGE", 2},
	}
	dpapiErrors := map[string]mapping{"ErrUnsealFailed": {dpapi.ErrUnsealFailed, "auth", "SAVED_PASSWORD_UNREADABLE", 1}}
	for dir, table := range map[string]map[string]mapping{
		"../../sync": syncErrors, "../../ledger/view": ledgerErrors, "../../ledger": {}, "../../reconcile": reconcileErrors, "../../internal/dpapi": dpapiErrors,
	} {
		if declared, tested := declaredErrors(t, dir, dir != "../../sync"), slices.Sorted(maps.Keys(table)); !slices.Equal(declared, tested) {
			t.Errorf("%s 匯出的錯誤 %v，映射表有 %v", dir, declared, tested)
		}
		for name, m := range table {
			for _, err := range []error{m.err, fmt.Errorf("外層：%w", m.err)} {
				got := protoError(err)
				if got.Category != m.category || got.Code != m.code || got.Message == "" || classifyExit(err) != m.exit {
					t.Errorf("%s 映射成 %+v（exit %d），要 %+v", name, got, classifyExit(err), m)
				}
			}
		}
	}
	if d := protoError(kuramaisync.ErrRecoveryKeyRequired{KeyID: "ab12"}).Details; d == nil || d.KeyID != "ab12" {
		t.Errorf("RECOVERY_KEY_REQUIRED 的 details = %+v", d)
	}
	unmapped := protoError(&reconcile.UnmappedCounterpartyError{Names: []string{"王○明"}})
	if unmapped.Details == nil || unmapped.Details.UnmappedCount != 1 || unmapped.Details.UnmappedNames != nil || strings.Contains(unmapped.Message, "王") {
		t.Errorf("UNMAPPED_COUNTERPARTY = %+v，預設不得有姓名", unmapped)
	}
	revealed := protoError(fmt.Errorf("外層：%w", revealUnmapped(&reconcile.UnmappedCounterpartyError{Names: []string{"王○明"}})))
	if revealed.Details == nil || revealed.Details.UnmappedCount != 1 || !slices.Equal(revealed.Details.UnmappedNames, []string{"王○明"}) || strings.Contains(revealed.Message, "王") {
		t.Errorf("顯示姓名的 UNMAPPED_COUNTERPARTY = %+v，姓名只能在 details", revealed)
	}
	mismatch := protoError(&reconcile.BalanceMismatchError{BalanceAssertion: reconcile.BalanceAssertion{EndingDate: "2026-11-30", ExpectedEndingMilli: 5, ComputedEndingMilli: 7, DiffMilli: -2}})
	if want := (&cliproto.BalanceMismatch{EndingDate: "2026-11-30", ExpectedMilli: 5, ComputedMilli: 7, DeltaMilli: -2}); mismatch.Details == nil || !reflect.DeepEqual(mismatch.Details.BalanceMismatch, want) {
		t.Errorf("BALANCE_MISMATCH = %+v", mismatch)
	}
}

func TestFallbackCodesKeepKnownAndFileErrors(t *testing.T) {
	t.Parallel()
	_, missing := os.Open(filepath.Join(t.TempDir(), "missing"))
	for name, tc := range map[string]struct {
		err  error
		want cliproto.Code
	}{
		"沒有分類":             {errors.New("第 3 列的日期無法解讀"), "INVALID_STATEMENT"},
		"已有錯誤碼":            {fmt.Errorf("外層：%w", reconcile.ErrInputTooLarge), "INPUT_TOO_LARGE"},
		"DPAPI 解密失敗帶系統錯誤碼": {fmt.Errorf("外層：%w", fmt.Errorf("%w: %w", dpapi.ErrUnsealFailed, syscall.Errno(13))), "SAVED_PASSWORD_UNREADABLE"},
		"檔案錯誤":             {fmt.Errorf("外層：%w", missing), "INTERNAL_ERROR"},
	} {
		if got := protoError(withFallbackCode(cliproto.CodeInvalidStatement, tc.err)); got.Code != tc.want {
			t.Errorf("%s 映射成 %+v，要 %s", name, got, tc.want)
		}
	}
	if withFallbackCode(cliproto.CodeInvalidStatement, nil) != nil {
		t.Error("沒有錯誤時產生了錯誤")
	}
}

func TestJoinedAndGenericErrorsKeepTheExitContract(t *testing.T) {
	t.Parallel()
	info := &kuramaisync.DivergenceInfo{LocalSeq: 2, LocalTxCount: 5, RemoteSeq: 3,
		RemotePreview: kuramaisync.SnapshotPreview{TxCount: 6}, PreviewError: "解不開"}
	diverged := &syncFailure{err: errors.Join(kuramaisync.ErrDiverged, kuramaisync.ErrRecoveryKeyRequired{KeyID: "x"}, kuramaisync.ErrStateUnknown), divergence: info}
	got := protoError(diverged)
	want := &cliproto.ErrorDetails{Divergence: &cliproto.Divergence{LocalSeq: 2, LocalTxCount: 5, RemoteSeq: 3, RemoteTxCount: 6, PreviewError: "解不開"}}
	if got.Code != "SYNC_DIVERGED" || !reflect.DeepEqual(got.Details, want) {
		t.Errorf("分歧映射成 %+v", got)
	}
	for _, tc := range []struct {
		err      error
		category cliproto.Category
		code     cliproto.Code
		exit     int
	}{
		{usageErrorf("旗標不對"), "usage", "USAGE_ERROR", 2},
		{errors.Join(kuramaisync.ErrAuthFailed, kuramaisync.ErrStateUnknown), "auth", "SYNC_AUTH_FAILED", 4},
		{&syncFailure{err: errors.New("dial tcp: timeout")}, "sync", "SYNC_FAILED", 1},
		{errors.New("磁碟已滿"), "internal", "INTERNAL_ERROR", 1},
	} {
		got := protoError(tc.err)
		if got.Category != tc.category || got.Code != tc.code || classifyExit(tc.err) != tc.exit {
			t.Errorf("%v 映射成 %+v（exit %d）", tc.err, got, classifyExit(tc.err))
		}
	}
}
