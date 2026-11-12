package rules

import "slices"

// PaymentMethod 是付款方式：錢離開付款帳戶的途徑（GLOSSARY「付款方式」）。
type PaymentMethod string

const (
	MethodCash     PaymentMethod = "cash"
	MethodCard     PaymentMethod = "card"
	MethodTransfer PaymentMethod = "transfer"
	MethodEPay     PaymentMethod = "epay"
)

// PaymentMethods 是全部的付款方式，依畫面上的順序。
var PaymentMethods = []PaymentMethod{MethodCash, MethodCard, MethodTransfer, MethodEPay}

var methodLabels = map[PaymentMethod]string{
	MethodCash:     "現金",
	MethodCard:     "刷卡",
	MethodTransfer: "轉帳",
	MethodEPay:     "電子支付",
}

// Label 是付款方式在畫面上的名稱。不認得的付款方式回傳原本的字串。
func (m PaymentMethod) Label() string {
	if label, ok := methodLabels[m]; ok {
		return label
	}
	return string(m)
}

func (m PaymentMethod) valid() bool {
	return slices.Contains(PaymentMethods, m)
}

// AllowedMethods 是付款帳戶允許的付款方式：現金帳戶只能用現金付款，銀行帳戶只能刷卡、轉帳或電子支付。
func AllowedMethods(isCash bool) []PaymentMethod {
	if isCash {
		return []PaymentMethod{MethodCash}
	}
	return []PaymentMethod{MethodCard, MethodTransfer, MethodEPay}
}

// MethodRule 是付款面板和錯誤訊息裡說明的規則。
func MethodRule(isCash bool) string {
	if isCash {
		return "現金帳戶只能用現金付款"
	}
	return "銀行帳戶只能刷卡、轉帳或電子支付"
}

// FitMethod：帳戶允許時沿用 method，否則（包含空字串）改用帳戶允許的第一個。
func FitMethod(isCash bool, method PaymentMethod) PaymentMethod {
	allowed := AllowedMethods(isCash)
	if slices.Contains(allowed, method) {
		return method
	}
	return allowed[0]
}
