package ledger

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

func lunch(id, item, account string, method rules.PaymentMethod, amount int64, minute int) rules.NewTransaction {
	return rules.NewTransaction{TxID: id, CreatedAt: at(minute), Entry: rules.Expense{
		Date: "2026-11-02", Item: item, SubcategoryID: "lunch", PaymentAccountID: account, PaymentMethod: method, Amount: amount, Currency: "TWD",
	}}
}

func TestItemUsageGivesEachItemItsCountAndLastUseAndTheLastPayments(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{},
		lunch("a", "便當", "cash", rules.MethodCash, 80*k, 1),
		lunch("b", "便當", "esun", rules.MethodCard, 95*k, 2),
		lunch("c", "麵", "cash", rules.MethodCash, 60*k, 3),
		lunch("d", "", "cash", rules.MethodCash, 10*k, 4),
		lunch("gone", "牛排", "cash", rules.MethodCash, 300*k, 5),
		earn("pay", "2026-11-03", "esun", 10*k, at(6)),
	)
	mustCommit(t, s, at(7), rules.Rates{}, rules.DeleteTransaction{TxID: "gone"})
	got, err := s.ItemUsage(bg, "lunch")
	if err != nil {
		t.Fatal(err)
	}
	str := func(s string) *string { return &s }
	num := func(n int64) *int64 { return &n }
	method := func(m rules.PaymentMethod) *rules.PaymentMethod { return &m }
	want := rules.ItemUsage{
		Items: []rules.ItemUse{
			{Item: "便當", LastDate: str("2026-11-02"), Count: 2, LastCreatedAt: str("2026-11-01T00:02:00Z"), LastAmount: num(95 * k), LastCurrency: str("TWD"), LastPaymentAccountID: str("esun"), LastPaymentMethod: method(rules.MethodCard)},
			{Item: "午餐", LastDate: str("2026-11-02"), Count: 1, LastCreatedAt: str("2026-11-01T00:04:00Z"), LastAmount: num(10 * k), LastCurrency: str("TWD"), LastPaymentAccountID: str("cash"), LastPaymentMethod: method(rules.MethodCash)},
			{Item: "麵", LastDate: str("2026-11-02"), Count: 1, LastCreatedAt: str("2026-11-01T00:03:00Z"), LastAmount: num(60 * k), LastCurrency: str("TWD"), LastPaymentAccountID: str("cash"), LastPaymentMethod: method(rules.MethodCash)},
		},
		LastPayment: rules.LastPayments{
			Expense: &rules.LastPayment{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash},
			Income:  &rules.LastPayment{PaymentAccountID: "esun"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("品項使用紀錄\n得到 %+v\n要   %+v", got, want)
	}
}

func TestSubcategoryMerchantAndTagUsesCountLiveTransactions(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{}, rules.SaveMerchant{Merchant: rules.Merchant{ID: "dtf", Name: "鼎泰豐"}})
	mustCommit(t, s, at(2), rules.Rates{},
		rules.NewTransaction{TxID: "a", CreatedAt: at(2), Entry: rules.Expense{Date: "2026-11-02", MerchantID: "dtf", SubcategoryID: "lunch", PaymentAccountID: "cash", Amount: k, Currency: "TWD", TagIDs: []string{"non-essential"}}},
		rules.NewTransaction{TxID: "b", CreatedAt: at(3), Entry: rules.Expense{Date: "2026-11-02", MerchantID: "dtf", SubcategoryID: "dinner", PaymentAccountID: "cash", Amount: k, Currency: "TWD", TagIDs: []string{"non-essential"}}},
		rules.NewTransaction{TxID: "c", CreatedAt: at(4), Entry: rules.Expense{Date: "2026-11-02", SubcategoryID: "lunch", PaymentAccountID: "cash", Amount: k, Currency: "TWD"}},
		count("cc", "2026-11-03", "cash", 0, at(5)),
	)
	mustCommit(t, s, at(6), rules.Rates{}, rules.DeleteTransaction{TxID: "b"})
	subs, err := s.SubcategoryUses(bg)
	if err != nil {
		t.Fatal(err)
	}
	if want := (rules.Uses{Counts: map[string]int{"lunch": 2}, LastCreatedAt: map[string]string{"lunch": "2026-11-01T00:04:00Z"}}); !reflect.DeepEqual(subs, want) {
		t.Errorf("子類別使用次數 %+v，要 %+v", subs, want)
	}
	mt, err := s.MerchantTagUses(bg)
	if err != nil {
		t.Fatal(err)
	}
	one := rules.Uses{Counts: map[string]int{"dtf": 1}, LastCreatedAt: map[string]string{"dtf": "2026-11-01T00:02:00Z"}}
	tag := rules.Uses{Counts: map[string]int{"non-essential": 1}, LastCreatedAt: map[string]string{"non-essential": "2026-11-01T00:02:00Z"}}
	last := map[string]rules.Prefill{"dtf": {SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Item: "午餐"}}
	if !reflect.DeepEqual(mt, rules.MerchantTagUses{Merchants: one, Tags: tag, MerchantLast: last}) {
		t.Errorf("店家與標籤使用次數 %+v", mt)
	}
}

