package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rules"
)

func readMeta(t *testing.T) cliproto.MetaResult {
	t.Helper()
	res, err := cliproto.Meta(context.Background(), newHarness(t).runner())
	if err != nil || res.Outcome != cliproto.OutcomeOK || res.Sync != nil {
		t.Fatalf("Meta() = %+v（%v）", res, err)
	}
	return res.Data
}

func codesOf(items []cliproto.LabeledCode) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Code
	}
	return out
}

func declaredKinds(t *testing.T) []string {
	t.Helper()
	var kinds []string
	for _, f := range parsePackage(t, "../../rules") {
		ast.Inspect(f, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			if typ, ok := spec.Type.(*ast.Ident); !ok || typ.Name != "Kind" {
				return true
			}
			for _, v := range spec.Values {
				kind, err := strconv.Unquote(v.(*ast.BasicLit).Value)
				if err != nil {
					t.Fatal(err)
				}
				kinds = append(kinds, kind)
			}
			return true
		})
	}
	return kinds
}

func TestMetaNeedsNoEnvAndTouchesNothing(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	want := []string{"account_kinds", "amount_scale", "currencies", "home_currency", "icons", "name_limits", "payment_methods", "swatch_count", "system_subcategories", "tx_kinds"}
	var first string
	for _, args := range [][]string{{"meta", "--json"}, {"--json", "meta"}, {"--env", "test", "meta", "--json"}, {"meta", "--env", "prod", "--json"}} {
		code, out, errOut := h.run(args...)
		env := mustEnvelope(t, code, out, errOut)
		if keys := dataKeys(t, env); code != 0 || !slices.Equal(keys, want) {
			t.Errorf("run(%v) = %d %v，要 %v", args, code, keys, want)
		}
		if first == "" {
			first = out
		}
		if out != first {
			t.Errorf("run(%v) 的內容與其他寫法不同", args)
		}
	}
	if entries, _ := os.ReadDir(h.dir); len(entries) != 0 {
		t.Errorf("meta 不得建立檔案：%v", entries)
	}
	if code, out, errOut := h.run("meta"); code != 0 || errOut != "" || !strings.Contains(out, "電子票證帳戶（ic_card）") {
		t.Errorf("文字模式 = %d %q %q", code, out, errOut)
	}
}

func TestMetaMatchesTheRules(t *testing.T) {
	t.Parallel()
	meta := readMeta(t)
	if meta.HomeCurrency != rules.HomeCurrency || meta.AmountScale != rules.AmountScale || meta.SwatchCount != rules.SwatchCount {
		t.Errorf("純量 = %s %d %d", meta.HomeCurrency, meta.AmountScale, meta.SwatchCount)
	}
	var currencies []string
	for _, c := range meta.Currencies {
		currencies = append(currencies, c.Code)
	}
	if !slices.Equal(currencies, rules.Currencies) || !slices.Equal(meta.Icons, rules.Icons) {
		t.Errorf("幣別 = %v，圖示 = %v", currencies, meta.Icons)
	}
	if kinds := declaredKinds(t); len(kinds) == 0 || !slices.Equal(codesOf(meta.TxKinds), kinds) {
		t.Errorf("交易種類 = %v，rules 宣告 %v", meta.TxKinds, kinds)
	}
	if len(meta.PaymentMethods) != len(rules.PaymentMethods) || len(meta.AccountKinds) != len(rules.AccountKinds) {
		t.Fatalf("付款方式 = %v，帳戶種類 = %v", meta.PaymentMethods, meta.AccountKinds)
	}
	for i, m := range rules.PaymentMethods {
		if got := meta.PaymentMethods[i]; got.Code != string(m) || got.Label != m.Label() {
			t.Errorf("付款方式 %s = %+v", m, got)
		}
	}
	for i, k := range rules.AccountKinds {
		got := meta.AccountKinds[i]
		var methods []string
		for _, m := range rules.AllowedMethods(k) {
			methods = append(methods, string(m))
		}
		if got.Code != string(k) || got.Label != k.Label() || got.PaymentMethods == nil || !slices.Equal(got.PaymentMethods, methods) {
			t.Errorf("帳戶種類 %s = %+v，付款方式要 %v", k, got, methods)
		}
	}
	var system []cliproto.SystemSubcategory
	for _, s := range rules.DefaultSettings().Subcategories {
		if s.IsSystem {
			system = append(system, cliproto.SystemSubcategory{ID: s.ID, Kind: string(s.Kind), Name: s.Name})
		}
	}
	if len(system) != 3 || !slices.Equal(meta.SystemSubcategories, system) {
		t.Errorf("系統子類別 = %v，要 %v", meta.SystemSubcategories, system)
	}
	if raw, err := json.Marshal(meta.AccountKinds[len(meta.AccountKinds)-1]); err != nil || !strings.Contains(string(raw), `"payment_methods":[]`) {
		t.Errorf("沒有付款方式的帳戶種類要輸出空陣列：%s", raw)
	}
}

