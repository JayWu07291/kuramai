package rules

import (
	"fmt"
	"slices"
)

// 店家（GLOSSARY「店家」）：支出或收入發生的地方，例如鼎泰豐、全家、Amazon。交易可以不填店家，轉帳和兌換沒有店家。
// 店家只寫店或公司，不寫個人：付錢給個人時用對象暱稱（ADR-0003）。這是給使用者的說明，規則套件不檢查。
// 店家沒有自己的版本：送出時不進 targets，Worker 依 id upsert，後送出的覆蓋前面的（#149）。

// Merchant 是呼叫方讀到的一個店家。Last 開頭的欄位是自動帶入的偏好：上次在這家店記的交易的子類別、付款帳戶和品項，
// 空字串表示還沒有記過。
type Merchant struct {
	ID                   string
	Name                 string
	LastSubcategoryID    string
	LastPaymentAccountID string
	LastItem             string
}

// SaveMerchant 是新增店家或改名。Merchant.ID 不在 History 中時是新增。
// 自動帶入的偏好（Last 開頭的欄位）不看輸入：沿用 History，由記在這家店的交易更新。
type SaveMerchant struct {
	Merchant Merchant
}

func (SaveMerchant) change() {}

// MerchantRow 是 merchants 表的一列，依 id upsert。Last 開頭的欄位見 Merchant，沒有值時是 null。
type MerchantRow struct {
	ID                   string  `json:"id"`
	Name                 string  `json:"name"`
	LastSubcategoryID    *string `json:"last_subcategory_id"`
	LastPaymentAccountID *string `json:"last_payment_account_id"`
	LastItem             *string `json:"last_item"`
}

// Prefill 是選了店家時帶入記帳頁的內容。空字串表示不帶入，記帳頁保留目前的值。
type Prefill struct {
	SubcategoryID    string
	PaymentAccountID string
	Item             string
}

// MerchantPrefill 是選了店家 merchantID 時帶入的內容：上次在這家店記的交易的子類別、付款帳戶和品項。
// 封存的子類別（包含封存的主類別底下的）和封存的付款帳戶不在記帳頁上，所以不帶入。
func MerchantPrefill(merchantID string, h History) Prefill {
	m, ok := find(h.Merchants, func(m Merchant) bool { return m.ID == merchantID })
	if !ok {
		return Prefill{}
	}
	u := usable{History: h}
	p := Prefill{Item: m.LastItem}
	if s, ok := find(h.Subcategories, func(s Subcategory) bool { return s.ID == m.LastSubcategoryID }); ok && !u.subcategoryArchived(s) {
		p.SubcategoryID = s.ID
	}
	if _, ok := u.paymentAccount(m.LastPaymentAccountID); ok {
		p.PaymentAccountID = m.LastPaymentAccountID
	}
	return p
}

// useMerchant 把交易 b 記成它的店家上次的交易：之後選這家店時帶入 b 的子類別、付款帳戶和品項。
// 新增和修改都算：修改通常是更正剛記的那筆。沒有店家時不做事。
func (s *settings) useMerchant(b built) {
	if b.merchant == nil {
		return
	}
	m, _ := find(s.h.Merchants, func(m Merchant) bool { return m.ID == *b.merchant })
	m.LastSubcategoryID, m.LastPaymentAccountID, m.LastItem = b.last.SubcategoryID, b.last.PaymentAccountID, b.last.Item
	s.saveMerchantState(m)
}

// saveMerchantState 更新帳本中的店家。店家列在全部的修改套用後才產生（merchantRows）：
// 同一次送出可能先新增店家、再記一筆在這家店的交易，一個店家只送 1 列。
func (s *settings) saveMerchantState(m Merchant) {
	s.h.Merchants = upsert(s.h.Merchants, m, func(x Merchant) string { return x.ID })
	if !slices.Contains(s.merchants, m.ID) {
		s.merchants = append(s.merchants, m.ID)
	}
}

// merchantRows 是這次送出改過的店家的列，依第一次改到的順序。
func (s *settings) merchantRows() []MerchantRow {
	rows := []MerchantRow{}
	for _, id := range s.merchants {
		m, _ := find(s.h.Merchants, func(m Merchant) bool { return m.ID == id })
		rows = append(rows, MerchantRow{
			ID: m.ID, Name: m.Name,
			LastSubcategoryID: optional(m.LastSubcategoryID), LastPaymentAccountID: optional(m.LastPaymentAccountID), LastItem: optional(m.LastItem),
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
	// 依名稱選店家，同名就分不出來。
	if _, dup := find(s.h.Merchants, func(x Merchant) bool { return x.ID != m.ID && x.Name == m.Name }); dup {
		return inputError(CodeDuplicateName, fmt.Sprintf("已經有叫「%s」的店家", m.Name))
	}
	current, _ := find(s.h.Merchants, func(x Merchant) bool { return x.ID == m.ID })
	m.LastSubcategoryID, m.LastPaymentAccountID, m.LastItem = current.LastSubcategoryID, current.LastPaymentAccountID, current.LastItem
	s.saveMerchantState(m)
	return nil
}
