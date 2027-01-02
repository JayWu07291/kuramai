package cliproto

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestClientOnlyAcceptsProtocolVersion2(t *testing.T) {
	t.Parallel()
	for version, want := range map[int]error{1: ErrUnsupportedProtocol, 2: nil, 3: ErrUnsupportedProtocol} {
		body := fmt.Sprintf(`{"protocol_version":%d,"outcome":"ok","sync":null,"error":null,"data":{"version":"1"}}`, version)
		if _, err := stubClient(t, &stubRunner{stdout: body}).Version(context.Background()); !errors.Is(err, want) {
			t.Errorf("protocol_version %d 得到 %v，要 %v", version, err, want)
		}
	}
}

func TestResourceMethodsBuildSingularCommands(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	version := int64(4)
	env := []string{"--env", "test", "--json"}
	const pairString = "配對字串"
	cases := []struct {
		name  string
		call  func(*Client) error
		args  []string
		stdin string
	}{
		{"tx list", func(c *Client) error {
			_, err := c.TxList(ctx, TxListRequest{Sync: true, Month: "2026-11", Limit: 3})
			return err
		}, []string{"tx", "list", "--sync", "--month=2026-11", "--limit=3"}, ""},
		{"category list", func(c *Client) error { _, err := c.CategoryList(ctx, CategoryListRequest{}); return err }, []string{"category", "list"}, ""},
		{"subcategory add", func(c *Client) error {
			_, err := c.SubcategoryAdd(ctx, SubcategoryAddRequest{Category: "food", Name: "便當", Icon: "utensils", Swatch: 1}, WriteOptions{ExpectedVersion: &version})
			return err
		}, []string{"subcategory", "add", "--expected-version=4", "--input", "-"}, `{"category":"food","name":"便當","icon":"utensils","swatch":1}`},
		{"snapshot list", func(c *Client) error { _, err := c.SnapshotList(ctx); return err }, []string{"snapshot", "list"}, ""},
		{"snapshot restore", func(c *Client) error {
			_, err := c.SnapshotRestore(ctx, SnapshotRestoreRequest{Seq: 7})
			return err
		}, []string{"snapshot", "restore", "--seq=7"}, ""},
		{"pair show", func(c *Client) error { _, err := c.PairShow(ctx); return err }, []string{"pair", "show"}, ""},
		{"pair join", func(c *Client) error {
			_, err := c.PairJoin(ctx, PairJoinRequest{PairString: pairString})
			return err
		}, []string{"pair", "join", "--input", "-"}, `{"pair_string":"` + pairString + `"}`},
		{"pair remove", func(c *Client) error { _, err := c.PairRemove(ctx); return err }, []string{"pair", "remove"}, ""},
		{"rate get", func(c *Client) error {
			_, err := c.RateGet(ctx, RateGetRequest{Queries: []RateQuery{{Currency: "JPY", Date: "2026-11-10"}}})
			return err
		}, []string{"rate", "get", "--input", "-"}, `{"queries":[{"currency":"JPY","date":"2026-11-10"}]}`},
		{"rate fill", func(c *Client) error { _, err := c.RateFill(ctx, RateFillRequest{Sync: true}); return err }, []string{"rate", "fill", "--sync"}, ""},
		{"meta", func(c *Client) error { _, err := c.Meta(ctx); return err }, []string{"meta"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &stubRunner{stdout: `{"protocol_version":2,"outcome":"ok","sync":null,"error":null,"data":{"rates":[{"currency":"JPY","date":"2026-11-10","rate":0.21,"error":null}],"ledger_version":1}}`}
			if err := tc.call(stubClient(t, r)); err != nil {
				t.Fatal(err)
			}
			if want := slices.Concat(env, tc.args); !slices.Equal(r.got.Args, want) {
				t.Errorf("引數 = %v，要 %v", r.got.Args, want)
			}
			if strings.TrimSpace(r.stdin) != tc.stdin {
				t.Errorf("標準輸入 = %q，要 %q", r.stdin, tc.stdin)
			}
		})
	}
}

func TestMetaNeedsNoEnv(t *testing.T) {
	t.Parallel()
	r := &stubRunner{stdout: `{"protocol_version":2,"outcome":"ok","sync":null,"error":null,"data":{"home_currency":"TWD"}}`}
	res, err := Meta(context.Background(), r)
	if err != nil || res.Data.HomeCurrency != "TWD" {
		t.Errorf("Meta() = %+v（%v）", res, err)
	}
	if want := []string{"--json", "meta"}; !slices.Equal(r.got.Args, want) {
		t.Errorf("引數 = %v，要 %v", r.got.Args, want)
	}
}

