package seed_test

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/seed"
)

var today = time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC)

func defaults(t *testing.T) seed.Defaults {
	t.Helper()
	return seed.DefaultSettings()
}

func build(t *testing.T) []seed.Request {
	t.Helper()
	reqs, err := seed.Build(today, defaults(t))
	if err != nil {
		t.Fatalf("規則套件擋下種子資料：%v", err)
	}
	return reqs
}

type rows struct {
	transactions map[string]rules.TransactionRow
	categories   []rules.Category
	merchants    int
}

func merged(reqs []seed.Request) rows {
	r := rows{transactions: map[string]rules.TransactionRow{}}
	for _, req := range reqs {
		for _, tx := range append(req.Rows.InsertTransactions, req.Rows.UpdateTransactions...) {
			r.transactions[tx.ID] = tx
		}
		r.categories = append(r.categories, req.Rows.Categories...)
		r.merchants += len(req.Rows.Merchants)
	}
	return r
}

func TestDefaultsAreTheDefaultCategoriesMigration(t *testing.T) {
	d := defaults(t)
	if len(d.Categories) != 13 || len(d.Subcategories) != 35 {
		t.Fatalf("讀到 %d 個主類別、%d 個子類別，要 13 和 35", len(d.Categories), len(d.Subcategories))
	}
	for _, s := range d.Subcategories {
		if s.ID == "salary" && s.Kind != rules.KindIncome {
			t.Errorf("薪資的種類是 %q，要跟著主類別薪水是 income", s.Kind)
		}
		if s.ID == rules.FxGainLossID && !s.IsSystem {
			t.Error("匯兌損益要是系統子類別")
		}
	}
}

func week(date string) string {
	day, _ := strconv.Atoi(date[8:10])
	return fmt.Sprintf("%s/%d", date[:7], min((day-1)/7, 3))
}

func TestSeedIsOneCommitForSettingsAndOpeningThenOnePerWeek(t *testing.T) {
	reqs := build(t)
	if len(reqs) != 1+5*4+2 {
		t.Fatalf("種子資料有 %d 個送出，要 23 個", len(reqs))
	}
	first := reqs[0]
	if len(first.Rows.PaymentAccounts) == 0 || len(first.Rows.Merchants) == 0 {
		t.Error("第 1 個送出要放付款帳戶和店家")
	}
	for _, tx := range first.Rows.InsertTransactions {
		if tx.Kind != rules.KindOpeningBalance {
			t.Errorf("第 1 個送出只放開帳，收到 %s（%s）", tx.ID, tx.Kind)
		}
	}
	seen := map[string]bool{}
	for i, req := range reqs[1:] {
		latest := ""
		for _, tx := range req.Rows.InsertTransactions {
			if tx.Date > latest {
				latest = tx.Date
			}
		}
		if latest == "" || seen[week(latest)] {
			t.Errorf("第 %d 個送出新增的交易最晚是 %q，不是新的一週", i+2, latest)
		}
		seen[week(latest)] = true
	}
}

func TestSeedCommitsSendLedgerVersionsInOrderFromZero(t *testing.T) {
	ids := map[string]bool{}
	for i, req := range build(t) {
		if req.LedgerVersion != i {
			t.Errorf("第 %d 個送出的 ledgerVersion 是 %d，要 %d", i+1, req.LedgerVersion, i)
		}
		if req.CommitID == "" || ids[req.CommitID] {
			t.Errorf("第 %d 個送出的 commitId %q 是空的或重複", i+1, req.CommitID)
		}
		ids[req.CommitID] = true
	}
}

func TestSeedIsTheSameForTheSameToday(t *testing.T) {
	a, b := build(t), build(t)
	if len(a) != len(b) || a[len(a)-1].CommitID != b[len(b)-1].CommitID || len(a[3].Rows.InsertTransactions) != len(b[3].Rows.InsertTransactions) {
		t.Error("同一個今天產生的送出不同")
	}
}

func TestSeedBalancesEqualTheReplayedLedger(t *testing.T) {
	reqs := build(t)
	var txs []rules.TransactionRow
	for _, tx := range merged(reqs).transactions {
		txs = append(txs, tx)
	}
	d := defaults(t)
	l := rules.NewLedger(0, rules.Settings{Categories: d.Categories, Subcategories: d.Subcategories, Tags: d.Tags})
	for i, req := range reqs {
		l = l.Apply(req.Commit, int64(i+1))
	}
	replayed, err := rules.Replay(l.Version(), l.Settings(), txs)
	if err != nil {
		t.Fatal(err)
	}
	if d := rules.Diff(l, replayed); len(d) != 0 {
		t.Errorf("種子資料和重放不同：%v", d)
	}
}

func TestSeedHasHundredsOfTransactionsUpToToday(t *testing.T) {
	r := merged(build(t))
	if n := len(r.transactions); n < 200 || n >= 1000 {
		t.Errorf("種子資料有 %d 筆交易，要數百筆", n)
	}
	for _, tx := range r.transactions {
		if tx.Date > today.Format(time.DateOnly) {
			t.Errorf("交易 %s 的交易日 %s 在今天之後", tx.ID, tx.Date)
		}
	}
}

func TestSeedCoversEveryKindOfData(t *testing.T) {
	reqs := build(t)
	r := merged(reqs)
	archived := map[string]bool{}
	for _, cat := range r.categories {
		if cat.Archived {
			archived[cat.ID] = true
		}
	}
	categoryOf := map[string]string{}
	for _, s := range defaults(t).Subcategories {
		categoryOf[s.ID] = s.CategoryID
	}
	covered := map[string]bool{}
	for _, tx := range r.transactions {
		foreign := tx.OrigCurrency != rules.HomeCurrency
		covered["外幣"] = covered["外幣"] || foreign && tx.Kind != rules.KindTransfer && tx.Kind != rules.KindOpeningBalance
		covered["兌換"] = covered["兌換"] || tx.ToOrigCurrency != nil
		covered["依市場匯率估算"] = covered["依市場匯率估算"] || tx.IsEstimate && tx.MarketRate != nil
		covered["待補算"] = covered["待補算"] || tx.PendingFill
		covered["轉帳"] = covered["轉帳"] || tx.Kind == rules.KindTransfer && tx.ToOrigCurrency == nil
		covered["店家"] = covered["店家"] || tx.MerchantID != nil && r.merchants > 0
		covered["刪除"] = covered["刪除"] || tx.DeletedAt != nil
		covered["修改"] = covered["修改"] || tx.DeletedAt == nil && tx.UpdatedAt != tx.CreatedAt && tx.Kind != rules.KindCashCount
		covered["封存的主類別底下有交易"] = covered["封存的主類別底下有交易"] || tx.SubcategoryID != nil && archived[categoryOf[*tx.SubcategoryID]]
	}
	for _, req := range reqs {
		for _, tx := range req.Rows.UpdateTransactions {
			covered["補記後差額重算的盤點"] = covered["補記後差額重算的盤點"] || tx.Kind == rules.KindCashCount
		}
	}
	for _, what := range []string{"外幣", "兌換", "依市場匯率估算", "待補算", "轉帳", "店家", "刪除", "修改", "封存的主類別底下有交易", "補記後差額重算的盤點"} {
		t.Run(what, func(t *testing.T) {
			if !covered[what] {
				t.Errorf("種子資料沒有%s", what)
			}
		})
	}
}
