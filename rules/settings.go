package rules

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// 帳戶、主類別、子類別、標籤、品項偏好的規則，從 worker/src/payment-accounts.ts、categories.ts、tags.ts、suggestions.ts 移植。
// 它們沒有自己的版本：送出時不進 targets，Worker 依 id upsert，後送出的覆蓋前面的（#149）。
//
// 同一次送出中的修改依順序套用：前面新增的主類別，後面的子類別就可以放進去；前面新增的付款帳戶，後面的交易就可以用。

// Category 是一個主類別：分類的第一層。Kind 是支出或收入，建立後不能改：底下的子類別跟著它的種類。
type Category struct {
	ID        string
	Kind      Kind
	Name      string
	Icon      string // 空字串表示沒有
	Color     string // #rrggbb，空字串表示沒有
	SortOrder int
	Archived  bool
}

// Tag 是一個標籤：貼在交易上的自訂標記。
type Tag struct {
	ID        string
	Name      string
	SortOrder int
}

// SavePaymentAccount 是新增或修改一個付款帳戶：改名、封存或取消封存。Account.ID 不在 History 中時是新增。
type SavePaymentAccount struct {
	Account PaymentAccount
}

// SaveCategory 是新增或修改一個主類別：改名、換圖示和顏色、封存或取消封存。Category.ID 不在 History 中時是新增。
type SaveCategory struct {
	Category Category
}

// DeleteCategory 是刪除一個主類別。主類別不能刪除，AssembleCommit 一律回傳 CodeArchiveInstead：
// 舊交易記在它底下的子類別上，刪掉後舊交易的分類就失效了。子類別和付款帳戶也不能刪除，所以沒有刪除的修改。
type DeleteCategory struct {
	ID string
}

// SaveSubcategory 是新增或修改一個子類別：改名、換圖示和顏色、搬到同種類的別的主類別、封存或取消封存。
// Subcategory.ID 不在 History 中時是新增。Kind 和 IsSystem 不看輸入：Kind 跟著主類別，IsSystem 沿用 History（新增的是 false）。
type SaveSubcategory struct {
	Subcategory Subcategory
}

// SaveTag 是新增標籤或改名。Tag.ID 不在 History 中時是新增。
type SaveTag struct {
	Tag Tag
}

// SaveItemPreference 是某個子類別底下某個品項的偏好。Hidden 的品項不出現在記帳頁的常用品項列。
// 還沒用過的品項也可以先設定。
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

// PaymentAccountRow 是 payment_accounts 表的一列。
type PaymentAccountRow struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Currency  string  `json:"currency"`
	IsCash    bool    `json:"is_cash"`
	Icon      *string `json:"icon"`
	SortOrder int     `json:"sort_order"`
	Archived  bool    `json:"archived"`
}

// CategoryRow 是 categories 表的一列。
type CategoryRow struct {
	ID        string  `json:"id"`
	Kind      Kind    `json:"kind"`
	Name      string  `json:"name"`
	Icon      *string `json:"icon"`
	Color     *string `json:"color"`
	SortOrder int     `json:"sort_order"`
	Archived  bool    `json:"archived"`
}

// SubcategoryRow 是 subcategories 表的一列。種類不存：跟著主類別。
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

// TagRow 是 tags 表的一列。
type TagRow struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	SortOrder int    `json:"sort_order"`
}

// ItemPreferenceRow 是 item_preferences 表的一列，依（子類別, 品項）upsert。
type ItemPreferenceRow struct {
	SubcategoryID string `json:"subcategory_id"`
	Item          string `json:"item"`
	Hidden        bool   `json:"hidden"`
	UpdatedAt     string `json:"updated_at"`
}