func TestRateItemsCarryExactlyOneOfRateAndError(t *testing.T) {
	t.Parallel()
	const failure = `{"category":"validation","code":"MARKET_RATE_UNAVAILABLE","message":"取不到"}`
	for _, tc := range []struct {
		name  string
		item  string
		valid bool
	}{
		{"匯率", `"rate":0.21,"error":null`, true},
		{"錯誤", `"rate":null,"error":` + failure, true},
		{"都沒有", `"rate":null,"error":null`, false},
		{"都有", `"rate":0.21,"error":` + failure, false},
		{"錯誤缺 message", `"rate":null,"error":{"category":"validation","code":"MARKET_RATE_UNAVAILABLE"}`, false},
		{"匯率是 0", `"rate":0,"error":null`, false},
		{"匯率是負數", `"rate":-0.21,"error":null`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &stubRunner{stdout: `{"protocol_version":2,"outcome":"ok","sync":null,"error":null,"data":{"rates":[{"currency":"JPY","date":"2026-11-10",` + tc.item + `}]}}`}
			res, err := stubClient(t, r).RateGet(context.Background(), RateGetRequest{Queries: []RateQuery{{Currency: "JPY", Date: "2026-11-10"}}})
			if tc.valid {
				if err != nil || len(res.Data.Rates) != 1 || res.Data.Rates[0].Currency != "JPY" {
					t.Errorf("RateGet() = %+v（%v）", res, err)
				}
				return
			}
			if !errors.Is(err, ErrInconsistentEnvelope) {
				t.Errorf("得到 %v，要 %v", err, ErrInconsistentEnvelope)
			}
		})
	}
}

func TestRateGetResultRejectsIncompleteItems(t *testing.T) {
	t.Parallel()
	rate := func(v float64) *float64 { return &v }
	query := RateQuery{Currency: "JPY", Date: "2026-11-10"}
	if err := (RateGetResult{Rates: []RateItem{{RateQuery: query, Rate: rate(0.21)}}}).validate(); err != nil {
		t.Errorf("正常匯率 = %v", err)
	}
	for name, res := range map[string]RateGetResult{
		"沒有 rates": {},
		"缺幣別":      {Rates: []RateItem{{RateQuery: RateQuery{Date: query.Date}, Rate: rate(1)}}},
		"缺日期":      {Rates: []RateItem{{RateQuery: RateQuery{Currency: query.Currency}, Rate: rate(1)}}},
		"NaN":      {Rates: []RateItem{{RateQuery: query, Rate: rate(math.NaN())}}},
		"無限大":      {Rates: []RateItem{{RateQuery: query, Rate: rate(math.Inf(1))}}},
		"負無限大":     {Rates: []RateItem{{RateQuery: query, Rate: rate(math.Inf(-1))}}},
	} {
		if err := res.validate(); err == nil {
			t.Errorf("%s 應拒絕", name)
		}
	}
}

