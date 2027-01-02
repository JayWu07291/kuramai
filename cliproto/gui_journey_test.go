package cliproto

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

type guiJourney struct {
	*Client
	t     *testing.T
	ctx   context.Context
	calls int
}

func done[T any](j *guiJourney) func(Result[T], error) T {
	return func(res Result[T], err error) T {
		j.t.Helper()
		if err != nil {
			j.t.Fatal(err)
		}
		if res.Outcome != OutcomeOK {
			j.t.Fatalf("outcome = %s，error = %+v，sync = %+v", res.Outcome, res.Error, res.Sync)
		}
		return res.Data
	}
}

func (j *guiJourney) want(what string, got, want any) {
	j.t.Helper()
	if !reflect.DeepEqual(got, want) {
		j.t.Fatalf("%s = %+v，要 %+v", what, got, want)
	}
}

func (j *guiJourney) overview() ViewOverviewResult {
	j.t.Helper()
	before := j.calls
	got := done[ViewOverviewResult](j)(j.ViewOverview(j.ctx, ViewOverviewRequest{Month: "2026-11", Today: "2026-11-12"}))
	j.want("整頁重新整理的子程序次數", j.calls-before, 1)
	if got.Settings == nil || got.Uses == nil || got.Home == nil || got.Accounts == nil || got.Streak == nil || got.Budget == nil || got.SyncStatus == nil {
		j.t.Fatalf("overview 缺少區塊：%+v", got)
	}
	j.want("同步狀態的版本", got.SyncStatus.LedgerVersion, got.LedgerVersion)
	return got
}

func (j *guiJourney) balances() map[string]int64 {
	j.t.Helper()
	out := map[string]int64{}
	groups := j.overview().Accounts
	for _, a := range slices.Concat(groups.CashAndBank, groups.Foreign, groups.ICCard, groups.Investment) {
		out[a.ID] = a.BalanceMilli
	}
	return out
}

func (j *guiJourney) everyTransaction() []Transaction {
	j.t.Helper()
	return done[TxListResult](j)(j.TxList(j.ctx, TxListRequest{IncludeOpening: true, Limit: 1000})).Transactions
}

func transactionIDs(txs []Transaction) []string {
	out := make([]string, len(txs))
	for i, tx := range txs {
		out[i] = tx.ID
	}
	slices.Sort(out)
	return out
}

func useCount(items []UsedItem, id string) int {
	for _, it := range items {
		if it.ID == id {
			return it.UseCount
		}
	}
	return -1
}

func newGUIJourney(t *testing.T) (*guiJourney, *fakeR2) {
	t.Helper()
	runner := newScopedRunner(buildKuramaiWithCredStore(t, nil))
	r2 := newFakeR2(t)
	runner.useDataDir(t)
	j := &guiJourney{t: t, ctx: context.Background()}
	counting := RunnerFunc(func(ctx context.Context, req Request) (Response, error) {
		j.calls++
		resp, err := runner.Run(ctx, req)
		if len(resp.Stderr) != 0 {
			t.Errorf("%v 的標準錯誤必須空白：%s", req.Args, resp.Stderr)
		}
		return resp, err
	})
	j.Client = stubClient(t, counting)
	meta := done[MetaResult](j)(Meta(j.ctx, counting))
	if meta.HomeCurrency != "TWD" || meta.AmountScale != 1000 || !slices.Contains(meta.Icons, "landmark") {
		t.Fatalf("meta = %+v", meta)
	}
	return j, r2
}

