package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/reconcile"
	"github.com/JayWu07291/kuramai/rules"
)

const nicknameLabel = "對象暱稱"

func (c *cli) runNickname(ctx context.Context, args []string) error {
	return c.runResource(ctx, "reconcile nickname", args,
		action{"list", c.runNicknameList}, action{"set", c.runNicknameSet}, action{"delete", c.runNicknameDelete}, action{"test", c.runNicknameTest})
}

func (c *cli) runProfile(ctx context.Context, args []string) error {
	return c.runResource(ctx, "reconcile profile", args,
		action{"list", c.runProfileList}, action{"set", c.runProfileSet}, action{"delete", c.runProfileDelete}, action{"test", c.runProfileTest})
}

func (c *cli) runPassword(ctx context.Context, args []string) error {
	return c.runResource(ctx, "reconcile password", args,
		action{"list", c.runPasswordList}, action{"set", c.runPasswordSet}, action{"delete", c.runPasswordDelete})
}

func protoNickname(r reconcile.NicknameRule) cliproto.NicknameRule {
	return cliproto.NicknameRule{ID: r.ID, Nickname: r.Nickname, Patterns: append([]string{}, r.Patterns...)}
}

func (c *cli) runNicknameList(_ context.Context, args []string) error {
	fs := c.newFlagSet("kuramai reconcile nickname list")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	store, err := c.openReconcileStore()
	if err != nil {
		return err
	}
	names, err := store.Nicknames()
	if err != nil {
		return err
	}
	data := cliproto.NicknameListResult{SelfNames: append([]string{}, names.SelfNames...), Nicknames: make([]cliproto.NicknameRule, len(names.Counterparties))}
	for i, r := range names.Counterparties {
		data.Nicknames[i] = protoNickname(r)
	}
	c.emit(result{data: data, text: func(w io.Writer) {
		_, _ = fmt.Fprintf(w, "%s\t%s\n", reconcile.SelfNickname, strings.Join(data.SelfNames, "、"))
		for _, r := range data.Nicknames {
			_, _ = fmt.Fprintf(w, "%s (%s)\t%s\n", r.Nickname, r.ID, strings.Join(r.Patterns, "、"))
		}
	}})
	return nil
}

func (c *cli) runNicknameSet(_ context.Context, args []string) error {
	fs := c.newFlagSet("kuramai reconcile nickname set")
	in := c.addInputFlag(fs)
	if err := c.parseRequired(fs, args, "input"); err != nil {
		return err
	}
	var req cliproto.NicknameSetRequest
	if err := in.read(&req); err != nil {
		return err
	}
	hasRule := req.ID != "" || req.Nickname != "" || req.Patterns != nil
	if hasRule == (req.SelfNames != nil) {
		return usageErrorf("必須提供 nickname 與 patterns 設定 1 個對象暱稱，或只提供 self_names 設定本人姓名")
	}
	if err := checkNewID(optionalRef(req.ID), nicknameLabel); err != nil {
		return err
	}
	store, err := c.openReconcileStore()
	if err != nil {
		return err
	}
	if !hasRule {
		names, err := store.SetSelfNames(req.SelfNames)
		if err != nil {
			return err
		}
		c.emit(result{data: cliproto.NicknameSetResult{SelfNames: names}, text: func(w io.Writer) { _, _ = fmt.Fprintf(w, "已儲存 %d 個本人姓名。\n", len(names)) }})
		return nil
	}
	rule, err := store.UpsertNickname(reconcile.NicknameRule{ID: req.ID, Nickname: req.Nickname, Patterns: req.Patterns})
	if err != nil {
		return err
	}
	saved := protoNickname(rule)
	c.emit(result{data: cliproto.NicknameSetResult{Nickname: &saved}, text: func(w io.Writer) {
		_, _ = fmt.Fprintf(w, "已儲存對象暱稱 %s（id=%s，%d 個比對文字）。\n", saved.Nickname, saved.ID, len(saved.Patterns))
	}})
	return nil
}

