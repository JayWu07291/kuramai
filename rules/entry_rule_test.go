package rules_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

// 從 worker/test/entry-rules.test.ts 移植：每種交易可以記和不能記的帳戶、付款方式、幣別組合。

var (
	twdCashLock = &rules.CurrencyLock{Currency: "TWD", Reason: "付款帳戶是現金，只能記台幣", Fixed: false}
	jpyCashLock = &rules.CurrencyLock{Currency: "JPY", Reason: "付款帳戶是現金（JPY），幣別固定為 JPY", Fixed: true}
	jpyBankLock = &rules.CurrencyLock{Currency: "JPY", Reason: "付款帳戶是玉山日圓活存，幣別固定為 JPY", Fixed: true}
	paidHome    = &rules.AmountBox{Currency: "TWD", Decimals: 0}
)

// incomeLock 是存入帳戶的幣別規則：原因寫「存入帳戶」。
func incomeLock(l *rules.CurrencyLock, reason string) *rules.CurrencyLock {
	c := *l
	c.Reason = reason
	return &c
}

func TestExpenseEntryRuleAllowsTheseCombinations(t *testing.T) {
	cases := []struct {
		name     string
		account  rules.PaymentAccount
		method   rules.PaymentMethod
		currency string
		want     rules.EntryAllowed
	}{
		{"台幣現金用現金付台幣", twdCash, rules.MethodCash, "TWD", rules.EntryAllowed{Mode: rules.ModeHome, Lock: twdCashLock, Currency: "TWD", Decimals: 0}},
		{"台幣銀行刷卡付台幣", twdBank, rules.MethodCard, "TWD", rules.EntryAllowed{Mode: rules.ModeHome, Currency: "TWD", Decimals: 0}},
		{"台幣銀行轉帳付台幣", twdBank, rules.MethodTransfer, "TWD", rules.EntryAllowed{Mode: rules.ModeHome, Currency: "TWD", Decimals: 0}},
		{"台幣銀行電子支付付台幣", twdBank, rules.MethodEPay, "TWD", rules.EntryAllowed{Mode: rules.ModeHome, Currency: "TWD", Decimals: 0}},
		{"台幣銀行刷卡付日圓是估算", twdBank, rules.MethodCard, "JPY", rules.EntryAllowed{Mode: rules.ModeEstimate, Currency: "JPY", Decimals: 2}},
		{"台幣銀行轉帳付美元是估算", twdBank, rules.MethodTransfer, "USD", rules.EntryAllowed{Mode: rules.ModeEstimate, Currency: "USD", Decimals: 2}},
		{"台幣銀行電子支付付日圓照實記，第二個框是實際台幣金額", twdBank, rules.MethodEPay, "JPY", rules.EntryAllowed{Mode: rules.ModePaid, Currency: "JPY", Decimals: 2, Second: paidHome}},
		{"日圓現金付日圓依換匯成本", jpyCash, rules.MethodCash, "JPY", rules.EntryAllowed{Mode: rules.ModeFxCost, Lock: jpyCashLock, Currency: "JPY", Decimals: 2}},
		{"日圓活存刷卡依換匯成本", jpyBank, rules.MethodCard, "JPY", rules.EntryAllowed{Mode: rules.ModeFxCost, Lock: jpyBankLock, Currency: "JPY", Decimals: 2}},
		{"日圓活存轉帳依換匯成本", jpyBank, rules.MethodTransfer, "JPY", rules.EntryAllowed{Mode: rules.ModeFxCost, Lock: jpyBankLock, Currency: "JPY", Decimals: 2}},
		{"日圓活存電子支付依換匯成本，不用輸入台幣", jpyBank, rules.MethodEPay, "JPY", rules.EntryAllowed{Mode: rules.ModeFxCost, Lock: jpyBankLock, Currency: "JPY", Decimals: 2}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := rules.CategorizedRule(rules.KindExpense, c.account, c.method, c.currency)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("得到 %+v，要 %+v", got, c.want)
			}
		})
	}
}

