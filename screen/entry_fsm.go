package screen

import (
	"cmp"
	"slices"

	"github.com/JayWu07291/kuramai/rules"
)

type fieldSource int

const (
	srcNone fieldSource = iota
	srcDefault
	srcPrefillMerchant
	srcPrefillItem
	srcPrefillRate
	srcShortcut
	srcUser
	srcEditOriginal
	srcReselectRequired
)

func (s fieldSource) locked() bool { return s >= srcShortcut }

func (s fieldSource) prefilled() bool { return s == srcPrefillMerchant || s == srcPrefillItem }

type layer2Slot[T comparable] struct {
	val T
	src fieldSource
}

func (s layer2Slot[T]) set() bool { return s.src != srcNone }

type merchantPick struct {
	id      string
	kind    rules.Kind
	fill    rules.Prefill
	pending bool
}

type itemPick struct {
	item          string
	subcategoryID string
	last          rules.ItemChoice
	pending       bool
}

func (p itemPick) active() bool { return p.item != "" }

type defaultSubcategory struct {
	id    string
	byUse bool
}

type defaultPayment struct {
	use       LastUse
	settled   bool
	localRead bool
}

type entryFSM struct {
	kind rules.Kind

	subcategory     layer2Slot[string]
	item            layer2Slot[string]
	account         layer2Slot[string]
	toAccount       layer2Slot[string]
	method          layer2Slot[rules.PaymentMethod]
	currency        layer2Slot[string]
	amount, second  fieldSource
	amountCurrency  string
	shortcutAccount string

	merchant merchantPick
	picked   itemPick

	defaultSub defaultSubcategory
	defaultPay defaultPayment
	globalLast Preferences

	projected resolvedEntry
}

type resolvedEntry struct {
	subcategoryID  string
	subcategorySrc fieldSource
	merchantID     string
	item           string
	itemSrc        fieldSource
	toAccountID    string
	resolvedPayment
	currency       string
	amount         int64
	amountSrc      fieldSource
	hasSecond      bool
	secondCurrency string
	second         int64
	secondSrc      fieldSource
}

type resolvedPayment struct {
	accountID  string
	accountSrc fieldSource
	method     rules.PaymentMethod
	methodSrc  fieldSource
}

type entryFacts struct {
	settings       rules.Settings
	replaced       bool
	original       *original
	preferences    Preferences
	uses           rules.Uses
	usesReady      bool
	merchantLast   map[string]rules.Prefill
	rates          map[rules.RateDay]rateResult
	date           string
	amount         int64
	amountBlank    bool
	secondCurrency string
}

func (f entryFacts) account(id string) (rules.PaymentAccount, bool) {
	accounts := offeredAccounts(f.settings, f.original)
	i := slices.IndexFunc(accounts, func(a rules.PaymentAccount) bool { return a.ID == id })
	if i < 0 {
		return rules.PaymentAccount{}, false
	}
	return accounts[i], true
}

func (f entryFacts) accountFromShortcut(k rules.Kind, key string) (rules.PaymentAccount, bool) {
	accounts := offeredAccounts(f.settings, f.original)
	i := slices.IndexFunc(accounts, func(a rules.PaymentAccount) bool { return a.Name == key })
	if i < 0 {
		i = slices.IndexFunc(accounts, func(a rules.PaymentAccount) bool { return a.ID == key })
	}
	if i < 0 {
		return rules.PaymentAccount{}, false
	}
	return accounts[i], payable(k, accounts[i])
}

func payable(k rules.Kind, a rules.PaymentAccount) bool {
	return k == rules.KindTransfer || a.Kind != rules.AccountInvestment
}

func (f entryFacts) payable(k rules.Kind, id string) (rules.PaymentAccount, bool) {
	a, ok := f.account(id)
	return a, ok && payable(k, a)
}

func (f entryFacts) offersSubcategory(k rules.Kind, id string) bool {
	subs := rules.SelectableSubcategories(k, f.settings.Categories, f.settings.Subcategories)
	return slices.ContainsFunc(subs, func(s rules.Subcategory) bool { return s.ID == id })
}

func (f entryFacts) categoryOf(k rules.Kind, subcategoryID, current string) string {
	if sub, ok := subcategoryIn(f.settings, subcategoryID); ok {
		return sub.CategoryID
	}
	subs := selectableSubcategories(k, f.settings, f.uses, f.original)
	if len(subs) == 0 || slices.ContainsFunc(subs, func(s rules.Subcategory) bool { return s.CategoryID == current }) {
		return current
	}
	return subs[0].CategoryID
}

