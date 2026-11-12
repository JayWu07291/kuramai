package rules_test

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

// 從 web/src 和 worker/src 的 payment.ts、worker/test/payment.test.ts 移植。

func TestCashAccountAllowsOnlyCash(t *testing.T) {
	if got := rules.AllowedMethods(true); !slices.Equal(got, []rules.PaymentMethod{rules.MethodCash}) {
		t.Errorf("現金帳戶允許 %v，要只有現金", got)
	}
}

func TestBankAccountAllowsCardTransferAndEPay(t *testing.T) {
	want := []rules.PaymentMethod{rules.MethodCard, rules.MethodTransfer, rules.MethodEPay}
	if got := rules.AllowedMethods(false); !slices.Equal(got, want) {
		t.Errorf("銀行帳戶允許 %v，要 %v", got, want)
	}
}

func TestFitMethodKeepsAnAllowedMethodOrUsesTheFirstAllowed(t *testing.T) {
	cases := []struct {
		name   string
		isCash bool
		method rules.PaymentMethod
		want   rules.PaymentMethod
	}{
		{"銀行帳戶沿用電子支付", false, rules.MethodEPay, rules.MethodEPay},
		{"銀行帳戶沒有付款方式時用刷卡", false, "", rules.MethodCard},
		{"銀行帳戶不能用現金，改用刷卡", false, rules.MethodCash, rules.MethodCard},
		{"現金帳戶沒有付款方式時用現金", true, "", rules.MethodCash},
		{"現金帳戶不能刷卡，改用現金", true, rules.MethodCard, rules.MethodCash},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := rules.FitMethod(c.isCash, c.method); got != c.want {
				t.Errorf("得到 %s，要 %s", got, c.want)
			}
		})
	}
}

func TestPaymentMethodLabels(t *testing.T) {
	want := map[rules.PaymentMethod]string{
		rules.MethodCash: "現金", rules.MethodCard: "刷卡", rules.MethodTransfer: "轉帳", rules.MethodEPay: "電子支付",
	}
	for m, label := range want {
		if got := m.Label(); got != label {
			t.Errorf("%s 的名稱是 %q，要 %q", m, got, label)
		}
	}
}

func TestMethodRuleExplainsTheAccountsRule(t *testing.T) {
	if got := rules.MethodRule(true); got != "現金帳戶只能用現金付款" {
		t.Errorf("現金帳戶的說明是 %q", got)
	}
	if got := rules.MethodRule(false); got != "銀行帳戶只能刷卡、轉帳或電子支付" {
		t.Errorf("銀行帳戶的說明是 %q", got)
	}
}