func (c *cli) runNicknameDelete(_ context.Context, args []string) error {
	fs := c.newFlagSet("kuramai reconcile nickname delete")
	id := fs.String("id", "", "對象暱稱 ID（必填）")
	if err := c.parseRequired(fs, args, "id"); err != nil {
		return err
	}
	store, err := c.openReconcileStore()
	if err != nil {
		return err
	}
	if err := store.DeleteNickname(*id); err != nil {
		return err
	}
	c.emit(result{data: cliproto.NicknameDeleteResult{ID: *id}, text: func(w io.Writer) { _, _ = fmt.Fprintf(w, "已刪除對象暱稱 %s。\n", *id) }})
	return nil
}

func unmappedNames(err error) ([]string, error) {
	var unmapped *reconcile.UnmappedCounterpartyError
	if errors.As(err, &unmapped) {
		return unmapped.Names, nil
	}
	return []string{}, err
}

func (c *cli) runNicknameTest(_ context.Context, args []string) error {
	fs := c.newFlagSet("kuramai reconcile nickname test")
	in := c.addInputFlag(fs)
	if err := c.parseRequired(fs, args, "input"); err != nil {
		return err
	}
	var req cliproto.NicknameTestRequest
	if err := in.read(&req); err != nil {
		return err
	}
	if strings.TrimSpace(req.Text) == "" {
		return usageErrorf("reconcile nickname test 的 text 不得空白")
	}
	store, err := c.openReconcileStore()
	if err != nil {
		return err
	}
	names, err := store.Nicknames()
	if err != nil {
		return err
	}
	text, err := reconcile.PreviewText(req.Text, names)
	unmapped, err := unmappedNames(err)
	if err != nil {
		return err
	}
	data := cliproto.NicknameTestResult{UnmappedNames: unmapped}
	if len(unmapped) == 0 {
		data.SanitizedText = &text
	}
	c.emit(result{data: data, text: func(w io.Writer) {
		if data.SanitizedText != nil {
			_, _ = fmt.Fprintln(w, *data.SanitizedText)
		}
		printUnmapped(w, data.UnmappedNames)
	}})
	return nil
}

func printUnmapped(w io.Writer, names []string) {
	if len(names) > 0 {
		_, _ = fmt.Fprintf(w, "還沒有對象暱稱：%s\n", strings.Join(names, "、"))
	}
}

func transcode[T any](v any) (T, error) {
	var out T
	raw, err := json.Marshal(v)
	if err != nil {
		return out, err
	}
	return out, decodeStrictJSON(raw, &out)
}

func (c *cli) runProfileList(_ context.Context, args []string) error {
	fs := c.newFlagSet("kuramai reconcile profile list")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	store, err := c.openReconcileStore()
	if err != nil {
		return err
	}
	profiles, err := store.Profiles()
	if err != nil {
		return err
	}
	data := cliproto.ProfileListResult{Profiles: make([]cliproto.StatementProfile, len(profiles))}
	for i, p := range profiles {
		if data.Profiles[i], err = transcode[cliproto.StatementProfile](p); err != nil {
			return err
		}
	}
	c.emit(result{data: data, text: func(w io.Writer) {
		if len(data.Profiles) == 0 {
			_, _ = fmt.Fprintln(w, "還沒有對帳單設定檔。")
		}
		for _, p := range data.Profiles {
			_, _ = fmt.Fprintf(w, "%s (%s)\t%s\t付款帳戶 %s\n", p.Name, p.ID, p.Format, p.AccountID)
		}
	}})
	return nil
}

