package rules

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

type Category struct {
	ID        string
	Kind      Kind
	Name      string
	Icon      string
	Color     string
	SortOrder int
	Archived  bool
}

type Tag struct {
	ID        string
	Name      string
	SortOrder int
}

type SavePaymentAccount struct {
	Account PaymentAccount
}

type SaveCategory struct {
	Category Category
}

type DeleteCategory struct {
	ID string
}

type SaveSubcategory struct {
	Subcategory Subcategory
}

type SaveTag struct {
	Tag Tag
}

type SaveItemPreference struct {
	SubcategoryID string
	Item          string
	Hidden        bool
}

func (SavePaymentAccount) change() {}
func (SaveCategory) change()       {}
func (DeleteCategory) change()     {}
func (SaveSubcategory) change()    {}
func (SaveTag) change()            {}
func (SaveItemPreference) change() {}

type PaymentAccountRow struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Currency  string  `json:"currency"`
	IsCash    bool    `json:"is_cash"`
	Icon      *string `json:"icon"`
	SortOrder int     `json:"sort_order"`
	Archived  bool    `json:"archived"`
}

type CategoryRow struct {
	ID        string  `json:"id"`
	Kind      Kind    `json:"kind"`
	Name      string  `json:"name"`
	Icon      *string `json:"icon"`
	Color     *string `json:"color"`
	SortOrder int     `json:"sort_order"`
	Archived  bool    `json:"archived"`
}

type SubcategoryRow struct {
	ID         string  `json:"id"`
	CategoryID string  `json:"category_id"`
	Name       string  `json:"name"`
	Icon       *string `json:"icon"`
	Color      *string `json:"color"`
	SortOrder  int     `json:"sort_order"`
	IsSystem   bool    `json:"is_system"`
	Archived   bool    `json:"archived"`
}

type TagRow struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	SortOrder int    `json:"sort_order"`
}

type ItemPreferenceRow struct {
	SubcategoryID string `json:"subcategory_id"`
	Item          string `json:"item"`
	Hidden        bool   `json:"hidden"`
	UpdatedAt     string `json:"updated_at"`
}

type settings struct {
	commit    *Commit
	set       *Settings
	at        string
	seen      map[string]bool
	merchants []string
}

func (s *settings) once(table, key string) error {
	k := table + "\x00" + key
	if s.seen[k] {
		return fmt.Errorf("%s %s 在這次送出中出現 2 次", table, key)
	}
	s.seen[k] = true
	return nil
}

func (s *settings) apply(c Change) error {
	switch c := c.(type) {
	case SavePaymentAccount:
		return s.savePaymentAccount(c.Account)
	case SaveCategory:
		return s.saveCategory(c.Category)
	case DeleteCategory:
		return inputError(CodeArchiveInstead, "主類別不能刪除，不再使用時請改用封存")
	case SaveSubcategory:
		return s.saveSubcategory(c.Subcategory)
	case SaveTag:
		return s.saveTag(c.Tag)
	case SaveItemPreference:
		return s.saveItemPreference(c)
	case SaveMerchant:
		return s.saveMerchant(c.Merchant)
	}
	return fmt.Errorf("不支援的修改：%T", c)
}

