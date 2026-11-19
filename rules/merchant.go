package rules

import (
	"fmt"
	"slices"
)

// 店家（GLOSSARY「店家」）：支出或收入發生的地方，例如鼎泰豐、全家、Amazon。交易可以不填店家，轉帳和兌換沒有店家。
// 店家只寫店或公司，不寫個人：付錢給個人時用對象暱稱（ADR-0003）。這是給使用者的說明，規則套件不檢查。
// 店家沒有自己的版本：送出時不進 targets，Worker 依 id upsert，後送出的覆蓋前面的（#149）。

// Merchant 是呼叫方讀到的一個店家。Last 是自動帶入的偏好：上次在這家店記的交易的子類別、付款帳戶和品項，
// 欄位是空字串表示還沒有記過。
type Merchant struct {
	ID   string
	Name string
	Last Prefill
}

// SaveMerchant 是新增店家或改名。Merchant.ID 不在設定中時是新增。
// 自動帶入的偏好（Merchant.Last）不看輸入：沿用設定，由記在這家店的交易更新。
type SaveMerchant struct {
	Merchant Merchant
}

func (SaveMerchant) change() {}

// MerchantRow 是 merchants 表的一列，依 id upsert。last_ 開頭的欄位是 Merchant.Last，沒有值時是 null。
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

func merchantOf(s Settings, id string) (Merchant, bool) {
	return find(s.Merchants, func(m Merchant) bool { return m.ID == id })
}

// MerchantPrefill 是選了店家 merchantID 時帶入的內容：上次在這家店記的交易的子類別、付款帳戶和品項。
// 封存的子類別（包含封存的主類別底下的）和封存的付款帳戶不在記帳頁上，所以不帶入。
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

// useMerchant 把交易 b 記成它的店家上次的交易：之後選這家店時帶入 b 的子類別、付款帳戶和品項。
// 只有新增的交易呼叫它（見 Ledger.Assemble）。沒有店家時不做事。
func (s *settings) useMerchant(b built) {
	if b.merchant == nil {
		return
	}
	m, _ := merchantOf(*s.set, *b.merchant)
	m.Last = b.last
	s.saveMerchantState(m)
}

// saveMerchantState 更新帳本中的店家。店家列在全部的修改套用後才產生（merchantRows）：
// 同一次送出可能先新增店家、再記一筆在這家店的交易，一個店家只送 1 列。
func (s *settings) saveMerchantState(m Merchant) {
	s.set.Merchants = upsert(s.set.Merchants, m, func(x Merchant) string { return x.ID })
	if !slices.Contains(s.merchants, m.ID) {
		s.merchants = append(s.merchants, m.ID)
	}
}

// merchantRows 是這次送出改過的店家的列，依第一次改到的順序。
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
	// 依名稱選店家，同名就分不出來。
	if _, dup := find(s.set.Merchants, func(x Merchant) bool { return x.ID != m.ID && x.Name == m.Name }); dup {
		return inputError(CodeDuplicateName, fmt.Sprintf("已經有叫「%s」的店家", m.Name))
	}
	current, _ := merchantOf(*s.set, m.ID)
	m.Last = current.Last
	s.saveMerchantState(m)
	return nil
}
