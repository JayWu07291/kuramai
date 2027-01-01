package rules

import (
	"fmt"
	"slices"
)

type Merchant struct {
	ID   string
	Name string
	Last Prefill
}

type SaveMerchant struct {
	Merchant Merchant
}

func (SaveMerchant) change() {}

type Prefill struct {
	SubcategoryID    string
	PaymentAccountID string
	PaymentMethod    PaymentMethod
	Item             string
}

func merchantOf(s Settings, id string) (Merchant, bool) {
	return find(s.Merchants, func(m Merchant) bool { return m.ID == id })
}

func MerchantLast(merchantID string, s Settings, live map[string]Prefill) Prefill {
	m, ok := merchantOf(s, merchantID)
	if !ok {
		return Prefill{}
	}
	if live != nil {
		return live[merchantID]
	}
	return m.Last
}

func MerchantPrefill(merchantID string, s Settings) Prefill {
	return MerchantPrefillWith(merchantID, s, nil)
}

func MerchantPrefillWith(merchantID string, s Settings, live map[string]Prefill) Prefill {
	last := MerchantLast(merchantID, s, live)
	u := usable{Settings: s}
	p := Prefill{Item: last.Item}
	if sub, ok := find(s.Subcategories, func(x Subcategory) bool { return x.ID == last.SubcategoryID }); ok && !u.subcategoryArchived(sub) {
		p.SubcategoryID = sub.ID
	}
	if a, ok := u.paymentAccount(last.PaymentAccountID); ok && a.Kind != AccountInvestment {
		p.PaymentAccountID = a.ID
		if slices.Contains(AllowedMethods(a.Kind), last.PaymentMethod) {
			p.PaymentMethod = last.PaymentMethod
		}
	}
	return p
}

func (s *settings) useMerchant(id string, last Prefill) {
	m, _ := merchantOf(*s.set, id)
	m.Last = last
	s.saveMerchantState(m)
}

func (s *settings) saveMerchantState(m Merchant) {
	s.set.Merchants = upsert(s.set.Merchants, m, func(x Merchant) string { return x.ID })
	if !slices.Contains(s.merchants, m.ID) {
		s.merchants = append(s.merchants, m.ID)
	}
}

func (s *settings) merchantRows() []Merchant {
	var rows []Merchant
	for _, id := range s.merchants {
		m, _ := merchantOf(*s.set, id)
		rows = append(rows, m)
	}
	return rows
}

func (s *settings) saveMerchant(m Merchant) error {
	if err := s.once("merchants", m.ID); err != nil {
		return err
	}
	var err error
	if m.Name, err = nameOf(m.Name, "店家", 30); err != nil {
		return err
	}
	if _, dup := find(s.set.Merchants, func(x Merchant) bool { return x.ID != m.ID && x.Name == m.Name }); dup {
		return inputError(CodeDuplicateName, fmt.Sprintf("已經有叫「%s」的店家", m.Name))
	}
	current, _ := merchantOf(*s.set, m.ID)
	m.Last = current.Last
	s.saveMerchantState(m)
	return nil
}
