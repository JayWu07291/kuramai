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

type MerchantRow struct {
	ID                   string  `json:"id"`
	Name                 string  `json:"name"`
	LastSubcategoryID    *string `json:"last_subcategory_id"`
	LastPaymentAccountID *string `json:"last_payment_account_id"`
	LastItem             *string `json:"last_item"`
}

type Prefill struct {
	SubcategoryID    string
	PaymentAccountID string
	Item             string
}

func merchantOf(s Settings, id string) (Merchant, bool) {
	return find(s.Merchants, func(m Merchant) bool { return m.ID == id })
}

func MerchantPrefill(merchantID string, s Settings) Prefill {
	m, ok := merchantOf(s, merchantID)
	if !ok {
		return Prefill{}
	}
	u := usable{Settings: s}
	p := Prefill{Item: m.Last.Item}
	if sub, ok := find(s.Subcategories, func(x Subcategory) bool { return x.ID == m.Last.SubcategoryID }); ok && !u.subcategoryArchived(sub) {
		p.SubcategoryID = sub.ID
	}
	if _, ok := u.paymentAccount(m.Last.PaymentAccountID); ok {
		p.PaymentAccountID = m.Last.PaymentAccountID
	}
	return p
}

func (s *settings) useMerchant(b built) {
	if b.merchant == nil {
		return
	}
	m, _ := merchantOf(*s.set, *b.merchant)
	m.Last = b.last
	s.saveMerchantState(m)
}

func (s *settings) saveMerchantState(m Merchant) {
	s.set.Merchants = upsert(s.set.Merchants, m, func(x Merchant) string { return x.ID })
	if !slices.Contains(s.merchants, m.ID) {
		s.merchants = append(s.merchants, m.ID)
	}
}

func (s *settings) merchantRows() []MerchantRow {
	rows := []MerchantRow{}
	for _, id := range s.merchants {
		m, _ := merchantOf(*s.set, id)
		rows = append(rows, MerchantRow{
			ID: m.ID, Name: m.Name,
			LastSubcategoryID: optional(m.Last.SubcategoryID), LastPaymentAccountID: optional(m.Last.PaymentAccountID), LastItem: optional(m.Last.Item),
		})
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