func TestRateGetRequiresOneItemPerQueryInOrder(t *testing.T) {
	t.Parallel()
	const jpy = `{"currency":"JPY","date":"2026-11-10","rate":0.21,"error":null}`
	const usd = `{"currency":"USD","date":"2026-11-10","rate":32.5,"error":null}`
	const oldJPY = `{"currency":"JPY","date":"2026-11-09","rate":0.21,"error":null}`
	queries := []RateQuery{{Currency: "JPY", Date: "2026-11-10"}, {Currency: "USD", Date: "2026-11-10"}}
	for _, tc := range []struct {
		name  string
		rates string
		valid bool
	}{
		{"相同順序", `[` + jpy + `,` + usd + `]`, true},
		{"null", `null`, false},
		{"空清單", `[]`, false},
		{"少 1 筆", `[` + jpy + `]`, false},
		{"多 1 筆", `[` + jpy + `,` + usd + `,` + usd + `]`, false},
		{"順序相反", `[` + usd + `,` + jpy + `]`, false},
		{"日期不同", `[` + oldJPY + `,` + usd + `]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &stubRunner{stdout: `{"protocol_version":2,"outcome":"ok","sync":null,"error":null,"data":{"rates":` + tc.rates + `}}`}
			res, err := stubClient(t, r).RateGet(context.Background(), RateGetRequest{Queries: queries})
			if tc.valid {
				if err != nil || len(res.Data.Rates) != 2 {
					t.Errorf("RateGet() = %+v（%v）", res, err)
				}
				return
			}
			var protocolErr *ProtocolError
			if !errors.As(err, &protocolErr) || !errors.Is(err, ErrInconsistentEnvelope) || protocolErr.ExitCode != ExitOK {
				t.Errorf("得到 %v，要包住 %v 的 ProtocolError", err, ErrInconsistentEnvelope)
			}
		})
	}
}

func TestRateFillOnlyOmitsTheLedgerVersionWhenPartial(t *testing.T) {
	t.Parallel()
	const failure = `{"category":"internal","code":"INTERNAL_ERROR","message":"讀不到帳本"}`
	for _, tc := range []struct {
		name    string
		outcome string
		failure string
		version string
		exit    int
		valid   bool
	}{
		{"ok 有版本", "ok", "null", "0", ExitOK, true},
		{"ok 沒有版本", "ok", "null", "null", ExitOK, false},
		{"partial 有版本", "partial", failure, "4", ExitPartial, true},
		{"partial 沒有版本", "partial", failure, "null", ExitPartial, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &stubRunner{exit: tc.exit, stdout: `{"protocol_version":2,"outcome":"` + tc.outcome + `","sync":null,"error":` + tc.failure + `,"data":{"filled_rates":1,"remaining_pending":null,"ledger_version":` + tc.version + `}}`}
			res, err := stubClient(t, r).RateFill(context.Background(), RateFillRequest{})
			if !tc.valid {
				if !errors.Is(err, ErrInconsistentEnvelope) {
					t.Errorf("得到 %v，要 %v", err, ErrInconsistentEnvelope)
				}
				return
			}
			if err != nil || (res.Data.LedgerVersion == nil) != (tc.version == "null") {
				t.Errorf("RateFill() = %+v（%v）", res, err)
			}
		})
	}
}

func TestNotFoundIsAMissingErrorWithExitCode1(t *testing.T) {
	t.Parallel()
	e := NewError(CodeNotFound, "找不到指定的資料")
	if e.Category != CategoryMissing || e.ExitCode() != ExitError || e.validate() != nil {
		t.Errorf("NOT_FOUND = %+v（exit %d）", e, e.ExitCode())
	}
	if len(categories) != 7 {
		t.Errorf("category 有 %d 個，協定固定 7 個", len(categories))
	}
}

func TestMetaAndPairingThroughTheCompiledExecutable(t *testing.T) {
	t.Parallel()
	runner := newScopedRunner(buildKuramaiWithCredStore(t, nil))
	ctx := context.Background()
	meta, err := Meta(ctx, runner)
	if err != nil || meta.Outcome != OutcomeOK || len(meta.Data.Icons) == 0 || meta.Data.SwatchCount == 0 {
		t.Fatalf("Meta() = %+v（%v）", meta, err)
	}

	r2 := newFakeR2(t)
	client := stubClient(t, runner)
	runner.useDataDir(t)
	if _, err := client.Init(ctx, InitRequest{Endpoint: r2.URL, Bucket: fakeBucket, AccessKeyID: "a", SecretAccessKey: "s"}); err != nil {
		t.Fatal(err)
	}
	shown, err := client.PairShow(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.SubcategoryAdd(ctx, SubcategoryAddRequest{Category: "food", Name: "便當", Icon: "utensils", Swatch: 1}, WriteOptions{Sync: true}); err != nil {
		t.Fatal(err)
	}

	runner.useDataDir(t)
	joined, err := client.PairJoin(ctx, PairJoinRequest{PairString: shown.Data.PairString})
	if err != nil || joined.Outcome != OutcomeOK || joined.Sync == nil || !joined.Sync.PullUpdated || joined.Sync.Seq != 1 || joined.Data.LedgerVersion != 1 {
		t.Fatalf("PairJoin() = %+v（%v）", joined, err)
	}
	if removed, err := client.PairRemove(ctx); err != nil || removed.Data.Env != EnvTest {
		t.Fatalf("PairRemove() = %+v（%v）", removed, err)
	}
	st, err := client.Status(ctx, StatusRequest{})
	if err != nil || st.Data.Paired == nil || *st.Data.Paired || st.Data.LedgerVersion != 1 {
		raw, _ := json.Marshal(st.Data)
		t.Errorf("解除配對後 Status() = %s（%v）", raw, err)
	}
}