func TestWindowsGUIJourneyThroughTheClient(t *testing.T) {
	t.Parallel()
	j, r2 := newGUIJourney(t)
	local := WriteOptions{}
	offline := RatedWriteOptions{RateOptions: RateOptions{Offline: true}}

	started := done[InitResult](j)(j.Init(j.ctx, InitRequest{Endpoint: r2.URL, Bucket: fakeBucket, AccessKeyID: "a", SecretAccessKey: "s"}))
	if shown := done[PairShowResult](j)(j.PairShow(j.ctx)); shown.Env != EnvTest || shown.PairString == "" {
		t.Fatalf("PairShow() = %+v", shown)
	}
	first := j.overview()
	j.want("新帳本", []any{first.LedgerVersion, len(first.Home.Days), len(first.Settings.Accounts), *first.SyncStatus.Paired, *first.SyncStatus.PendingChanges},
		[]any{int64(0), 0, 0, true, int64(0)})

	for _, a := range []AccountAddRequest{
		{ID: new("bank"), Name: "台幣帳戶", Kind: "bank", OpeningDate: "2026-10-01", OpeningAmountMilli: 100000000},
		{ID: new("cash"), Name: "現金", Kind: "cash", OpeningDate: "2026-10-01", OpeningAmountMilli: 3000000},
		{ID: new("yen"), Name: "日圓帳戶", Kind: "bank", Currency: "JPY", OpeningDate: "2026-10-01"},
		{ID: new("stock"), Name: "投資", Kind: "investment", SettlementAccountID: "bank", OpeningDate: "2026-10-01", OpeningAmountMilli: 50000000},
	} {
		done[AccountWriteResult](j)(j.AccountAdd(j.ctx, a, local))
	}
	done[SubcategoryAddResult](j)(j.SubcategoryAdd(j.ctx, SubcategoryAddRequest{ID: new("bento"), Category: "food", Name: "便當", Icon: "utensils", Swatch: 1}, local))
	done[MerchantWriteResult](j)(j.MerchantAdd(j.ctx, MerchantAddRequest{ID: new("shop"), Name: "全家"}, local))
	done[TagWriteResult](j)(j.TagAdd(j.ctx, TagAddRequest{ID: new("trip"), Name: "旅行"}, local))
	done[BudgetWriteResult](j)(j.BudgetSet(j.ctx, BudgetSetRequest{Budget{TotalMilli: new(int64(20000000)), Categories: []CategoryBudget{{CategoryID: "food", LimitMilli: 8000000}}}}, local))
	done[RecurringWriteResult](j)(j.RecurringAdd(j.ctx, RecurringAddRequest{ID: new("music"), RecurringInput: RecurringInput{
		Kind: new("expense"), SubcategoryID: new("subscriptions"), AccountID: new("bank"), PaymentMethod: new("card"), Item: new("音樂"), AmountMilli: new(int64(149000)),
		Freq: new("monthly"), MonthDays: []int{10}, StartDate: new("2026-10-10"), EndKind: new("count"), EndCount: new(2),
	}}, offline))

	openEntry := func(subcategoryID string) ViewPrefillResult {
		t.Helper()
		before := j.calls
		got := done[ViewPrefillResult](j)(j.ViewPrefill(j.ctx, ViewPrefillRequest{SubcategoryID: subcategoryID}))
		j.want("打開記帳頁的子程序次數", j.calls-before, 1)
		return got
	}
	blank := openEntry("bento")
	if len(blank.Settings.Accounts) != 4 || len(blank.Settings.Recurring) != 1 || *blank.Settings.Budget.TotalMilli != 20000000 || len(blank.ItemUsage) != 0 {
		t.Fatalf("記帳頁 = %+v", blank)
	}
	j.want("還沒用過", []int{useCount(blank.SubcategoryUses, "bento"), useCount(blank.MerchantUses, "shop"), useCount(blank.TagUses, "trip")}, []int{0, 0, 0})

	lunch := TxAddRequest{ID: new("gui-lunch"), TxInput: TxInput{Kind: TxKindExpense, Date: "2026-11-05", Item: "雞腿便當", SubcategoryID: "bento", MerchantID: "shop",
		AccountID: "cash", PaymentMethod: "cash", AmountMilli: new(int64(120000)), TagIDs: []string{"trip"}}}
	if added := done[TxWriteResult](j)(j.TxAdd(j.ctx, lunch, offline)); added.IdempotentReplay {
		t.Fatalf("第 1 次送出 = %+v", added)
	}
	version := j.overview().LedgerVersion
	if again := done[TxWriteResult](j)(j.TxAdd(j.ctx, lunch, offline)); !again.IdempotentReplay || again.LedgerVersion != version {
		t.Fatalf("重送 = %+v，要停在第 %d 版", again, version)
	}
	done[TxWriteResult](j)(j.TxAdd(j.ctx, TxAddRequest{ID: new("gui-salary"), TxInput: TxInput{Kind: TxKindIncome, Date: "2026-11-01", SubcategoryID: "salary", AccountID: "bank",
		AmountMilli: new(int64(50000000))}}, offline))
	exchangeRate := RatedWriteOptions{RateOptions: RateOptions{Offline: true, Rates: []RateOverride{{RateQuery: RateQuery{Currency: "JPY", Date: "2026-11-02"}, Rate: 0.21}}}}
	exchanged := done[TxWriteResult](j)(j.TxAdd(j.ctx, TxAddRequest{ID: new("gui-exchange"), TxInput: TxInput{Kind: TxKindExchange, Date: "2026-11-02", AccountID: "bank", ToAccountID: "yen",
		AmountMilli: new(int64(2200000)), ToAmountMilli: new(int64(10000000))}}, exchangeRate))
	j.want("匯兌損益", exchanged.Transaction.SubcatAmountMilli, int64(100000))

	abroad := TxInput{Kind: TxKindExpense, Date: "2026-11-06", Item: "拉麵", SubcategoryID: "dinner", AccountID: "bank", PaymentMethod: "card", Currency: new("JPY"), AmountMilli: new(int64(1000000))}
	pending := done[TxWriteResult](j)(j.TxAdd(j.ctx, TxAddRequest{ID: new("gui-ramen"), TxInput: abroad}, offline))
	j.want("離線的外幣刷卡", []bool{pending.Transaction.PendingFill, pending.Transaction.IsEstimate}, []bool{true, true})
	settled := done[TxWriteResult](j)(j.TxEdit(j.ctx, TxEditRequest{ID: "gui-ramen", TxInput: abroad, SettledHomeAmountMilli: SetInt64(213000)}, offline))
	j.want("核銷", []any{settled.Transaction.IsEstimate, settled.Transaction.PendingFill, settled.Transaction.SubcatAmountMilli}, []any{false, false, int64(213000)})
	abroad.Note = "和朋友"
	noted := done[TxWriteResult](j)(j.TxEdit(j.ctx, TxEditRequest{ID: "gui-ramen", TxInput: abroad}, offline))
	j.want("只改備註", []any{noted.Transaction.IsEstimate, noted.Transaction.SubcatAmountMilli, *noted.Transaction.Note}, []any{false, int64(213000), "和朋友"})

	book := done[AccountBalanceResult](j)(j.AccountBalance(j.ctx, AccountBalanceRequest{ID: "cash", Date: "2026-11-07", Mode: BalanceModeCount}))
	j.want("盤點前的帳上餘額", book.BalanceMilli, int64(2880000))
	counted := done[TxWriteResult](j)(j.CashCountAdd(j.ctx, CashCountAddRequest{ID: new("gui-count"), AccountID: "cash", Date: "2026-11-07", ActualAmountMilli: new(int64(2800000))}, offline))
	j.want("盤點差額", counted.Transaction.SubcatAmountMilli, book.BalanceMilli-2800000)
	cost := done[AccountBalanceResult](j)(j.AccountBalance(j.ctx, AccountBalanceRequest{ID: "stock", Date: "2026-11-08", Mode: BalanceModeCost}))
	j.want("賣出前的成本", cost.BalanceMilli, int64(50000000))
	sold := done[TxWriteResult](j)(j.TxAdd(j.ctx, TxAddRequest{ID: new("gui-sale"), TxInput: TxInput{Kind: TxKindInvestmentSale, Date: "2026-11-08", AccountID: "stock", ToAccountID: "bank",
		AmountMilli: new(int64(20000000)), ToAmountMilli: new(int64(21500000))}}, offline))
	j.want("投資損益", sold.Transaction.SubcatAmountMilli, int64(1500000))
	j.want("到期的定期交易", done[RecurringGenerateResult](j)(j.RecurringGenerate(j.ctx, RecurringGenerateRequest{Today: "2026-11-12"})).GeneratedCount, 2)
	j.want("餘額", j.balances(), map[string]int64{"bank": 168789000, "cash": 2800000, "yen": 10000000, "stock": 30000000})

	version = j.overview().LedgerVersion
	batch, err := j.BatchApply(j.ctx, BatchApplyRequest{Operations: []Operation{
		TxAddRequest{ID: new("batch-drink"), TxInput: TxInput{Kind: TxKindExpense, Date: "2026-11-09", Item: "紅茶", SubcategoryID: "drinks", AccountID: "cash", PaymentMethod: "cash", AmountMilli: new(int64(35000))}},
		TxAddRequest{ID: new("batch-bento"), TxInput: TxInput{Kind: TxKindExpense, Date: "2026-11-09", Item: "雞腿便當", SubcategoryID: "bento", MerchantID: "shop", AccountID: "cash", PaymentMethod: "cash", AmountMilli: new(int64(125000))}},
		TxAddRequest{ID: new("batch-atm"), TxInput: TxInput{Kind: TxKindTransfer, Date: "2026-11-09", Item: "提款", AccountID: "bank", ToAccountID: "cash", AmountMilli: new(int64(1000000))}},
	}}, RatedWriteOptions{WriteOptions: WriteOptions{Sync: true, ExpectedVersion: &version}, RateOptions: offline.RateOptions})
	if applied := done[BatchApplyResult](j)(batch, err); applied.AppliedCount != 3 || applied.LedgerVersion != version+1 {
		t.Fatalf("批次 = %+v，原本是第 %d 版", applied, version)
	}
	j.want("批次的同步結果", *batch.Sync, SyncResult{Uploaded: true, Seq: 1})

	used := openEntry("bento")
	j.want("用過的次數", []int{useCount(used.SubcategoryUses, "bento"), useCount(used.MerchantUses, "shop"), useCount(used.TagUses, "trip")}, []int{2, 2, 1})
	j.want("常用品項", []any{len(used.ItemUsage), used.ItemUsage[0].Item, used.ItemUsage[0].UseCount, *used.ItemUsage[0].LastAccountID}, []any{1, "雞腿便當", 2, "cash"})

	browse(j)
	restoreFirstSnapshot(j, started.KeyID)
}