func TestIncomeEntryRuleAllowsTheseCombinations(t *testing.T) {
	cases := []struct {
		name     string
		account  rules.PaymentAccount
		currency string
		want     rules.EntryAllowed
	}{
		{"存進台幣現金", twdCash, "TWD", rules.EntryAllowed{Mode: rules.ModeHome, Lock: incomeLock(twdCashLock, "存入帳戶是現金，只能記台幣"), Currency: "TWD"}},
		{"存進台幣銀行", twdBank, "TWD", rules.EntryAllowed{Mode: rules.ModeHome, Currency: "TWD"}},
		{"外幣存進台幣銀行是估算", twdBank, "JPY", rules.EntryAllowed{Mode: rules.ModeEstimate, Currency: "JPY", Decimals: 2}},
		{"存進日圓現金依換匯成本", jpyCash, "JPY", rules.EntryAllowed{Mode: rules.ModeFxCost, Lock: incomeLock(jpyCashLock, "存入帳戶是現金（JPY），幣別固定為 JPY"), Currency: "JPY", Decimals: 2}},
		{"存進日圓活存依換匯成本", jpyBank, "JPY", rules.EntryAllowed{Mode: rules.ModeFxCost, Lock: incomeLock(jpyBankLock, "存入帳戶是玉山日圓活存，幣別固定為 JPY"), Currency: "JPY", Decimals: 2}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := rules.CategorizedRule(rules.KindIncome, c.account, "", c.currency)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("得到 %+v，要 %+v", got, c.want)
			}
		})
	}
}

// assertInputError 檢查 err 是代碼 code、訊息 message 的 InputError。message 是空字串時不比對訊息。
func assertInputError(t *testing.T, err error, code rules.ErrorCode, message string) {
	t.Helper()
	var ie *rules.InputError
	if !errors.As(err, &ie) {
		t.Fatalf("要 InputError（%s），收到 %v", code, err)
	}
	if ie.Code != code {
		t.Errorf("代碼是 %s，要 %s（%s）", ie.Code, code, ie.Message)
	}
	if message != "" && ie.Message != message {
		t.Errorf("訊息是 %q，要 %q", ie.Message, message)
	}
}

func TestCategorizedEntryRuleRejectsTheseCombinations(t *testing.T) {
	cases := []struct {
		name     string
		kind     rules.Kind
		account  rules.PaymentAccount
		method   rules.PaymentMethod
		currency string
		code     rules.ErrorCode
		message  string
	}{
		{"台幣現金刷卡", rules.KindExpense, twdCash, rules.MethodCard, "TWD", rules.CodeInvalidPaymentMethod, "現金帳戶只能用現金付款，不能用刷卡"},
		{"台幣現金轉帳", rules.KindExpense, twdCash, rules.MethodTransfer, "TWD", rules.CodeInvalidPaymentMethod, "現金帳戶只能用現金付款，不能用轉帳"},
		{"外幣現金刷卡", rules.KindExpense, jpyCash, rules.MethodCard, "JPY", rules.CodeInvalidPaymentMethod, "現金帳戶只能用現金付款，不能用刷卡"},
		{"外幣現金電子支付", rules.KindExpense, jpyCash, rules.MethodEPay, "JPY", rules.CodeInvalidPaymentMethod, "現金帳戶只能用現金付款，不能用電子支付"},
		{"台幣銀行現金付款", rules.KindExpense, twdBank, rules.MethodCash, "TWD", rules.CodeInvalidPaymentMethod, "銀行帳戶只能刷卡、轉帳或電子支付，不能用現金"},
		{"外幣銀行現金付款", rules.KindExpense, jpyBank, rules.MethodCash, "JPY", rules.CodeInvalidPaymentMethod, "銀行帳戶只能刷卡、轉帳或電子支付，不能用現金"},
		{"台幣現金付外幣", rules.KindExpense, twdCash, rules.MethodCash, "JPY", rules.CodeForeignCurrencyNotAllowed, "付款帳戶是現金，只能記台幣"},
		{"台幣現金收外幣", rules.KindIncome, twdCash, "", "USD", rules.CodeForeignCurrencyNotAllowed, "存入帳戶是現金，只能記台幣"},
		{"日圓帳戶付台幣", rules.KindExpense, jpyCash, rules.MethodCash, "TWD", rules.CodeCurrencyLocked, "付款帳戶是現金（JPY），幣別固定為 JPY"},
		{"日圓帳戶付美元", rules.KindExpense, jpyBank, rules.MethodCard, "USD", rules.CodeCurrencyLocked, "付款帳戶是玉山日圓活存，幣別固定為 JPY"},
		{"日圓帳戶收台幣", rules.KindIncome, jpyBank, "", "TWD", rules.CodeCurrencyLocked, "存入帳戶是玉山日圓活存，幣別固定為 JPY"},
		{"付款方式和幣別都不對時，先說付款方式", rules.KindExpense, jpyCash, rules.MethodCard, "TWD", rules.CodeInvalidPaymentMethod, ""},
		{"收入帶了付款方式", rules.KindIncome, twdBank, rules.MethodTransfer, "TWD", rules.CodeInvalidPaymentMethod, "收入沒有付款方式"},
		{"ATM 不是付款方式", rules.KindExpense, twdBank, "atm", "TWD", rules.CodeInvalidPaymentMethod, "付款方式只有現金（cash）、刷卡（card）、轉帳（transfer）、電子支付（epay）"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := rules.CategorizedRule(c.kind, c.account, c.method, c.currency)
			assertInputError(t, err, c.code, c.message)
		})
	}
}