func (c *cli) runProfileSet(_ context.Context, args []string) error {
	fs := c.newFlagSet("kuramai reconcile profile set")
	in := c.addInputFlag(fs)
	if err := c.parseRequired(fs, args, "input"); err != nil {
		return err
	}
	var req cliproto.StatementProfile
	if err := in.read(&req); err != nil {
		return err
	}
	if err := checkNewID(optionalRef(req.ID), "對帳單設定檔"); err != nil {
		return err
	}
	if req.ID == "" {
		var err error
		if req.ID, err = randomUUIDv4(c.d.rand); err != nil {
			return err
		}
	}
	profile, err := transcode[reconcile.Profile](req)
	if err != nil {
		return err
	}
	if err := profile.Validate(); err != nil {
		return &codedError{cliproto.CodeInvalidProfile, err}
	}
	store, err := c.openReconcileStore()
	if err != nil {
		return err
	}
	if err := store.SaveProfile(profile); err != nil {
		return err
	}
	c.emit(result{data: cliproto.ProfileSetResult{Profile: req}, text: func(w io.Writer) {
		_, _ = fmt.Fprintf(w, "已儲存對帳單設定檔 %s（id=%s）。\n", req.Name, req.ID)
	}})
	return nil
}

func (c *cli) runProfileDelete(_ context.Context, args []string) error {
	fs := c.newFlagSet("kuramai reconcile profile delete")
	id := fs.String("id", "", "對帳單設定檔 ID（必填）")
	if err := c.parseRequired(fs, args, "id"); err != nil {
		return err
	}
	store, err := c.openReconcileStore()
	if err != nil {
		return err
	}
	if err := store.DeleteProfile(*id); err != nil {
		return err
	}
	c.emit(result{data: cliproto.ProfileDeleteResult{ID: *id}, text: func(w io.Writer) {
		_, _ = fmt.Fprintf(w, "已刪除對帳單設定檔 %s，以及為它保存的密碼。\n", *id)
	}})
	return nil
}

func (c *cli) runProfileTest(_ context.Context, args []string) error {
	fs := c.newFlagSet("kuramai reconcile profile test")
	var src statementSource
	src.addFlags(fs)
	if err := c.parseRequired(fs, args, "profile", "file"); err != nil {
		return err
	}
	store, err := c.openReconcileStore()
	if err != nil {
		return err
	}
	statement, profile, err := c.readStatement(store, src)
	if err != nil {
		return err
	}
	account := rules.PaymentAccount{ID: profile.AccountID, Kind: rules.AccountBank, Currency: rules.HomeCurrency}
	if i := slices.IndexFunc(statement.Lines, func(l reconcile.StatementLine) bool { return l.Currency != "" }); i >= 0 {
		account.Currency = strings.ToUpper(statement.Lines[i].Currency)
	}
	names, err := store.Nicknames()
	if err != nil {
		return err
	}
	lines, err := reconcile.PreviewStatement(reconcile.StartInput{Statement: statement, Profile: profile, Ledger: reconcile.LedgerState{Account: account}}, names)
	unmapped, err := unmappedNames(err)
	if err != nil {
		return withFallbackCode(cliproto.CodeInvalidStatement, err)
	}
	data := cliproto.ProfileTestResult{
		ProfileID: profile.ID, AccountID: profile.AccountID, EndingDate: optionalRef(statement.EndingDate), EndingBalanceMilli: statement.EndingBalanceMilli,
		StatementSummary: summaryOf(statement.Lines, func(l reconcile.StatementLine) (string, int64) { return l.Date, l.AmountMilli }),
		Lines:            make([]cliproto.StatementLine, len(lines)), UnmappedNames: unmapped,
	}
	for i, line := range lines {
		data.Lines[i] = protoStatementLine(line)
	}
	c.emit(result{data: data, text: func(w io.Writer) {
		_, _ = fmt.Fprintf(w, "讀到 %d 筆明細：存入 %s，支出 %s。\n", data.StatementSummary.LineCount, formatMilli(data.StatementSummary.InflowMilli), formatMilli(data.StatementSummary.OutflowMilli))
		for _, line := range data.Lines {
			_, _ = fmt.Fprintln(w, statementLineText(line))
		}
		printUnmapped(w, data.UnmappedNames)
	}})
	return nil
}