func browse(j *guiJourney) {
	j.t.Helper()
	november := j.overview()
	j.want("11 月", []int64{november.Home.ExpenseMilli, november.Home.IncomeMilli, november.Home.NetMilli}, []int64{822000, 51500000, 50678000})
	j.want("預算", november.Budget.TotalSpentMilli, int64(822000))
	october := done[ViewHomeResult](j)(j.ViewHome(j.ctx, ViewHomeRequest{Month: "2026-10", Today: "2026-11-12"}))
	j.want("10 月", []any{october.LedgerVersion, october.Home.ExpenseMilli, len(october.Home.Days), october.Budget.Month}, []any{november.LedgerVersion, int64(149000), 1, "2026-10"})
	calendar := done[ViewCalendarResult](j)(j.ViewCalendar(j.ctx, ViewCalendarRequest{Month: "2026-11"}))
	days := map[string]int64{}
	for _, d := range november.Home.Days {
		days[d.Date] = d.NetMilli
	}
	j.want("月曆的天數", len(calendar.Days), len(days))
	for _, d := range calendar.Days {
		j.want("月曆 "+d.Date, d.NetMilli, days[d.Date])
	}
	j.want("月曆合計", calendar.NetMilli, november.Home.NetMilli)

	found := done[TxSearchResult](j)(j.TxSearch(j.ctx, TxSearchRequest{Query: "便當"}))
	j.want("搜尋", transactionIDs(found.Transactions), []string{"batch-bento", "gui-lunch"})
	filtered := done[TxListResult](j)(j.TxList(j.ctx, TxListRequest{Month: "2026-11", AccountID: "cash", Kind: TxKindExpense}))
	j.want("篩選", transactionIDs(filtered.Transactions), []string{"batch-bento", "batch-drink", "gui-lunch"})

	for _, query := range []StatsQuery{
		{Period: StatsPeriodMonth, Anchor: "2026-11"},
		{Period: StatsPeriodSixMonth, Anchor: "2026-11"},
		{Period: StatsPeriodYear, Anchor: "2026"},
		{Period: StatsPeriodCustom, StartDate: "2026-11-01", EndDate: "2026-11-08"},
	} {
		for _, tab := range []StatsTab{StatsTabExpense, StatsTabIncome, StatsTabBalance} {
			query.Tab = tab
			stats := done[ViewStatsResult](j)(j.ViewStats(j.ctx, ViewStatsRequest{StatsQuery: query, Today: "2026-11-12"}))
			drill := done[ViewStatsDrillResult](j)(j.ViewStatsDrill(j.ctx, ViewStatsDrillRequest{StatsDrillFilter: StatsDrillFilter{StatsQuery: query}}))
			j.want("統計 "+string(query.Period)+" "+string(tab), drill.TotalMilli, stats.Current.TotalMilli)
			for _, c := range stats.Current.Categories {
				inside := done[ViewStatsDrillResult](j)(j.ViewStatsDrill(j.ctx, ViewStatsDrillRequest{StatsDrillFilter: StatsDrillFilter{StatsQuery: query, CategoryID: c.CategoryID}}))
				j.want("主類別 "+c.CategoryID, []any{inside.TotalMilli, inside.Count}, []any{c.AmountMilli, c.Count})
			}
		}
	}
	month := StatsQuery{Tab: StatsTabExpense, Period: StatsPeriodMonth, Anchor: "2026-11"}
	stats := done[ViewStatsResult](j)(j.ViewStats(j.ctx, ViewStatsRequest{StatsQuery: month, Today: "2026-11-12"}))
	j.want("統計頁的預算", *stats.Budget, *november.Budget)
	j.want("上個月", stats.Previous.TotalMilli, october.Home.ExpenseMilli)
	for name, tc := range map[string]struct {
		filter StatsDrillFilter
		ids    []string
	}{
		"主類別": {StatsDrillFilter{StatsQuery: month, CategoryID: "food"}, []string{"batch-bento", "batch-drink", "gui-lunch", "gui-ramen"}},
		"子類別": {StatsDrillFilter{StatsQuery: month, SubcategoryID: "bento"}, []string{"batch-bento", "gui-lunch"}},
		"店家":  {StatsDrillFilter{StatsQuery: month, MerchantID: "shop"}, []string{"batch-bento", "gui-lunch"}},
		"某一天": {StatsDrillFilter{StatsQuery: StatsQuery{Tab: StatsTabBalance, Period: StatsPeriodMonth, Anchor: "2026-11"}, Bucket: "2026-11-09"}, []string{"batch-bento", "batch-drink"}},
	} {
		drill := done[ViewStatsDrillResult](j)(j.ViewStatsDrill(j.ctx, ViewStatsDrillRequest{StatsDrillFilter: tc.filter}))
		j.want(name, transactionIDs(drill.Transactions), tc.ids)
	}
}

