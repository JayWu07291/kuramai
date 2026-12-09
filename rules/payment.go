package rules

import "slices"

type AccountKind string

const (
	AccountCash       AccountKind = "cash"
	AccountBank       AccountKind = "bank"
	AccountICCard     AccountKind = "ic_card"
	AccountInvestment AccountKind = "investment"
)

var AccountKinds = []AccountKind{AccountCash, AccountBank, AccountICCard, AccountInvestment}

var accountKindLabels = map[AccountKind]string{
	AccountCash:       "現金帳戶",
	AccountBank:       "銀行帳戶",
	AccountICCard:     "電子票證帳戶",
	AccountInvestment: "投資帳戶",
}

func (k AccountKind) Label() string {
	if label, ok := accountKindLabels[k]; ok {
		return label
	}
	return string(k)
}

func (k AccountKind) valid() bool {
	return slices.Contains(AccountKinds, k)
}

type PaymentMethod string

const (
	MethodCash  PaymentMethod = "cash"
	MethodCard  PaymentMethod = "card"
	MethodRemit PaymentMethod = "remit"
	MethodEPay  PaymentMethod = "epay"
	MethodTap   PaymentMethod = "tap"
)

var PaymentMethods = []PaymentMethod{MethodCash, MethodCard, MethodRemit, MethodEPay, MethodTap}

var methodLabels = map[PaymentMethod]string{
	MethodCash:  "現金",
	MethodCard:  "刷卡",
	MethodRemit: "匯款",
	MethodEPay:  "電子支付",
	MethodTap:   "感應",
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

func AllowedMethods(kind AccountKind) []PaymentMethod {
	switch kind {
	case AccountCash:
		return []PaymentMethod{MethodCash}
	case AccountBank:
		return []PaymentMethod{MethodCard, MethodRemit, MethodEPay}
	case AccountICCard:
		return []PaymentMethod{MethodTap}
	}
	return []PaymentMethod{}
}

func MethodRule(kind AccountKind) string {
	switch kind {
	case AccountCash:
		return "現金帳戶只能用現金付款"
	case AccountBank:
		return "銀行帳戶只能刷卡、匯款或電子支付"
	case AccountICCard:
		return "電子票證帳戶只能感應付款"
	}
	return "投資帳戶不能記支出或收入"
}

func FitMethod(kind AccountKind, method PaymentMethod) PaymentMethod {
	allowed := AllowedMethods(kind)
	if len(allowed) == 0 {
		return ""
	}
	if slices.Contains(allowed, method) {
		return method
	}
	return allowed[0]
}
