package seed_test

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/seed"
)

// today 是測試用的今天：種子資料涵蓋到這天為止的幾個月。
var today = time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC)

func defaults(t *testing.T) seed.Defaults {
	t.Helper()
	data, err := os.ReadFile("../api/migrations/0005_default_categories.sql")
	if err != nil {
		t.Fatal(err)
	}
	d, err := seed.ParseDefaults(string(data))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func build(t *testing.T) []seed.Request {
	t.Helper()
	reqs, err := seed.Build(today, defaults(t))
	if err != nil {
		t.Fatalf("規則套件擋下種子資料：%v", err)
	}
	return reqs
}

// rows 是全部送出的列接在一起。同一筆交易在後面的送出再出現時（修改、刪除、連帶交易），後面的列取代前面的。
type rows struct {
	transactions map[string]rules.TransactionRow
	postings     map[string][]rules.PostingRow
	categories   []rules.CategoryRow
	merchants    int
}

func merged(reqs []seed.Request) rows {
	r := rows{transactions: map[string]rules.TransactionRow{}, postings: map[string][]rules.PostingRow{}}
	for _, req := range reqs {
		sent := map[string][]rules.PostingRow{}
		for _, p := range req.Rows.Postings {
			sent[p.TxID] = append(sent[p.TxID], p)
		}
		for _, tx := range req.Rows.Transactions {
			r.transactions[tx.ID] = tx
			// 沒有刪除的交易列，分錄整組取代（差額是 0 的現金盤點沒有分錄）。刪除不送分錄：分錄留著，讀取時依 deleted_at 排除。
			if tx.DeletedAt == nil {
				r.postings[tx.ID] = sent[tx.ID]
			}
		}
		r.categories = append(r.categories, req.Rows.Categories...)
		r.merchants += len(req.Rows.Merchants)
	}
	return r
}

func TestDefaultsAreTheDefaultCategoriesMigration(t *testing.T) {
	d := defaults(t)
	if len(d.Categories) != 13 || len(d.Subcategories) != 34 {
		t.Fatalf("讀到 %d 個主類別、%d 個子類別，要 13 和 34", len(d.Categories), len(d.Subcategories))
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

// week 是交易日所在的週：月份和第幾週（1–7、8–14、15–21、22 到月底）。
func week(date string) string {
	day, _ := strconv.Atoi(date[8:10])
	return fmt.Sprintf("%s/%d", date[:7], min((day-1)/7, 3))
}

func TestSeedIsOneCommitForSettingsAndOpeningThenOnePerWeek(t *testing.T) {
	reqs := build(t)
	// 2026-06 到 2026-10 各 4 週，2026-11 到 12 日是 2 週，加上第 1 個送出。
	if len(reqs) != 1+5*4+2 {
		t.Fatalf("種子資料有 %d 個送出，要 23 個", len(reqs))
	}
	first := reqs[0]
	if len(first.Rows.PaymentAccounts) == 0 || len(first.Rows.Merchants) == 0 {
		t.Error("第 1 個送出要放付款帳戶和店家")
	}
	for _, tx := range first.Rows.Transactions {
		if tx.Kind != string(rules.KindOpeningBalance) {
			t.Errorf("第 1 個送出只放開帳，收到 %s（%s）", tx.ID, tx.Kind)
		}
	}
	// 每個送出新增的交易，最晚的交易日落在下一週。補記的較早兌換的交易日比較早，不影響最晚的交易日。
	seen := map[string]bool{}
	for i, req := range reqs[1:] {
		latest := ""
		for _, target := range req.Targets {
			if target.Version != nil {
				continue
			}
			for _, tx := range req.Rows.Transactions {
				if tx.ID == target.TxID && tx.Date > latest {
					latest = tx.Date
				}
			}
		}
		if latest == "" || seen[week(latest)] {
			t.Errorf("第 %d 個送出新增的交易最晚是 %q，不是新的一週", i+2, latest)
		}
		seen[week(latest)] = true
	}
}

// 送出依序寫入剛套用完 migration 的 D1：第 i 個送出讀到的帳本版本號是 i，最後的帳本版本號等於送出的數目。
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
	if len(a) != len(b) || a[len(a)-1].CommitID != b[len(b)-1].CommitID || len(a[3].Rows.Transactions) != len(b[3].Rows.Transactions) {
		t.Error("同一個今天產生的送出不同")
	}
}

func TestSeedPostingsSumToZeroExceptOpeningBalances(t *testing.T) {
	r := merged(build(t))
	for id, ps := range r.postings {
		var sum int64
		for _, p := range ps {
			sum += p.Amount
		}
		if kind := r.transactions[id].Kind; sum != 0 && kind != string(rules.KindOpeningBalance) {
			t.Errorf("交易 %s（%s）的分錄加總是 %d，要 0", id, kind, sum)
		}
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
	var foreign, exchange, estimate, pending, rated, transfer, merchant, archivedUsed, edited, deleted, cascaded, recounted bool
	for _, tx := range r.transactions {
		if tx.MerchantID != nil {
			merchant = true
		}
		var input struct {
			MarketRate *int64 `json:"marketRate"`
		}
		if json.Unmarshal(tx.Input, &input) == nil && input.MarketRate != nil {
			rated = true
		}
		if tx.DeletedAt != nil {
			deleted = true
		}
	}
	for _, req := range reqs {
		targets := map[string]bool{}
		for _, target := range req.Targets {
			targets[target.TxID] = true
			if target.Version != nil {
				if tx := r.transactions[target.TxID]; tx.DeletedAt == nil {
					edited = true
				}
			}
		}
		for _, tx := range req.Rows.Transactions {
			if !targets[tx.ID] {
				cascaded = true
				if tx.Kind == string(rules.KindCashCount) {
					recounted = true
				}
			}
		}
	}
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
	for id, ps := range r.postings {
		kind := r.transactions[id].Kind
		for _, p := range ps {
			switch {
			case p.OrigCurrency != nil && kind == string(rules.KindTransfer):
				exchange = true
			case p.OrigCurrency != nil:
				foreign = true
			case kind == string(rules.KindTransfer):
				transfer = true
			}
			if p.IsEstimate && p.FxRate != nil {
				estimate = true
			}
			if p.IsEstimate && p.FxRate == nil {
				pending = true
			}
			if p.SubcategoryID != nil && archived[categoryOf[*p.SubcategoryID]] {
				archivedUsed = true
			}
		}
	}
	covered := map[string]bool{
		"外幣": foreign, "兌換": exchange, "依市場匯率估算": estimate, "還沒有匯率的估算金額": pending, "輸入裡有市場匯率": rated,
		"轉帳": transfer, "店家": merchant && r.merchants > 0, "封存的主類別底下有交易": archivedUsed,
		"修改": edited, "刪除": deleted, "連帶交易": cascaded, "補記後差額重算的現金盤點": recounted,
	}
	// 每一項是一條規則：種子資料有這種資料。
	for what, ok := range covered {
		t.Run(what, func(t *testing.T) {
			if !ok {
				t.Errorf("種子資料沒有%s", what)
			}
		})
	}
}