func restoreFirstSnapshot(j *guiJourney, keyID string) {
	j.t.Helper()
	saved := j.overview()
	everything := j.everyTransaction()
	j.want("雲端快照", len(done[SnapshotListResult](j)(j.SnapshotList(j.ctx)).Snapshots), 1)
	preview := done[SnapshotInspectResult](j)(j.SnapshotInspect(j.ctx, SnapshotInspectRequest{Seq: 1}))
	j.want("快照預覽", []any{preview.Seq, preview.TxCount, preview.KeyID}, []any{uint64(1), len(everything), keyID})

	done[TxWriteResult](j)(j.TxAdd(j.ctx, TxAddRequest{ID: new("gui-mistake"), TxInput: TxInput{Kind: TxKindExpense, Date: "2026-11-11", Item: "記錯了", SubcategoryID: "lunch", AccountID: "cash",
		PaymentMethod: "cash", AmountMilli: new(int64(999000))}}, RatedWriteOptions{RateOptions: RateOptions{Offline: true}}))
	j.want("待上傳", *j.overview().SyncStatus.PendingChanges, int64(1))
	synced := done[SyncRunResult](j)(j.Sync(j.ctx, ResolveNone))
	j.want("同步", []any{synced.Uploaded, synced.Seq, synced.GeneratedRecurring, synced.FilledRates}, []any{true, uint64(2), 0, 0})
	j.want("第 2 份快照的交易數", done[SnapshotInspectResult](j)(j.SnapshotInspect(j.ctx, SnapshotInspectRequest{Seq: 2})).TxCount, len(everything)+1)

	restored := done[SnapshotRestoreResult](j)(j.SnapshotRestore(j.ctx, SnapshotRestoreRequest{Seq: 1}))
	j.want("還原", restored, SnapshotRestoreResult{RestoredSeq: 1, Seq: 3, LedgerVersion: saved.LedgerVersion})
	after := j.overview()
	j.want("還原後的同步狀態", []any{*after.SyncStatus.SyncedSeq, *after.SyncStatus.PendingChanges}, []any{uint64(3), int64(0)})
	after.SyncStatus = saved.SyncStatus
	j.want("還原後的畫面", after, saved)
	j.want("還原後的交易", j.everyTransaction(), everything)
}