func (s *settings) savePaymentAccount(a PaymentAccount) error {
	if err := s.once("payment_accounts", a.ID); err != nil {
		return err
	}
	var err error
	if a.Name, err = nameOf(a.Name, "付款帳戶", 30); err != nil {
		return err
	}
	if !slices.Contains(Currencies, a.Currency) {
		return inputError(CodeUnsupportedCurrency, "不支援這個幣別")
	}
	if err := checkIcon(a.Icon); err != nil {
		return err
	}
	current, exists := find(s.set.PaymentAccounts, func(x PaymentAccount) bool { return x.ID == a.ID })
	if exists && current.Currency != a.Currency {
		return inputError(CodeCurrencyChanged, "付款帳戶的幣別建立後不能修改")
	}
	if exists && current.IsCash != a.IsCash {
		return inputError(CodeCashChanged, "現金帳戶和銀行帳戶建立後不能互換")
	}
	if _, dup := find(s.set.PaymentAccounts, func(x PaymentAccount) bool { return x.ID != a.ID && x.Name == a.Name }); dup {
		return inputError(CodeDuplicateName, fmt.Sprintf("已經有叫「%s」的付款帳戶", a.Name))
	}
	if a.Archived && !current.Archived {
		_, other := find(s.set.PaymentAccounts, func(x PaymentAccount) bool { return x.ID != a.ID && !x.Archived })
		if !other {
			return inputError(CodeLastPaymentAccount, "至少要留一個沒有封存的付款帳戶")
		}
	}
	s.set.PaymentAccounts = upsert(s.set.PaymentAccounts, a, func(x PaymentAccount) string { return x.ID })
	s.commit.Rows.PaymentAccounts = append(s.commit.Rows.PaymentAccounts, PaymentAccountRow{
		ID: a.ID, Name: a.Name, Currency: a.Currency, IsCash: a.IsCash, Icon: optional(a.Icon), SortOrder: a.SortOrder, Archived: a.Archived,
	})
	return nil
}

func (s *settings) saveCategory(c Category) error {
	if err := s.once("categories", c.ID); err != nil {
		return err
	}
	var err error
	if c.Name, err = nameOf(c.Name, "主類別", 12); err != nil {
		return err
	}
	if c.Color, err = lookOf(c.Icon, c.Color); err != nil {
		return err
	}
	if c.Kind != KindExpense && c.Kind != KindIncome {
		return inputError(CodeInvalidCategory, "主類別的種類只有支出（expense）和收入（income）")
	}
	current, exists := find(s.set.Categories, func(x Category) bool { return x.ID == c.ID })
	if exists && current.Kind != c.Kind {
		return inputError(CodeKindChanged, "主類別的種類建立後不能修改")
	}
	if _, dup := find(s.set.Categories, func(x Category) bool { return x.ID != c.ID && x.Kind == c.Kind && x.Name == c.Name }); dup {
		return inputError(CodeDuplicateName, fmt.Sprintf("已經有叫「%s」的%s主類別", c.Name, kindLabel(c.Kind)))
	}
	if c.Archived {
		if _, system := find(s.set.Subcategories, func(x Subcategory) bool { return x.CategoryID == c.ID && x.IsSystem }); system {
			return inputError(CodeSystemSubcategory, c.Name+"底下有系統子類別，不能封存")
		}
	}
	s.set.Categories = upsert(s.set.Categories, c, func(x Category) string { return x.ID })
	s.commit.Rows.Categories = append(s.commit.Rows.Categories, CategoryRow{
		ID: c.ID, Kind: c.Kind, Name: c.Name, Icon: optional(c.Icon), Color: optional(c.Color), SortOrder: c.SortOrder, Archived: c.Archived,
	})
	return nil
}

func (s *settings) saveSubcategory(sub Subcategory) error {
	if err := s.once("subcategories", sub.ID); err != nil {
		return err
	}
	var err error
	if sub.Name, err = nameOf(sub.Name, "子類別", 12); err != nil {
		return err
	}
	if sub.Color, err = lookOf(sub.Icon, sub.Color); err != nil {
		return err
	}
	category, ok := find(s.set.Categories, func(c Category) bool { return c.ID == sub.CategoryID })
	if !ok {
		return inputError(CodeInvalidCategory, "子類別必須放在一個主類別底下")
	}
	current, exists := find(s.set.Subcategories, func(x Subcategory) bool { return x.ID == sub.ID })
	if exists && current.Kind != category.Kind {
		label := kindLabel(current.Kind)
		return inputError(CodeInvalidCategory, fmt.Sprintf("%s子類別必須放在一個%s主類別底下", label, label))
	}
	sub.Kind = category.Kind
	sub.IsSystem = current.IsSystem
	if sub.IsSystem && sub.Archived {
		return inputError(CodeSystemSubcategory, sub.Name+"是系統子類別，不能封存")
	}
	if sub.IsSystem && category.Archived {
		return inputError(CodeSystemSubcategory, sub.Name+"是系統子類別，不能放在封存的主類別底下")
	}
	if _, dup := find(s.set.Subcategories, func(x Subcategory) bool { return x.ID != sub.ID && x.Kind == sub.Kind && x.Name == sub.Name }); dup {
		return inputError(CodeDuplicateName, fmt.Sprintf("已經有叫「%s」的%s子類別", sub.Name, kindLabel(sub.Kind)))
	}
	s.set.Subcategories = upsert(s.set.Subcategories, sub, func(x Subcategory) string { return x.ID })
	s.commit.Rows.Subcategories = append(s.commit.Rows.Subcategories, SubcategoryRow{
		ID: sub.ID, CategoryID: sub.CategoryID, Name: sub.Name, Icon: optional(sub.Icon), Color: optional(sub.Color),
		SortOrder: sub.SortOrder, IsSystem: sub.IsSystem, Archived: sub.Archived,
	})
	return nil
}