func inputCode(err error) rules.ErrorCode {
	var input *rules.InputError
	if errors.As(err, &input) {
		return input.Code
	}
	return ""
}

func TestMetaNameLimitsAreTheOnesTheRulesEnforce(t *testing.T) {
	t.Parallel()
	limits := readMeta(t).NameLimits
	for _, tc := range []struct {
		name   string
		limit  int
		change func(string) rules.Change
	}{
		{"付款帳戶", limits.Account, func(n string) rules.Change {
			return rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "new", Name: n, Kind: rules.AccountCash, Currency: "TWD", Icon: "wallet"}}
		}},
		{"主類別", limits.Category, func(n string) rules.Change {
			return rules.SaveCategory{Category: rules.Category{ID: "new", Kind: rules.KindExpense, Name: n, Icon: "house"}}
		}},
		{"子類別", limits.Subcategory, func(n string) rules.Change {
			return rules.SaveSubcategory{Subcategory: rules.Subcategory{ID: "new", CategoryID: "food", Name: n, Icon: "soup", Swatch: 1}}
		}},
		{"店家", limits.Merchant, func(n string) rules.Change { return rules.SaveMerchant{Merchant: rules.Merchant{ID: "new", Name: n}} }},
		{"標籤", limits.Tag, func(n string) rules.Change { return rules.SaveTag{Tag: rules.Tag{ID: "new", Name: n}} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := openTestStore(t, t.TempDir()+"/test.db")
			defer func() { _ = s.Close() }()
			commit := func(runes int) error {
				_, err := s.Commit(context.Background(), []rules.Change{tc.change(strings.Repeat("字", runes))}, newHarness(t).now, rules.Rates{})
				return err
			}
			if err := commit(tc.limit + 1); inputCode(err) != rules.CodeInvalidName {
				t.Errorf("%d 個字得到 %v，要 %s", tc.limit+1, err, rules.CodeInvalidName)
			}
			if err := commit(tc.limit); err != nil {
				t.Errorf("%d 個字被擋下：%v", tc.limit, err)
			}
		})
	}
}

func TestMetaCountableMatchesTheRules(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	s := openTestStore(t, h.dir+"/test.db")
	defer func() { _ = s.Close() }()
	commit := func(s *ledger.Store, change rules.Change) error {
		_, err := s.Commit(context.Background(), []rules.Change{change}, h.now, rules.Rates{})
		return err
	}
	if err := commit(s, rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "settle", Name: "交割", Kind: rules.AccountBank, Currency: "TWD", Icon: "landmark"}}); err != nil {
		t.Fatal(err)
	}
	for i, kind := range readMeta(t).AccountKinds {
		account := rules.PaymentAccount{ID: kind.Code, Name: fmt.Sprintf("帳戶 %d", i), Kind: rules.AccountKind(kind.Code), Currency: "TWD", Icon: "wallet"}
		if account.Kind == rules.AccountInvestment {
			account.SettlementAccountID = "settle"
		}
		if err := commit(s, rules.SavePaymentAccount{Account: account}); err != nil {
			t.Fatal(err)
		}
		err := commit(s, rules.NewTransaction{TxID: "count-" + kind.Code, CreatedAt: h.now, Entry: rules.CashCount{Date: "2026-11-10", PaymentAccountID: kind.Code}})
		if rejected := inputCode(err) == rules.CodeNotCountable; rejected == kind.Countable || (err != nil && !rejected) {
			t.Errorf("%s countable=%t，但盤點得到 %v", kind.Code, kind.Countable, err)
		}
	}
}