func dine(id, merchant, sub, item, account string, method rules.PaymentMethod, minute int) rules.NewTransaction {
	return rules.NewTransaction{TxID: id, CreatedAt: at(minute), Entry: rules.Expense{
		Date: "2026-11-02", MerchantID: merchant, SubcategoryID: sub, Item: item, PaymentAccountID: account, PaymentMethod: method, Amount: k, Currency: "TWD",
	}}
}

func merchantStore(t *testing.T) *Store {
	t.Helper()
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{},
		rules.SaveMerchant{Merchant: rules.Merchant{ID: "dtf", Name: "鼎泰豐"}},
		rules.SaveMerchant{Merchant: rules.Merchant{ID: "fm", Name: "全家"}},
	)
	return s
}

func wantMerchantLast(t *testing.T, s *Store, when string, want map[string]rules.Prefill) {
	t.Helper()
	got, err := s.MerchantTagUses(bg)
	if err != nil {
		t.Fatal(err)
	}
	if got.MerchantLast == nil || !reflect.DeepEqual(got.MerchantLast, want) {
		t.Errorf("%s，店家上次得到 %#v，要 %#v", when, got.MerchantLast, want)
	}
}

func TestMerchantLastIsTheLatestRecordedTransactionOfEachMerchant(t *testing.T) {
	t.Parallel()
	s := merchantStore(t)
	early := dine("z-early", "dtf", "lunch", "炒飯", "cash", rules.MethodCash, 2)
	expense := early.Entry.(rules.Expense)
	expense.Date = "2026-11-30"
	early.Entry = expense
	mustCommit(t, s, at(5), rules.Rates{},
		early,
		dine("tie-b", "dtf", "dinner", "小籠包", "esun", rules.MethodCard, 3),
		dine("tie-a", "dtf", "lunch", "酸辣湯", "cash", rules.MethodCash, 3),
		dine("fm-1", "fm", "lunch", "飯糰", "esun", rules.MethodEPay, 4),
		dine("none", "", "lunch", "便當", "cash", rules.MethodCash, 5),
	)
	wantMerchantLast(t, s, "記帳時間相同時取 id 大的", map[string]rules.Prefill{
		"dtf": {SubcategoryID: "dinner", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Item: "小籠包"},
		"fm":  {SubcategoryID: "lunch", PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay, Item: "飯糰"},
	})
}

func TestMerchantLastFallsBackWhenTransactionsAreDeleted(t *testing.T) {
	t.Parallel()
	s := merchantStore(t)
	mustCommit(t, s, at(3), rules.Rates{},
		dine("old", "dtf", "lunch", "炒飯", "cash", rules.MethodCash, 2),
		dine("new", "dtf", "dinner", "小籠包", "esun", rules.MethodCard, 3),
	)
	mustCommit(t, s, at(4), rules.Rates{}, rules.DeleteTransaction{TxID: "new"})
	wantMerchantLast(t, s, "刪掉最新一筆後", map[string]rules.Prefill{
		"dtf": {SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Item: "炒飯"},
	})
	mustCommit(t, s, at(5), rules.Rates{}, rules.DeleteTransaction{TxID: "old"})
	wantMerchantLast(t, s, "全部刪掉後", map[string]rules.Prefill{})
}