func buildKuramaiThatHoldsInspections(t *testing.T) ExecRunner {
	t.Helper()
	const path = "../ledger/snapshot_io.go"
	const inspect = "\treturn inspectFile(ctx, tmp, maxUserVersion)\n"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(raw), inspect) != 1 {
		t.Fatalf("%s 沒有剛好 1 個 %q", path, inspect)
	}
	held := strings.Replace(string(raw), inspect, "\tif os.Remove(os.Getenv(\"KURAMAI_TEST_HOLD\")) == nil {\n\t\t<-ctx.Done()\n\t}\n"+inspect, 1)
	replacement := filepath.Join(t.TempDir(), "snapshot_io.go")
	if err := os.WriteFile(replacement, []byte(held), 0o600); err != nil {
		t.Fatal(err)
	}
	return buildKuramaiWithCredStore(t, map[string]string{path: replacement})
}

func holdNextInspection(t *testing.T, dir string) (held func()) {
	t.Helper()
	token := filepath.Join(dir, "hold")
	if err := os.WriteFile(token, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KURAMAI_TEST_HOLD", token)
	return func() {
		t.Helper()
		for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if _, err := os.Stat(token); errors.Is(err, os.ErrNotExist) {
				return
			}
		}
		t.Fatal("子程序沒有停在檢查快照的步驟")
	}
}