func (s *settings) saveTag(t Tag) error {
	if err := s.once("tags", t.ID); err != nil {
		return err
	}
	var err error
	if t.Name, err = nameOf(t.Name, "標籤", 30); err != nil {
		return err
	}
	if _, dup := find(s.set.Tags, func(x Tag) bool { return x.ID != t.ID && x.Name == t.Name }); dup {
		return inputError(CodeDuplicateName, fmt.Sprintf("已經有叫「%s」的標籤", t.Name))
	}
	s.set.Tags = upsert(s.set.Tags, t, func(x Tag) string { return x.ID })
	s.commit.Rows.Tags = append(s.commit.Rows.Tags, TagRow(t))
	return nil
}

func (s *settings) saveItemPreference(p SaveItemPreference) error {
	var err error
	if p.Item, err = nameOf(p.Item, "品項", 0); err != nil {
		return err
	}
	if err := s.once("item_preferences", p.SubcategoryID+"\x00"+p.Item); err != nil {
		return err
	}
	if _, ok := find(s.set.Subcategories, func(x Subcategory) bool {
		return x.ID == p.SubcategoryID && !(usable{Settings: *s.set}).subcategoryArchived(x)
	}); !ok {
		return inputError(CodeInvalidSubcategory, "必須選擇一個子類別")
	}
	s.commit.Rows.ItemPreferences = append(s.commit.Rows.ItemPreferences, ItemPreferenceRow{
		SubcategoryID: p.SubcategoryID, Item: p.Item, Hidden: p.Hidden, UpdatedAt: s.at,
	})
	return nil
}

func SelectableSubcategories(kind Kind, categories []Category, subcategories []Subcategory) []Subcategory {
	archived := map[string]bool{}
	for _, c := range categories {
		archived[c.ID] = c.Archived
	}
	out := []Subcategory{}
	for _, s := range subcategories {
		if s.Kind == kind && !s.Archived && !s.IsSystem && !archived[s.CategoryID] {
			out = append(out, s)
		}
	}
	return out
}

func upsert[T any](list []T, v T, id func(T) string) []T {
	out := make([]T, 0, len(list)+1)
	replaced := false
	for _, x := range list {
		if id(x) == id(v) {
			x, replaced = v, true
		}
		out = append(out, x)
	}
	if !replaced {
		out = append(out, v)
	}
	return out
}

func find[T any](list []T, match func(T) bool) (T, bool) {
	for _, x := range list {
		if match(x) {
			return x, true
		}
	}
	var zero T
	return zero, false
}

func kindLabel(k Kind) string {
	if k == KindIncome {
		return "收入"
	}
	return "支出"
}

func nameOf(name, what string, limit int) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", inputError(CodeInvalidName, what+"的名稱不能是空的")
	}
	if limit > 0 && utf8.RuneCountInString(name) > limit {
		return "", inputError(CodeInvalidName, fmt.Sprintf("%s的名稱最多 %d 個字", what, limit))
	}
	return name, nil
}

func lookOf(icon, color string) (string, error) {
	if err := checkIcon(icon); err != nil {
		return "", err
	}
	return colorOf(color)
}