func (f entryFacts) merchant(id string) merchantPick {
	pick := merchantPick{id: id}
	if id == "" || f.original != nil {
		return pick
	}
	known := slices.ContainsFunc(f.settings.Merchants, func(m rules.Merchant) bool { return m.ID == id })
	if !known || f.merchantLast == nil {
		pick.pending = true
		return pick
	}
	pick.fill = rules.MerchantPrefillWith(id, f.settings, f.merchantLast)
	if sub, ok := subcategoryIn(f.settings, rules.MerchantLast(id, f.settings, f.merchantLast).SubcategoryID); ok {
		pick.kind = sub.Kind
	}
	return pick
}

func (p merchantPick) refilled(f entryFacts) merchantPick {
	read := f.merchant(p.id)
	switch {
	case read.pending:
		return p
	case p.fill == rules.Prefill{}:
		return read
	}
	p.pending = false
	if read.kind != p.kind {
		return p
	}
	p.fill.SubcategoryID = cmp.Or(p.fill.SubcategoryID, read.fill.SubcategoryID)
	p.fill.Item = cmp.Or(p.fill.Item, read.fill.Item)
	p.fill.PaymentAccountID = cmp.Or(p.fill.PaymentAccountID, read.fill.PaymentAccountID)
	if p.fill.PaymentAccountID == read.fill.PaymentAccountID {
		p.fill.PaymentMethod = cmp.Or(p.fill.PaymentMethod, read.fill.PaymentMethod)
	}
	return p
}

func (m *entryFSM) absorb(f entryFacts, item, merchantID, toAccountID string) {
	if item != m.projected.item {
		m.typeItem(item)
	}
	if merchantID != m.projected.merchantID {
		m.merchant = merchantPick{id: merchantID}
	}
	if toAccountID != m.projected.toAccountID {
		m.toAccount = layer2Slot[string]{toAccountID, srcUser}
	}
	m.holdAmountCurrency(f)
}

func (m *entryFSM) holdAmountCurrency(f entryFacts) {
	switch shown := m.projected; {
	case f.amountBlank:
		m.amountCurrency = ""
	case m.amountCurrency != "":
	case m.amount == srcUser:
		m.amountCurrency = cmp.Or(shown.currency, rules.HomeCurrency)
	case m.amount == srcShortcut && shown.accountID != "":
		m.amountCurrency = shown.currency
	}
}

func (m *entryFSM) typeAmount(f entryFacts) {
	m.amount = srcUser
	m.holdAmountCurrency(f)
}

func (m *entryFSM) chooseKind(k rules.Kind, editing bool) {
	m.kind = k
	m.subcategory, m.item, m.picked = layer2Slot[string]{}, layer2Slot[string]{}, itemPick{}
	m.second, m.shortcutAccount = srcNone, ""
	m.defaultSub, m.defaultPay = defaultSubcategory{}, defaultPayment{}
	if k == rules.KindTransfer {
		m.merchant = merchantPick{}
	}
	if editing {
		return
	}
	m.method = layer2Slot[rules.PaymentMethod]{}
	if m.account.src != srcReselectRequired {
		m.account = layer2Slot[string]{}
	}
}

func (m *entryFSM) chooseSubcategory(id string) {
	m.subcategory = layer2Slot[string]{id, srcUser}
	if id != m.picked.subcategoryID {
		m.picked = itemPick{}
	}
}

func (m *entryFSM) chooseMerchant(id string, f entryFacts) {
	m.merchant = f.merchant(id)
	if id != "" && f.original == nil && m.item.set() && m.item.val == "" {
		m.item = layer2Slot[string]{}
	}
}

func (m *entryFSM) chooseItem(item string, choices rules.ItemChoices, ready bool, f entryFacts) {
	shown, _ := m.resolveItem()
	switch {
	case item == "" && m.picked.active():
		m.picked = itemPick{}
	case item == "" && shown == "":
	case item == "" || f.original != nil:
		m.item = layer2Slot[string]{item, srcUser}
	default:
		m.picked = itemPick{item: item, subcategoryID: m.projected.subcategoryID, pending: !ready && !f.replaced}
		m.picked.recall(choices)
		if f.amountBlank {
			m.amount = srcNone
		}
	}
}

func (p *itemPick) recall(choices rules.ItemChoices) {
	i := slices.IndexFunc(choices.Items, func(c rules.ItemChoice) bool { return c.Item == p.item && c.Used })
	if i >= 0 {
		p.last = choices.Items[i]
	}
}