func TestMerchantLastIsEmptyButPresentWithoutMerchantTransactions(t *testing.T) {
	t.Parallel()
	s := openAt(t, filepath.Join(t.TempDir(), "test.db"), OpenOptions{})
	wantMerchantLast(t, s, "空帳本", map[string]rules.Prefill{})
	if v, err := s.UserVersion(bg); err != nil || v != 1 {
		t.Errorf("user_version 是 %d（%v），要 1", v, err)
	}
}

func TestMerchantLastTakesIncomeAndIgnoresTransfers(t *testing.T) {
	t.Parallel()
	s := merchantStore(t)
	mustCommit(t, s, at(5), rules.Rates{},
		dine("meal", "dtf", "lunch", "炒飯", "cash", rules.MethodCash, 2),
		rules.NewTransaction{TxID: "bonus", CreatedAt: at(3), Entry: rules.Income{
			Date: "2026-11-02", MerchantID: "dtf", SubcategoryID: "salary", Item: "獎金", PaymentAccountID: "esun", Amount: k, Currency: "TWD",
		}},
		rules.NewTransaction{TxID: "move-dtf", CreatedAt: at(4), Entry: rules.Transfer{Date: "2026-11-02", FromAccountID: "esun", ToAccountID: "cash", Amount: k}},
		rules.NewTransaction{TxID: "move-fm", CreatedAt: at(5), Entry: rules.Transfer{Date: "2026-11-02", FromAccountID: "esun", ToAccountID: "cash", Amount: k}},
	)
	for tx, merchant := range map[string]string{"move-dtf": "dtf", "move-fm": "fm"} {
		if _, err := s.db.Execute(bg, "UPDATE transactions SET merchant_id = ? WHERE id = ?", merchant, tx); err != nil {
			t.Fatal(err)
		}
	}
	wantMerchantLast(t, s, "最新一筆是收入，之後只有轉帳", map[string]rules.Prefill{
		"dtf": {SubcategoryID: "salary", PaymentAccountID: "esun", Item: "獎金"},
	})
}

func TestReplayedOverviewKeepsItsOwnMerchantLast(t *testing.T) {
	t.Parallel()
	meal := rules.Prefill{SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Item: "炒飯"}
	for name, c := range map[string]struct {
		changes []rules.Change
		want    map[string]rules.Prefill
	}{
		"有店家交易":  {[]rules.Change{dine("meal", "dtf", "lunch", "炒飯", "cash", rules.MethodCash, 2)}, map[string]rules.Prefill{"dtf": meal}},
		"沒有店家交易": {[]rules.Change{spend("plain", "2026-11-02", "cash", k, at(2))}, map[string]rules.Prefill{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := merchantStore(t)
			mustCommit(t, s, at(2), rules.Rates{}, c.changes...)
			op := s.StartOverviewRead(view.OverviewRequest{Month: "2026-11", Today: "2026-11-10"})
			for round := range 2 {
				got, retry, err := op.Step(bg)
				if retry || err != nil {
					t.Fatalf("第 %d 次 Step 應成功：retry=%v err=%v", round+1, retry, err)
				}
				last := got.MerchantTagUses.MerchantLast
				if last == nil || !reflect.DeepEqual(last, c.want) {
					t.Fatalf("第 %d 次得到 %#v，要 %#v", round+1, last, c.want)
				}
				last["dtf"] = rules.Prefill{Item: "被改寫"}
			}
		})
	}
}

func TestCloneMerchantTagUsesKeepsNilAndEmptyMerchantLastApart(t *testing.T) {
	t.Parallel()
	if got := cloneMerchantTagUses(rules.MerchantTagUses{}).MerchantLast; got != nil {
		t.Errorf("沒查過時複製得到 %#v，要 nil", got)
	}
	if got := cloneMerchantTagUses(rules.MerchantTagUses{MerchantLast: map[string]rules.Prefill{}}).MerchantLast; got == nil || len(got) != 0 {
		t.Errorf("查過但沒有時複製得到 %#v，要非 nil 的空 map", got)
	}
}

func TestHasUserTransactionsIgnoresOpeningBalancesAndDeletedRows(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	if has, err := s.HasUserTransactions(bg); err != nil || has {
		t.Fatalf("只有期初餘額時得到 %v（%v），要 false", has, err)
	}
	mustCommit(t, s, at(1), rules.Rates{}, spend("a", "2026-11-02", "cash", k, at(1)))
	if has, _ := s.HasUserTransactions(bg); !has {
		t.Error("有支出時要回 true")
	}
	mustCommit(t, s, at(2), rules.Rates{}, rules.DeleteTransaction{TxID: "a"})
	if has, _ := s.HasUserTransactions(bg); has {
		t.Error("支出刪除後要回 false")
	}
}