// settings 套用帳戶、主類別、子類別、標籤、品項偏好、店家的修改。h 是目前為止的帳本：每個修改套用後更新它，
// 後面的修改和交易看得到前面的結果。seen 擋下同一列在一次送出中出現 2 次：Worker 依序 upsert，結果會由先後決定。
// merchants 是這次送出改過的店家，見 merchantRows。
type settings struct {
	commit    *Commit
	h         *History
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
	current, exists := find(s.h.PaymentAccounts, func(x PaymentAccount) bool { return x.ID == a.ID })
	// 外幣帳戶的換匯成本和分錄的原幣金額都依建立時的幣別記，改了幣別舊分錄就錯了。
	if exists && current.Currency != a.Currency {
		return inputError(CodeCurrencyChanged, "付款帳戶的幣別建立後不能修改")
	}
	// 現金帳戶只能用現金付款，銀行帳戶只能刷卡、轉帳或電子支付：互換後舊交易的付款方式就不合規則。
	if exists && current.IsCash != a.IsCash {
		return inputError(CodeCashChanged, "現金帳戶和銀行帳戶建立後不能互換")
	}
	if _, dup := find(s.h.PaymentAccounts, func(x PaymentAccount) bool { return x.ID != a.ID && x.Name == a.Name }); dup {
		return inputError(CodeDuplicateName, fmt.Sprintf("已經有叫「%s」的付款帳戶", a.Name))
	}
	// 記帳頁至少要有一個付款帳戶可以選。已經封存的帳戶再送一次（例如改名）不算封存。
	if a.Archived && !current.Archived {
		_, other := find(s.h.PaymentAccounts, func(x PaymentAccount) bool { return x.ID != a.ID && !x.Archived })
		if !other {
			return inputError(CodeLastPaymentAccount, "至少要留一個沒有封存的付款帳戶")
		}
	}
	s.h.PaymentAccounts = upsert(s.h.PaymentAccounts, a, func(x PaymentAccount) string { return x.ID })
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
	// 底下的子類別跟著主類別的種類，改了種類，記在它們上面的舊支出就變成收入。
	current, exists := find(s.h.Categories, func(x Category) bool { return x.ID == c.ID })
	if exists && current.Kind != c.Kind {
		return inputError(CodeKindChanged, "主類別的種類建立後不能修改")
	}
	if _, dup := find(s.h.Categories, func(x Category) bool { return x.ID != c.ID && x.Kind == c.Kind && x.Name == c.Name }); dup {
		return inputError(CodeDuplicateName, fmt.Sprintf("已經有叫「%s」的%s主類別", c.Name, kindLabel(c.Kind)))
	}
	// 系統需要的子類別（例如匯兌損益）要一直可以用，所以它的主類別也不能封存。
	if c.Archived {
		if _, system := find(s.h.Subcategories, func(x Subcategory) bool { return x.CategoryID == c.ID && x.IsSystem }); system {
			return inputError(CodeSystemSubcategory, c.Name+"底下有系統子類別，不能封存")
		}
	}
	s.h.Categories = upsert(s.h.Categories, c, func(x Category) string { return x.ID })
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
	category, ok := find(s.h.Categories, func(c Category) bool { return c.ID == sub.CategoryID })
	if !ok {
		return inputError(CodeInvalidCategory, "子類別必須放在一個主類別底下")
	}
	current, exists := find(s.h.Subcategories, func(x Subcategory) bool { return x.ID == sub.ID })
	// 搬到別的主類別時不能換種類：記在它上面的舊支出會變成收入。
	if exists && current.Kind != category.Kind {
		label := kindLabel(current.Kind)
		return inputError(CodeInvalidCategory, fmt.Sprintf("%s子類別必須放在一個%s主類別底下", label, label))
	}
	sub.Kind = category.Kind
	// 系統子類別只由 migration 建立，使用者改不了這個屬性。
	sub.IsSystem = current.IsSystem
	if sub.IsSystem && sub.Archived {
		return inputError(CodeSystemSubcategory, sub.Name+"是系統子類別，不能封存")
	}
	// 封存的主類別底下的子類別也算封存，所以系統子類別不能搬進去。
	if sub.IsSystem && category.Archived {
		return inputError(CodeSystemSubcategory, sub.Name+"是系統子類別，不能放在封存的主類別底下")
	}
	// 記帳頁的圖示格不分主類別，同種類的子類別同名就分不出來（包含封存的）。
	if _, dup := find(s.h.Subcategories, func(x Subcategory) bool { return x.ID != sub.ID && x.Kind == sub.Kind && x.Name == sub.Name }); dup {
		return inputError(CodeDuplicateName, fmt.Sprintf("已經有叫「%s」的%s子類別", sub.Name, kindLabel(sub.Kind)))
	}
	s.h.Subcategories = upsert(s.h.Subcategories, sub, func(x Subcategory) string { return x.ID })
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
	if _, dup := find(s.h.Tags, func(x Tag) bool { return x.ID != t.ID && x.Name == t.Name }); dup {
		return inputError(CodeDuplicateName, fmt.Sprintf("已經有叫「%s」的標籤", t.Name))
	}
	s.h.Tags = upsert(s.h.Tags, t, func(x Tag) string { return x.ID })
	s.commit.Rows.Tags = append(s.commit.Rows.Tags, TagRow(t))
	return nil
}

func (s *settings) saveItemPreference(p SaveItemPreference) error {
	// 品項偏好依（子類別, 品項）認出品項，品項和交易的品項一樣去掉前後空白。
	var err error
	if p.Item, err = nameOf(p.Item, "品項", 0); err != nil {
		return err
	}
	if err := s.once("item_preferences", p.SubcategoryID+"\x00"+p.Item); err != nil {
		return err
	}
	// 封存的子類別（包含封存的主類別底下的）不在記帳頁，它的品項也不會出現。
	if _, ok := find(s.h.Subcategories, func(x Subcategory) bool {
		return x.ID == p.SubcategoryID && !(usable{History: *s.h}).subcategoryArchived(x)
	}); !ok {
		return inputError(CodeInvalidSubcategory, "必須選擇一個子類別")
	}
	s.commit.Rows.ItemPreferences = append(s.commit.Rows.ItemPreferences, ItemPreferenceRow{
		SubcategoryID: p.SubcategoryID, Item: p.Item, Hidden: p.Hidden, UpdatedAt: s.at,
	})
	return nil
}

// SelectableSubcategories 是記帳頁可以選的 kind 子類別，順序和 subcategories 相同。
// 封存的子類別、系統子類別，和封存的主類別底下的子類別都不能選。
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

// upsert 把 v 換掉 list 中 id 相同的那個；沒有時加在最後。回傳新的 slice，不改 list。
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

// kindLabel 是支出或收入在訊息中的名稱。
func kindLabel(k Kind) string {
	if k == KindIncome {
		return "收入"
	}
	return "支出"
}

// nameOf 去掉名稱前後的空白；剩下空字串或超過 limit 個字時回傳 CodeInvalidName。limit 是 0 表示沒有上限。
// what 是名稱屬於什麼，用在訊息中。上限沿用舊 Worker：記帳頁的格子和按鈕放得下的長度。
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

// lookOf 檢查主類別或子類別的圖示和顏色，回傳存進列的顏色。
func lookOf(icon, color string) (string, error) {
	if err := checkIcon(icon); err != nil {
		return "", err
	}
	return colorOf(color)
}