func (m *entryFSM) typeItem(text string) {
	m.picked = itemPick{}
	m.item = layer2Slot[string]{text, srcUser}
}

func (m *entryFSM) chooseAccount(id string, f entryFacts) {
	if id == "" {
		if m.account.src != srcReselectRequired {
			m.account = layer2Slot[string]{"", srcUser}
		}
		return
	}
	a, ok := f.payable(m.kind, id)
	if !ok {
		return
	}
	m.account = layer2Slot[string]{id, srcUser}
	if m.method.src != srcShortcut {
		current := cmp.Or(m.method.val, m.projected.method)
		m.method = layer2Slot[rules.PaymentMethod]{rules.FitMethod(a.Kind, current), srcUser}
	}
}

func (m *entryFSM) lockAccount() {
	if !m.account.set() && m.projected.accountID != "" {
		m.account = layer2Slot[string]{m.projected.accountID, srcUser}
	}
}

func (m *entryFSM) lockPayment() {
	m.lockAccount()
	if !m.method.set() && m.projected.method != "" {
		m.method = layer2Slot[rules.PaymentMethod]{m.projected.method, srcUser}
	}
}

func (m *entryFSM) chooseMethod(method rules.PaymentMethod) {
	m.lockAccount()
	m.method = layer2Slot[rules.PaymentMethod]{method, srcUser}
}

func (m *entryFSM) chooseCurrency(code string) {
	shown := m.projected
	if shown.accountSrc.prefilled() || shown.accountSrc == srcDefault && shown.accountID != m.defaultPay.use.PaymentAccountID {
		m.lockPayment()
	}
	m.currency = layer2Slot[string]{code, srcUser}
	if m.amountCurrency != "" {
		m.amountCurrency = code
	}
}

func (m *entryFSM) typeSecond() {
	m.lockPayment()
	m.second = srcUser
}

func (m *entryFSM) dropArchived(f entryFacts) {
	cleared := false
	if id := m.projected.accountID; id != "" {
		if _, ok := f.account(id); !ok {
			if m.currency.val != m.projected.currency {
				m.currency = layer2Slot[string]{m.projected.currency, srcReselectRequired}
			}
			m.account, m.shortcutAccount = layer2Slot[string]{"", srcReselectRequired}, ""
			if m.method.src != srcShortcut {
				m.method = layer2Slot[rules.PaymentMethod]{}
			}
			cleared = true
		}
	}
	if id := m.toAccount.val; id != "" {
		if _, ok := f.account(id); !ok {
			m.toAccount = layer2Slot[string]{}
			cleared = true
		}
	}
	if cleared && m.second.locked() {
		m.second = srcReselectRequired
	}
	if id := m.picked.subcategoryID; id != "" && !f.offersSubcategory(m.kind, id) {
		m.picked, m.subcategory = itemPick{}, layer2Slot[string]{"", srcReselectRequired}
	}
}

func (m *entryFSM) forgetHiddenMerchant() {
	shown, fill := m.projected, m.merchant.fill
	if shown.subcategorySrc != srcPrefillMerchant {
		fill.SubcategoryID = ""
	}
	if shown.itemSrc != srcPrefillMerchant {
		fill.Item = ""
	}
	if shown.methodSrc != srcPrefillMerchant {
		fill.PaymentMethod = ""
	}
	if shown.accountSrc != srcPrefillMerchant && (!shown.accountSrc.locked() || shown.methodSrc != srcPrefillMerchant) {
		fill.PaymentAccountID, fill.PaymentMethod = "", ""
	}
	if fill != m.merchant.fill {
		m.merchant.fill, m.merchant.pending = fill, true
	}
}

func (m *entryFSM) readItems(sub rules.Subcategory, choices rules.ItemChoices) {
	if m.picked.pending && m.picked.subcategoryID == sub.ID {
		m.picked.recall(choices)
		m.picked.pending = false
	}
	if last := LastUse(choices.Default); last.PaymentAccountID != "" {
		*policyForKind(sub.Kind).slot(&m.globalLast) = last
	}
}

func (m *entryFSM) settle(f entryFacts) {
	if f.original != nil {
		return
	}
	if m.shortcutAccount != "" && !m.account.set() {
		if a, ok := f.accountFromShortcut(m.kind, m.shortcutAccount); ok {
			if m.takesShortcutAccount(a) {
				m.account = layer2Slot[string]{a.ID, srcShortcut}
			}
			m.shortcutAccount = ""
		}
	}
	if m.merchant.pending {
		m.merchant = m.merchant.refilled(f)
	}
	m.settleDefaultSubcategory(f)
	m.settleDefaultPayment(f)
}

