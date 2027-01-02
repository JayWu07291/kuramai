package cliproto

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestReconcileMethodsKeepSecretsOffTheCommandLine(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const secret = "不得出現在引數"
	password := StatementPassword{Password: secret}
	input := []string{"--input", "-"}
	for command, tc := range map[string]struct {
		call  func(*Client) error
		args  []string
		stdin string
	}{
		"reconcile start --account=a --file=f --format=pdf --profile=p --password-stdin --show-unmapped --sync": {func(c *Client) error {
			_, err := c.ReconcileStart(ctx, ReconcileStartRequest{AccountID: "a", File: "f", Format: "pdf", ProfileID: "p", StatementPassword: password, ShowUnmapped: true, Sync: true})
			return err
		}, nil, secret},
		"reconcile start --account=a --file=f --profile=p --use-saved-password": {func(c *Client) error {
			_, err := c.ReconcileStart(ctx, ReconcileStartRequest{AccountID: "a", File: "f", ProfileID: "p", StatementPassword: StatementPassword{UseSavedPassword: true}})
			return err
		}, nil, ""},
		"reconcile show --account=a": {func(c *Client) error {
			_, err := c.ReconcileShow(ctx, ReconcileShowRequest{AccountID: "a"})
			return err
		}, nil, ""},
		"reconcile refresh --account=a --sync": {func(c *Client) error {
			_, err := c.ReconcileRefresh(ctx, ReconcileRefreshRequest{AccountID: "a", Sync: true})
			return err
		}, nil, ""},
		"reconcile abort --account=a": {func(c *Client) error {
			_, err := c.ReconcileAbort(ctx, ReconcileAbortRequest{AccountID: "a"})
			return err
		}, nil, ""},
		"reconcile resolve --account=a": {func(c *Client) error {
			_, err := c.ReconcileResolve(ctx, ReconcileResolveRequest{AccountID: "a", SessionID: "s", RevisionID: "r", Resolutions: []ReconcileResolution{{ItemID: "line-001", Action: ReconcileActionMatch, TxID: "t"}}})
			return err
		}, input, `{"session_id":"s","revision_id":"r","resolutions":[{"item_id":"line-001","action":"match","tx_id":"t"}]}`},
		"reconcile commit --account=a --expected-session=s --expected-revision=r --allow-balance-mismatch --sync --offline --rate=JPY:2026-11-05=0.21": {func(c *Client) error {
			_, err := c.ReconcileCommit(ctx, ReconcileCommitRequest{AccountID: "a", ExpectedSessionID: "s", ExpectedRevisionID: "r", AllowBalanceMismatch: true, Sync: true,
				RateOptions: RateOptions{Offline: true, Rates: []RateOverride{{RateQuery: RateQuery{Currency: "JPY", Date: "2026-11-05"}, Rate: 0.21}}}})
			return err
		}, nil, ""},
		"reconcile nickname list": {func(c *Client) error { _, err := c.ReconcileNicknameList(ctx); return err }, nil, ""},
		"reconcile nickname set": {func(c *Client) error {
			_, err := c.ReconcileNicknameSet(ctx, NicknameSetRequest{NicknameRule: NicknameRule{Nickname: "室友", Patterns: []string{secret}}})
			return err
		}, input, `{"nickname":"室友","patterns":["` + secret + `"]}`},
		"reconcile nickname delete --id=n": {func(c *Client) error {
			_, err := c.ReconcileNicknameDelete(ctx, NicknameDeleteRequest{ID: "n"})
			return err
		}, nil, ""},
		"reconcile nickname test": {func(c *Client) error {
			_, err := c.ReconcileNicknameTest(ctx, NicknameTestRequest{Text: secret})
			return err
		}, input, `{"text":"` + secret + `"}`},
		"reconcile profile list": {func(c *Client) error { _, err := c.ReconcileProfileList(ctx); return err }, nil, ""},
		"reconcile profile set": {func(c *Client) error {
			_, err := c.ReconcileProfileSet(ctx, StatementProfile{Name: "n", Format: "json", AccountID: "a"})
			return err
		}, input, `{"name":"n","format":"json","account_id":"a","columns":{}}`},
		"reconcile profile delete --id=p": {func(c *Client) error {
			_, err := c.ReconcileProfileDelete(ctx, ProfileDeleteRequest{ID: "p"})
			return err
		}, nil, ""},
		"reconcile profile test --profile=p --file=f --password-stdin": {func(c *Client) error {
			_, err := c.ReconcileProfileTest(ctx, ProfileTestRequest{ProfileID: "p", File: "f", StatementPassword: password})
			return err
		}, nil, secret},
		"reconcile password list": {func(c *Client) error { _, err := c.ReconcilePasswordList(ctx); return err }, nil, ""},
		"reconcile password set --profile=p --account=a --password-stdin": {func(c *Client) error {
			_, err := c.ReconcilePasswordSet(ctx, PasswordSetRequest{ProfileID: "p", AccountID: "a", Password: secret})
			return err
		}, nil, secret},
		"reconcile password delete --profile=p": {func(c *Client) error {
			_, err := c.ReconcilePasswordDelete(ctx, PasswordDeleteRequest{ProfileID: "p"})
			return err
		}, nil, ""},
		"backup --out=o": {func(c *Client) error { _, err := c.Backup(ctx, "o"); return err }, nil, ""},
		"backup --out=o --include-local=l --passphrase-stdin": {func(c *Client) error {
			_, err := c.BackupWithOptions(ctx, BackupRequest{Out: "o", IncludeLocal: "l", Passphrase: secret})
			return err
		}, nil, secret},
		"backup restore-local --in=l --passphrase-stdin --replace": {func(c *Client) error {
			_, err := c.BackupRestoreLocal(ctx, BackupRestoreLocalRequest{In: "l", Passphrase: secret, Replace: true})
			return err
		}, nil, secret},
	} {
		r := &stubRunner{stdout: `{"protocol_version":2,"outcome":"ok","sync":null,"error":null,"data":{}}`}
		if err := tc.call(stubClient(t, r)); err != nil {
			t.Errorf("%s：%v", command, err)
		}
		if want := slices.Concat([]string{"--env", "test", "--json"}, strings.Fields(command), tc.args); !slices.Equal(r.got.Args, want) {
			t.Errorf("引數 = %v\n要 %v", r.got.Args, want)
		}
		if got := strings.TrimSpace(r.stdin); got != tc.stdin {
			t.Errorf("%s 的標準輸入 = %q，要 %q", command, got, tc.stdin)
		}
	}
}