func TestTransferEntryRuleAllowsTheseCombinations(t *testing.T) {
	cases := []struct {
		name     string
		from, to rules.PaymentAccount
		want     rules.EntryAllowed
	}{
		{"台幣銀行轉到台幣現金", twdBank, twdCash, rules.EntryAllowed{Mode: rules.ModeTransfer, Currency: "TWD"}},
		{"台幣現金轉到台幣銀行", twdCash, twdBank, rules.EntryAllowed{Mode: rules.ModeTransfer, Currency: "TWD"}},
		{"同幣別外幣帳戶之間，金額是原幣", jpyBank, jpyCash, rules.EntryAllowed{Mode: rules.ModeMoved, Currency: "JPY", Decimals: 2}},
		{"台幣銀行換日圓現金是兌換，第二個框是換到的日圓", twdBank, jpyCash, rules.EntryAllowed{Mode: rules.ModeExchange, Currency: "TWD", Second: &rules.AmountBox{Currency: "JPY", Decimals: 2}}},
		{"台幣現金換日圓活存是兌換", twdCash, jpyBank, rules.EntryAllowed{Mode: rules.ModeExchange, Currency: "TWD", Second: &rules.AmountBox{Currency: "JPY", Decimals: 2}}},
		{"日圓現金換回台幣，第二個框是換到的台幣", jpyCash, twdBank, rules.EntryAllowed{Mode: rules.ModeExchange, Currency: "JPY", Decimals: 2, Second: &rules.AmountBox{Currency: "TWD", Decimals: 0}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := rules.TransferRule(c.from, c.to)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("得到 %+v，要 %+v", got, c.want)
			}
		})
	}
}

func TestTransferEntryRuleRejectsTheseCombinations(t *testing.T) {
	cases := []struct {
		name     string
		from, to rules.PaymentAccount
		code     rules.ErrorCode
		message  string
	}{
		{"同一個帳戶", twdBank, twdBank, rules.CodeSameAccount, "轉出和轉入不能是同一個帳戶"},
		{"同一個外幣帳戶", jpyCash, jpyCash, rules.CodeSameAccount, "轉出和轉入不能是同一個帳戶"},
		{"日圓到美元", jpyCash, usdCash, rules.CodeCurrencyMismatch, "不同外幣之間不能直接兌換，請經過台幣帳戶"},
		{"美元到日圓", usdCash, jpyBank, rules.CodeCurrencyMismatch, "不同外幣之間不能直接兌換，請經過台幣帳戶"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := rules.TransferRule(c.from, c.to)
			assertInputError(t, err, c.code, c.message)
		})
	}
}