func (m *entryFSM) settleDefaultSubcategory(f entryFacts) {
	if f.offersSubcategory(m.kind, m.defaultSub.id) && (m.defaultSub.byUse || !f.usesReady) {
		return
	}
	sub, ok := rules.MostUsedSubcategory(m.kind, f.settings.Categories, f.settings.Subcategories, f.uses)
	m.defaultSub = defaultSubcategory{id: sub.ID, byUse: ok && f.usesReady}
}

func (m *entryFSM) settleDefaultPayment(f entryFacts) {
	last := *policyForKind(m.kind).slot(&f.preferences)
	_, localPays := f.payable(m.kind, last.PaymentAccountID)
	_, localRead := paymentAccountIn(f.settings, last.PaymentAccountID)
	localArrived := localPays && !m.defaultPay.localRead
	m.defaultPay.localRead = m.defaultPay.localRead || localRead
	_, valid := f.payable(m.kind, m.defaultPay.use.PaymentAccountID)
	if valid && m.defaultPay.settled && !localArrived {
		return
	}
	if localPays {
		m.defaultPay.use, m.defaultPay.settled = last, true
		return
	}
	if !valid {
		m.defaultPay.use, m.defaultPay.settled = LastUse{f.firstPayable(anyAccount), last.PaymentMethod}, false
	}
	global := m.globalUse()
	if global.PaymentAccountID == "" {
		return
	}
	if _, ok := f.payable(m.kind, global.PaymentAccountID); ok {
		m.defaultPay.use = global
	}
	m.defaultPay.settled = true
}

func (m entryFSM) globalUse() LastUse {
	if m.kind == rules.KindTransfer {
		return LastUse{}
	}
	return *policyForKind(m.kind).slot(&m.globalLast)
}

func anyAccount(rules.PaymentAccount) bool { return true }

func (f entryFacts) firstPayable(fits func(rules.PaymentAccount) bool) string {
	accounts := offeredAccounts(f.settings, f.original)
	i := slices.IndexFunc(accounts, func(a rules.PaymentAccount) bool { return a.Kind != rules.AccountInvestment && fits(a) })
	if i < 0 {
		return ""
	}
	return accounts[i].ID
}

func (m entryFSM) chosenCurrency() string {
	if m.kind != rules.KindTransfer && m.currency.src == srcUser {
		return m.currency.val
	}
	return ""
}

func (m entryFSM) takes(a rules.PaymentAccount, currency string) bool {
	if currency == "" {
		return true
	}
	if m.kind == rules.KindTransfer {
		return a.Currency == currency
	}
	lock := rules.CurrencyLockOf(m.kind, a)
	return lock == nil || lock.Currency == currency
}

func (m entryFSM) takesCurrency(a rules.PaymentAccount) bool {
	return m.takes(a, cmp.Or(m.amountCurrency, m.chosenCurrency()))
}

func (m entryFSM) takesShortcutAccount(a rules.PaymentAccount) bool {
	if m.amount == srcShortcut {
		return m.takes(a, m.chosenCurrency())
	}
	return m.takesCurrency(a)
}

func (m entryFSM) accepts(a rules.PaymentAccount) bool {
	return m.takesCurrency(a) && (m.kind != rules.KindExpense || !m.method.set() || slices.Contains(rules.AllowedMethods(a.Kind), m.method.val))
}

func (m entryFSM) merchantFill() rules.Prefill {
	if m.kind == rules.KindTransfer || m.merchant.kind != "" && m.merchant.kind != m.kind {
		return rules.Prefill{}
	}
	return m.merchant.fill
}

func (m entryFSM) resolve(f entryFacts) resolvedEntry {
	r := resolvedEntry{toAccountID: m.toAccount.val, resolvedPayment: m.resolvePayment(f)}
	if m.kind != rules.KindTransfer {
		r.merchantID = m.merchant.id
		r.subcategoryID, r.subcategorySrc = m.resolveSubcategory(f)
	}
	r.item, r.itemSrc = m.resolveItem()
	r.currency = m.resolveCurrency(f, r.accountID)
	switch {
	case m.amount.locked():
		r.amount, r.amountSrc = f.amount, m.amount
	case m.picked.last.Used && m.picked.last.Currency == r.currency:
		r.amount, r.amountSrc = m.picked.last.Amount, srcPrefillItem
	}
	m.resolveSecond(f, &r)
	return r
}

