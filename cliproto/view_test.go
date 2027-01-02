package cliproto

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestViewMethodsBuildTheirCommands(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	month := StatsQuery{Tab: StatsTabExpense, Period: StatsPeriodMonth, Anchor: "2026-11"}
	custom := StatsQuery{Tab: StatsTabBalance, Period: StatsPeriodCustom, StartDate: "2026-11-01", EndDate: "2026-11-05"}
	for command, call := range map[string]func(*Client) error{
		"view home --month=2026-11": func(c *Client) error { _, err := c.ViewHome(ctx, ViewHomeRequest{Month: "2026-11"}); return err },
		"view home --month=2026-11 --today=2026-11-05 --sync": func(c *Client) error {
			_, err := c.ViewHome(ctx, ViewHomeRequest{Month: "2026-11", Today: "2026-11-05", Sync: true})
			return err
		},
		"view overview --month=2026-11 --today=2026-11-05 --sync": func(c *Client) error {
			_, err := c.ViewOverview(ctx, ViewOverviewRequest{Month: "2026-11", Today: "2026-11-05", Sync: true})
			return err
		},
		"view calendar --month=2026-11 --sync": func(c *Client) error {
			_, err := c.ViewCalendar(ctx, ViewCalendarRequest{Month: "2026-11", Sync: true})
			return err
		},
		"view stats --tab=expense --period=month --anchor=2026-11 --budget-month=2026-10 --today=2026-11-05 --sync": func(c *Client) error {
			_, err := c.ViewStats(ctx, ViewStatsRequest{StatsQuery: month, BudgetMonth: "2026-10", Today: "2026-11-05", Sync: true})
			return err
		},
		"view stats --tab=balance --period=custom --start=2026-11-01 --end=2026-11-05": func(c *Client) error {
			_, err := c.ViewStats(ctx, ViewStatsRequest{StatsQuery: custom})
			return err
		},
		"view stats-drill --tab=balance --period=custom --start=2026-11-01 --end=2026-11-05 --category=a --subcategory=b --merchant=c --bucket=2026-11-02 --sync": func(c *Client) error {
			_, err := c.ViewStatsDrill(ctx, ViewStatsDrillRequest{StatsDrillFilter: StatsDrillFilter{StatsQuery: custom, CategoryID: "a", SubcategoryID: "b", MerchantID: "c", Bucket: "2026-11-02"}, Sync: true})
			return err
		},
		"view prefill": func(c *Client) error { _, err := c.ViewPrefill(ctx, ViewPrefillRequest{}); return err },
		"view prefill --subcategory=lunch --sync": func(c *Client) error {
			_, err := c.ViewPrefill(ctx, ViewPrefillRequest{SubcategoryID: "lunch", Sync: true})
			return err
		},
	} {
		r := &stubRunner{stdout: `{"protocol_version":2,"outcome":"ok","sync":null,"error":null,"data":{}}`}
		if err := call(stubClient(t, r)); err != nil {
			t.Errorf("%s：%v", command, err)
		}
		if want := append([]string{"--env", "test", "--json"}, strings.Fields(command)...); !slices.Equal(r.got.Args, want) {
			t.Errorf("引數 = %v\n要 %v", r.got.Args, want)
		}
	}
}

func TestViewOverviewValidatesTheSyncError(t *testing.T) {
	t.Parallel()
	overview := func(syncError string) error {
		r := &stubRunner{stdout: `{"protocol_version":2,"outcome":"ok","sync":null,"error":null,"data":{"ledger_version":1,"sync_status":{"env":"test","sync_status":"unknown","sync_error":` + syncError + `}}}`}
		_, err := stubClient(t, r).ViewOverview(context.Background(), ViewOverviewRequest{Month: "2026-11"})
		return err
	}
	if err := overview(`{"category":"sync","code":"SYNC_STATE_UNKNOWN","message":"狀態檔損毀"}`); err != nil {
		t.Error(err)
	}
	if err := overview(`{"category":"sync","code":"SYNC_STATE_UNKNOWN"}`); !errors.Is(err, ErrInconsistentEnvelope) {
		t.Errorf("得到 %v，要 ErrInconsistentEnvelope", err)
	}
}

func useTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, dir)
	}
	return dir
}

func wantEmptyDir(t *testing.T, dir string) {
	t.Helper()
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Errorf("%s 還留著 %v（%v）", dir, left, err)
	}
}

func TestSnapshotMethodsKeepTheRecoveryKeyOutOfTheArguments(t *testing.T) {
	const secret = "kuramai-recovery:secret"
	ctx := context.Background()
	useTempDir(t)
	for _, key := range []string{"", secret} {
		for action, call := range map[string]func(*Client) error{
			"inspect": func(c *Client) error {
				_, err := c.SnapshotInspect(ctx, SnapshotInspectRequest{Seq: 7, RecoveryKey: key})
				return err
			},
			"restore": func(c *Client) error {
				_, err := c.SnapshotRestore(ctx, SnapshotRestoreRequest{Seq: 7, RecoveryKey: key})
				return err
			},
		} {
			r := &stubRunner{stdout: `{"protocol_version":2,"outcome":"ok","sync":null,"error":null,"data":{}}`}
			if err := call(stubClient(t, r)); err != nil {
				t.Fatal(err)
			}
			want := []string{"--env", "test", "--json", "snapshot", action, "--seq=7"}
			if key != "" {
				want = append(want, "--recovery-key=-")
			}
			got := slices.DeleteFunc(slices.Clone(r.got.Args), func(arg string) bool { return strings.HasPrefix(arg, "--temp-dir=") })
			if !slices.Equal(got, want) || r.stdin != key {
				t.Errorf("引數 = %v，標準輸入 = %q，要 %v 和 %q", got, r.stdin, want, key)
			}
			if strings.Contains(strings.Join(r.got.Args, " "), secret) {
				t.Errorf("snapshot %s 的引數含有復原金鑰", action)
			}
		}
	}
}

func TestSnapshotInspectOwnsAPrivateTempDirPerCall(t *testing.T) {
	base := useTempDir(t)
	var used []string
	failure := errors.New("子程序被中斷")
	client := stubClient(t, RunnerFunc(func(_ context.Context, req Request) (Response, error) {
		dir, ok := strings.CutPrefix(req.Args[len(req.Args)-1], "--temp-dir=")
		info, err := os.Stat(dir)
		if !ok || err != nil || !info.IsDir() || filepath.Dir(dir) != base {
			t.Fatalf("引數 = %v（%v），要帶 %s 底下的既有目錄", req.Args, err, base)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
			t.Errorf("暫存目錄權限 = %o，要 700", info.Mode().Perm())
		}
		used = append(used, dir)
		return Response{}, errors.Join(failure, os.WriteFile(filepath.Join(dir, "inspect-1.db"), []byte("明文"), 0o600))
	}))
	for range 2 {
		if _, err := client.SnapshotInspect(context.Background(), SnapshotInspectRequest{Seq: 1}); !errors.Is(err, failure) {
			t.Errorf("得到 %v，要 %v", err, failure)
		}
		wantEmptyDir(t, base)
	}
	if len(used) != 2 || used[0] == used[1] {
		t.Errorf("每次呼叫要用不同的目錄：%v", used)
	}
}