func wantPlaintext(t *testing.T, pattern string) {
	t.Helper()
	found, err := filepath.Glob(pattern)
	if err != nil || len(found) != 1 {
		t.Fatalf("%s 找到 %v（%v），要 1 個解密後的暫存檔", pattern, found, err)
	}
	if raw, err := os.ReadFile(found[0]); err != nil || !strings.HasPrefix(string(raw), "SQLite format 3") {
		t.Fatalf("%s 不是明文帳本（%v）", found[0], err)
	}
}

func TestInterruptedSnapshotInspectLeavesNoPlaintext(t *testing.T) {
	runner := buildKuramaiThatHoldsInspections(t)
	r2 := newFakeR2(t)
	dataDir := useDataDir(t)
	holdDir := t.TempDir()
	tempDir := useTempDir(t)
	client := stubClient(t, runner)
	ctx := context.Background()
	if _, err := client.Init(ctx, InitRequest{Endpoint: r2.URL, Bucket: fakeBucket, AccessKeyID: "a", SecretAccessKey: "s"}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.SubcategoryAdd(ctx, SubcategoryAddRequest{Category: "food", Name: "便當", Icon: "utensils", Swatch: 1}, WriteOptions{Sync: true}); err != nil {
		t.Fatal(err)
	}
	inspect := func(ctx context.Context) <-chan error {
		done := make(chan error, 1)
		go func() {
			res, err := client.SnapshotInspect(ctx, SnapshotInspectRequest{Seq: 1})
			if err == nil && (res.Outcome != OutcomeOK || res.Data.Seq != 1 || res.Data.UserVersion == 0) {
				err = fmt.Errorf("SnapshotInspect() = %+v", res)
			}
			done <- err
		}()
		return done
	}

	t.Run("取消會強制結束子程序", func(t *testing.T) {
		held := holdNextInspection(t, holdDir)
		running, cancel := context.WithCancel(ctx)
		defer cancel()
		canceled := inspect(running)
		held()
		wantPlaintext(t, filepath.Join(tempDir, "kuramai-inspect-*", "inspect-*", "inspect-*.db"))

		if err := <-inspect(ctx); err != nil {
			t.Errorf("另一個呼叫停住時檢查快照：%v", err)
		}
		others := []<-chan error{inspect(ctx), inspect(ctx), inspect(ctx)}
		cancel()
		if err := <-canceled; !errors.Is(err, context.Canceled) {
			t.Errorf("得到 %v，要 context.Canceled", err)
		}
		for _, other := range others {
			if err := <-other; err != nil {
				t.Errorf("取消其中一個呼叫影響了另一個：%v", err)
			}
		}
		wantEmptyDir(t, tempDir)
	})

	t.Run("手動執行時收到 SIGTERM", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Windows 不能對其他程序送出 SIGTERM")
		}
		held := holdNextInspection(t, holdDir)
		limited, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(limited, runner.Path, "--env", "test", "snapshot", "inspect", "--seq", "1")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		held()
		wantPlaintext(t, filepath.Join(dataDir, "inspect-*", "inspect-*.db"))
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Wait(); err == nil || cmd.ProcessState.ExitCode() != ExitError {
			t.Errorf("中斷後 exit code = %d（%v），要 %d", cmd.ProcessState.ExitCode(), err, ExitError)
		}
		if left, err := filepath.Glob(filepath.Join(dataDir, "inspect-*")); err != nil || len(left) != 0 {
			t.Errorf("資料目錄還留著 %v（%v）", left, err)
		}
	})
}