func (m entryFSM) resolveSubcategory(f entryFacts) (string, fieldSource) {
	switch fill := m.merchantFill(); {
	case m.subcategory.set():
		return m.subcategory.val, m.subcategory.src
	case m.picked.active() && f.offersSubcategory(m.kind, m.picked.subcategoryID):
		return m.picked.subcategoryID, srcPrefillItem
	case f.offersSubcategory(m.kind, fill.SubcategoryID):
		return fill.SubcategoryID, srcPrefillMerchant
	case m.defaultSub.id != "":
		return m.defaultSub.id, srcDefault
	}
	return "", srcNone
}

func (m entryFSM) resolveItem() (string, fieldSource) {
	switch fill := m.merchantFill(); {
	case m.picked.active():
		return m.picked.item, srcUser
	case m.item.set():
		return m.item.val, m.item.src
	case fill.Item != "":
		return fill.Item, srcPrefillMerchant
	}
	return "", srcNone
}

func (m entryFSM) resolvePayment(f entryFacts) resolvedPayment {
	var p resolvedPayment
	if use := m.resolveDefaultPayment(f); use.PaymentAccountID != "" {
		p = resolvedPayment{use.PaymentAccountID, srcDefault, use.PaymentMethod, srcDefault}
	}
	fill := m.merchantFill()
	p = m.prefillPayment(f, p, fill.PaymentAccountID, fill.PaymentMethod, srcPrefillMerchant)
	p = m.prefillPayment(f, p, m.picked.last.PaymentAccountID, m.picked.last.PaymentMethod, srcPrefillItem)
	if m.account.set() {
		p.accountID, p.accountSrc = m.account.val, m.account.src
	}
	if m.method.set() {
		p.method, p.methodSrc = m.method.val, m.method.src
	}
	a, ok := f.account(p.accountID)
	if !ok {
		p.method, p.methodSrc = "", srcNone
		return p
	}
	p.method = rules.FitMethod(a.Kind, p.method)
	return p
}

func (m entryFSM) resolveDefaultPayment(f entryFacts) LastUse {
	use, last := m.defaultPay.use, *policyForKind(m.kind).slot(&f.preferences)
	if m.account.set() {
		if use.PaymentAccountID == m.account.val {
			return use
		}
		return LastUse{}
	}
	for _, fits := range []func(rules.PaymentAccount) bool{m.accepts, m.takesCurrency} {
		for _, c := range []LastUse{use, last, m.globalUse()} {
			if a, ok := f.payable(m.kind, c.PaymentAccountID); ok && fits(a) {
				return c
			}
		}
		if id := f.firstPayable(fits); id != "" {
			return LastUse{id, last.PaymentMethod}
		}
	}
	return LastUse{}
}

func (m entryFSM) prefillPayment(f entryFacts, below resolvedPayment, accountID string, method rules.PaymentMethod, src fieldSource) resolvedPayment {
	a, ok := f.payable(m.kind, accountID)
	locked := m.account.set()
	if !ok || locked && accountID != m.account.val || !m.accepts(a) {
		return below
	}
	if method == "" && (locked || accountID == below.accountID) {
		return resolvedPayment{accountID, src, below.method, below.methodSrc}
	}
	return resolvedPayment{accountID, src, method, src}
}

func (m entryFSM) resolveCurrency(f entryFacts, accountID string) string {
	if a, ok := f.account(accountID); ok {
		if m.kind == rules.KindTransfer {
			return a.Currency
		}
		if lock := rules.CurrencyLockOf(m.kind, a); lock != nil {
			return lock.Currency
		}
	}
	return cmp.Or(m.amountCurrency, m.currency.val, rules.HomeCurrency)
}

func (m entryFSM) resolveSecond(f entryFacts, r *resolvedEntry) {
	rule, ok := entryRule(f.settings, m.kind, r.accountID, r.toAccountID, r.method, r.currency)
	if !ok || rule.Second == nil {
		if m.second == srcReselectRequired {
			r.secondSrc = m.second
		}
		return
	}
	r.hasSecond, r.secondCurrency = true, rule.Second.Currency
	if m.second.locked() && f.secondCurrency == r.secondCurrency {
		r.secondSrc = m.second
		if m.second == srcReselectRequired {
			r.secondSrc = srcUser
		}
		return
	}
	rate, known := f.rates[rules.RateDay{Currency: r.currency, Date: f.date}]
	if rule.Mode == rules.ModePaid && r.amount != 0 && known && !rate.failed {
		r.second, r.secondSrc = rules.MulRate(r.amount, rate.rate), srcPrefillRate
	}
}
