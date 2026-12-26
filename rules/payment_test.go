package rules_test

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func TestEachAccountKindAllowsItsOwnPaymentMethods(t *testing.T) {
	t.Parallel()
	cases := map[rules.AccountKind][]rules.PaymentMethod{
		rules.AccountCash:       {rules.MethodCash},
		rules.AccountBank:       {rules.MethodCard, rules.MethodRemit, rules.MethodEPay},
		rules.AccountICCard:     {rules.MethodTap},
		rules.AccountInvestment: {},
	}
	for kind, want := range cases {
		if got := rules.AllowedMethods(kind); !slices.Equal(got, want) {
			t.Errorf("%s 允許 %v，要 %v", kind, got, want)
		}
	}
}

func TestFitMethodKeepsAnAllowedMethodOrUsesTheFirstAllowed(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		kind   rules.AccountKind
		method rules.PaymentMethod
		want   rules.PaymentMethod
	}{
		{"銀行帳戶沿用電子支付", rules.AccountBank, rules.MethodEPay, rules.MethodEPay},
		{"銀行帳戶沒有付款方式時用刷卡", rules.AccountBank, "", rules.MethodCard},
		{"銀行帳戶不能用現金，改用刷卡", rules.AccountBank, rules.MethodCash, rules.MethodCard},
		{"現金帳戶不能刷卡，改用現金", rules.AccountCash, rules.MethodCard, rules.MethodCash},
		{"電子票證帳戶一律感應", rules.AccountICCard, rules.MethodCash, rules.MethodTap},
		{"投資帳戶沒有付款方式", rules.AccountInvestment, rules.MethodCard, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := rules.FitMethod(c.kind, c.method); got != c.want {
				t.Errorf("得到 %q，要 %q", got, c.want)
			}
		})
	}
}

func TestPaymentMethodLabels(t *testing.T) {
	t.Parallel()
	want := map[rules.PaymentMethod]string{
		rules.MethodCash: "現金", rules.MethodCard: "刷卡", rules.MethodRemit: "匯款", rules.MethodEPay: "電子支付", rules.MethodTap: "感應",
	}
	for m, label := range want {
		if got := m.Label(); got != label {
			t.Errorf("%s 的名稱是 %q，要 %q", m, got, label)
		}
	}
}

func TestMethodRuleExplainsTheAccountsRule(t *testing.T) {
	t.Parallel()
	want := map[rules.AccountKind]string{
		rules.AccountCash:       "現金帳戶只能用現金付款",
		rules.AccountBank:       "銀行帳戶只能刷卡、匯款或電子支付",
		rules.AccountICCard:     "電子票證帳戶只能感應付款",
		rules.AccountInvestment: "投資帳戶不能記支出或收入",
	}
	for kind, rule := range want {
		if got := rules.MethodRule(kind); got != rule {
			t.Errorf("%s 的說明是 %q，要 %q", kind, got, rule)
		}
	}
}

func TestICCardPaysByTapAndInvestmentAccountCannotRecordExpenses(t *testing.T) {
	t.Parallel()
	e := expense("2026-11-12", "lunch", "easycard", 30*yen)
	e.PaymentMethod = rules.MethodTap
	if row := sentTransaction(t, emptyLedger(t), "tx", e); *row.PaymentMethod != rules.MethodTap || row.AccountDelta != -30*yen {
		t.Errorf("悠遊卡支出是 %+v", row)
	}
	e.PaymentAccountID, e.PaymentMethod = "broker", ""
	assertInputError(t, assemble(emptyLedger(t), newTx("tx", e)), rules.CodeInvalidPaymentAccount, "投資帳戶不能記支出或收入")
}
