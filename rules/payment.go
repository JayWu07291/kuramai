package rules

import "slices"

type PaymentMethod string

const (
	MethodCash     PaymentMethod = "cash"
	MethodCard     PaymentMethod = "card"
	MethodTransfer PaymentMethod = "transfer"
	MethodEPay     PaymentMethod = "epay"
)

var PaymentMethods = []PaymentMethod{MethodCash, MethodCard, MethodTransfer, MethodEPay}

var methodLabels = map[PaymentMethod]string{
	MethodCash:     "現金",
	MethodCard:     "刷卡",
	MethodTransfer: "轉帳",
	MethodEPay:     "電子支付",
}

func (m PaymentMethod) Label() string {
	if label, ok := methodLabels[m]; ok {
		return label
	}
	return string(m)
}

func (m PaymentMethod) valid() bool {
	return slices.Contains(PaymentMethods, m)
}

func AllowedMethods(isCash bool) []PaymentMethod {
	if isCash {
		return []PaymentMethod{MethodCash}
	}
	return []PaymentMethod{MethodCard, MethodTransfer, MethodEPay}
}

func MethodRule(isCash bool) string {
	if isCash {
		return "現金帳戶只能用現金付款"
	}
	return "銀行帳戶只能刷卡、轉帳或電子支付"
}

func FitMethod(isCash bool, method PaymentMethod) PaymentMethod {
	allowed := AllowedMethods(isCash)
	if slices.Contains(allowed, method) {
		return method
	}
	return allowed[0]
}