func TestExportTransactionsGivesTwelveColumnsPerLiveTransaction(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{},
		rules.SaveMerchant{Merchant: rules.Merchant{ID: "dtf", Name: "鼎泰豐"}},
		rules.SaveTag{Tag: rules.Tag{ID: "trip", Name: "旅行"}},
	)
	jpy := rules.Rates{Market: map[string]map[string]rules.Rate{"JPY": {"2026-11-03": 0.2, "2026-11-04": 0.21}}}
	mustCommit(t, s, at(2), jpy,
		rules.NewTransaction{TxID: "a", CreatedAt: at(2), Entry: rules.Expense{Date: "2026-11-02", Item: "小籠包", Note: "好吃", MerchantID: "dtf", SubcategoryID: "lunch", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: 250 * k, Currency: "TWD", TagIDs: []string{"trip", "non-essential"}}},
		rules.NewTransaction{TxID: "b", CreatedAt: at(3), Entry: rules.Expense{Date: "2026-11-03", SubcategoryID: "dinner", PaymentAccountID: "cash-jpy", Amount: 1000 * k, Currency: "JPY"}},
		rules.NewTransaction{TxID: "c", CreatedAt: at(4), Entry: rules.Transfer{Date: "2026-11-04", FromAccountID: "esun", ToAccountID: "cash-jpy", Amount: 100 * k, ToAmount: 500 * k}},
		rules.NewTransaction{TxID: "d", CreatedAt: at(5), Entry: rules.Transfer{Date: "2026-11-05", FromAccountID: "esun", ToAccountID: "cash", Amount: 30 * k}},
	)
	got, err := s.ExportTransactions(bg)
	if err != nil {
		t.Fatal(err)
	}
	want := []view.ExportRow{
		{Date: "2026-11-01", Kind: rules.KindOpeningBalance, Item: "期初餘額", AccountLabel: "證券", OrigAmount: 1000 * k, OrigCurrency: "TWD"},
		{Date: "2026-11-01", Kind: rules.KindOpeningBalance, Item: "期初餘額", AccountLabel: "現金", OrigAmount: 1000 * k, OrigCurrency: "TWD"},
		{Date: "2026-11-01", Kind: rules.KindOpeningBalance, Item: "期初餘額", AccountLabel: "現金（JPY）", OrigAmount: 1000 * k, OrigCurrency: "JPY"},
		{Date: "2026-11-01", Kind: rules.KindOpeningBalance, Item: "期初餘額", AccountLabel: "玉山", OrigAmount: 1000 * k, OrigCurrency: "TWD"},
		{Date: "2026-11-02", Kind: rules.KindExpense, CategoryName: "飲食", SubcategoryName: "午餐", MerchantName: "鼎泰豐", Item: "小籠包", TWDAmount: 250 * k, OrigAmount: 250 * k, OrigCurrency: "TWD", AccountLabel: "玉山", Tags: "旅行, 非必要", Note: "好吃"},
		{Date: "2026-11-03", Kind: rules.KindExpense, CategoryName: "飲食", SubcategoryName: "晚餐", Item: "晚餐", TWDAmount: 200 * k, OrigAmount: 1000 * k, OrigCurrency: "JPY", AccountLabel: "現金（JPY）"},
		{Date: "2026-11-04", Kind: rules.KindTransfer, CategoryName: "其他", SubcategoryName: "匯兌損益", TWDAmount: -5 * k, OrigAmount: 100 * k, OrigCurrency: "TWD", AccountLabel: "玉山 -> 現金（JPY）"},
		{Date: "2026-11-05", Kind: rules.KindTransfer, OrigAmount: 30 * k, OrigCurrency: "TWD", AccountLabel: "玉山 -> 現金"},
	}
	if len(got) != len(want) {
		t.Fatalf("匯出 %d 列，要 %d 列：%+v", len(got), len(want), got)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("第 %d 列\n得到 %+v\n要   %+v", i+1, got[i], want[i])
		}
	}
}