func (c *cli) passwordStore(store *reconcile.Store) (*reconcile.PasswordStore, error) {
	sealer, err := c.d.localSealer()
	if errors.Is(err, errors.ErrUnsupported) {
		return nil, &codedError{cliproto.CodeDPAPIUnsupported, fmt.Errorf("只有 Windows 可以用 DPAPI 保存 PDF 密碼，請改用 --password-stdin：%w", err)}
	}
	if err != nil {
		return nil, err
	}
	return reconcile.NewPasswordStore(store, sealer)
}

func (c *cli) openPasswords() (*reconcile.PasswordStore, error) {
	store, err := c.openReconcileStore()
	if err != nil {
		return nil, err
	}
	return c.passwordStore(store)
}

func (c *cli) runPasswordList(_ context.Context, args []string) error {
	fs := c.newFlagSet("kuramai reconcile password list")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	passwords, err := c.openPasswords()
	if err != nil {
		return err
	}
	saved, err := passwords.List()
	if err != nil {
		return err
	}
	data := cliproto.PasswordListResult{Passwords: make([]cliproto.SavedPassword, len(saved))}
	for i, p := range saved {
		data.Passwords[i] = cliproto.SavedPassword(p)
	}
	c.emit(result{data: data, text: func(w io.Writer) {
		if len(data.Passwords) == 0 {
			_, _ = fmt.Fprintln(w, "還沒有保存的 PDF 密碼。")
		}
		for _, p := range data.Passwords {
			note := ""
			if !p.Usable {
				note = "\t無法使用，要重新保存密碼，或刪除這個密碼"
			}
			_, _ = fmt.Fprintf(w, "設定檔 %s\t付款帳戶 %s%s\n", p.ProfileID, p.AccountID, note)
		}
	}})
	return nil
}

func (c *cli) runPasswordSet(_ context.Context, args []string) error {
	fs := c.newFlagSet("kuramai reconcile password set")
	data := cliproto.SavedPassword{Usable: true}
	fs.StringVar(&data.ProfileID, "profile", "", "對帳單設定檔 ID（必填）")
	fs.StringVar(&data.AccountID, "account", "", "設定檔的付款帳戶 ID（必填）")
	fromStdin := fs.Bool("password-stdin", false, "從標準輸入讀取 PDF 密碼（必填）")
	if err := c.parseRequired(fs, args, "profile", "account"); err != nil {
		return err
	}
	if !*fromStdin {
		return usageErrorf("reconcile password set 必須帶 --password-stdin，從標準輸入提供密碼")
	}
	passwords, err := c.openPasswords()
	if err != nil {
		return err
	}
	password, err := c.readSecret("--password-stdin", " PDF 密碼")
	if err != nil {
		return err
	}
	if err := passwords.Set(data.ProfileID, data.AccountID, password); err != nil {
		return err
	}
	c.emit(result{data: data, text: func(w io.Writer) { _, _ = fmt.Fprintf(w, "已保存設定檔 %s 的 PDF 密碼。\n", data.ProfileID) }})
	return nil
}

func (c *cli) runPasswordDelete(_ context.Context, args []string) error {
	fs := c.newFlagSet("kuramai reconcile password delete")
	id := fs.String("profile", "", "對帳單設定檔 ID（必填）")
	if err := c.parseRequired(fs, args, "profile"); err != nil {
		return err
	}
	passwords, err := c.openPasswords()
	if err != nil {
		return err
	}
	if err := passwords.Delete(*id); err != nil {
		return err
	}
	c.emit(result{data: cliproto.PasswordDeleteResult{ProfileID: *id}, text: func(w io.Writer) { _, _ = fmt.Fprintf(w, "已刪除設定檔 %s 的 PDF 密碼。\n", *id) }})
	return nil
}
