package reconcile

import (
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

func TestUnmappedNamesBlockTheSessionUntilTheyHaveNicknames(t *testing.T) {
	t.Parallel()
	s, dir := openTestStore(t)
	in := StartInput{
		Statement: Statement{Lines: []StatementLine{
			{Date: "2026-11-03", Description: "跨行轉帳 王○明", AmountMilli: -500000},
			{Date: "2026-11-04", Description: "轉帳", CounterpartyRaw: "陳小華", AmountMilli: -300000, Note: "給陳小華"},
			{Date: "2026-11-05", Description: "林範例 自行轉入", AmountMilli: 100000},
			{Date: "2026-11-06", Description: "匯款人:王大明", AmountMilli: 100000},
		}},
		Profile: Profile{CounterpartyPatterns: []string{`匯款人:(\S+)`}},
		Ledger:  ledgerOf(1), Now: testNow,
	}
	_, err := s.StartSession(in)
	var unmapped *UnmappedCounterpartyError
	if !errors.As(err, &unmapped) || !errors.Is(err, ErrUnmappedCounterparty) {
		t.Fatalf("得到 %v，要 UnmappedCounterpartyError", err)
	}
	if want := []string{"王○明", "陳小華", "王大明"}; !slices.Equal(unmapped.Names, want) {
		t.Errorf("還沒設定的對象 = %v，要 %v", unmapped.Names, want)
	}
	if files := storedFiles(t, dir); len(files) != 0 {
		t.Errorf("被擋下後寫了檔案：%v", files)
	}
	for _, name := range realNames {
		if regexp.MustCompile(regexp.QuoteMeta(name)).MatchString(err.Error()) {
			t.Errorf("錯誤訊息含有真實姓名 %s", name)
		}
	}

	if err := s.SaveNicknames(nicknames); err != nil {
		t.Fatal(err)
	}
	got, err := s.StartSession(in)
	if err != nil {
		t.Fatal(err)
	}
	wantText := []string{"跨行轉帳 室友", "轉帳", "本人 自行轉入", "匯款人:室友"}
	wantNickname := []string{"室友", "同事甲", SelfNickname, "室友"}
	for i, it := range got.Items {
		if it.Line.Description != wantText[i] || it.Line.CounterpartyNickname != wantNickname[i] {
			t.Errorf("第 %d 筆明細 = %q／%q，要 %q／%q", i+1, it.Line.Description, it.Line.CounterpartyNickname, wantText[i], wantNickname[i])
		}
		if _, err := decide(s, in.Ledger, it.ID, ResolutionInput{Action: ActionIgnore}); err != nil {
			t.Fatal(err)
		}
	}
	if got.Items[1].Line.Note != "給同事甲" {
		t.Errorf("附註 = %q", got.Items[1].Line.Note)
	}
	checkNoRealNames(t, dir)
	if err := commit(s); err != nil {
		t.Fatal(err)
	}
	checkNoRealNames(t, dir)
}

func TestCounterpartyFieldMustBeFullyMapped(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]bool{
		"王○明": true, "王＊明": true, "王大明": true, "0123 王○明": true, "陳 小 華": true,
		"王○明先生": false, "王○明 李大華": false, "範例商行": false, "0123-456": false,
	} {
		masker, err := pseudonymizerFor(nicknames, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, err = sanitize([]StatementLine{{CounterpartyRaw: raw}}, masker)
		if (err == nil) != want {
			t.Errorf("對方戶名 %q 得到 %v，通過要是 %v", raw, err, want)
		}
	}
}

func TestMaskedNameDetector(t *testing.T) {
	t.Parallel()
	for text, want := range map[string][]string{
		"跨行轉帳 王○明 手機":            {"王○明"},
		"王○明陳○華":                 {"王○明", "陳○華"},
		"歐陽○明匯入":                 {"歐陽○明"},
		"王○○":                    {"王○○"},
		"王 ○ 明":                  {"王 ○ 明"},
		"陳*華、李＊文":                {"陳*華", "李＊文"},
		"陳O華":                    {"陳O華"},
		"陳**":                    {"陳**"},
		"○小明":                    {"○小"},
		"卡號****1234":             nil,
		"7‧ELEVEN":               nil,
		"星巴克・ABC":                nil,
		"陳•華、李・文":                {"陳•華", "李・文"},
		"星巴克・台北店":                nil,
		"星巴克·台北店":                nil,
		"全家・便利超商":                nil,
		"全家•便利超商 手續費":            nil,
		"全家 ‧ 便利超商":              nil,
		"收款全家・便利超商":              nil,
		"付款給星巴克・台北店":             nil,
		"轉帳給王•小明":                {"王•小"},
		"匯款給王•小明":                {"王•小"},
		"付款給王•小明":                {"王•小"},
		"轉出給王•小明":                {"王•小"},
		"給王•小明":                  {"王•小"},
		"收款王•小明":                 {"王•小"},
		"付款王•小明":                 {"王•小"},
		"還款王•小明":                 {"王•小"},
		"收 款王•小明":                {"王•小"},
		"收款歐陽・小明":                {"歐陽・小"},
		"林小・明收款":                 {"小・明"},
		"王•明":                    {"王•明"},
		"王•小明":                   {"王•小"},
		"歐陽・明":                   {"歐陽・明"},
		"歐陽・小明":                  {"歐陽・小"},
		"匯款陳•小明":                 {"陳•小"},
		"林小・明匯入":                 {"小・明"},
		"星巴克○台北店":                {"克○台"},
		"末四碼*1234":               nil,
		"卡拉OK 消費":                nil,
		"二〇二六年":                  nil,
		"Uber *Trip":             nil,
		"王 ＊ 明":                  {"王 ＊ 明"},
		"王 ＊ ＊":                  {"王 ＊ ＊"},
		"王×明":                    {"王×明"},
		"王o明":                    {"王o明"},
		"王 ｘ 明":                  {"王 ｘ 明"},
		"王□明":                    {"王□明"},
		"*小明":                    {"*小"},
		"王\u200b＊\u00a0明":        {"王\u200b＊\u00a0明"},
		"可樂×2":                   nil,
		"午餐 *":                   {"餐 *"},
		"轉帳 王小 ＊":                {"小 ＊"},
		"轉帳 王小 ○":                {"小 ○"},
		"轉帳 王小　＊ 1月房租":           {"小　＊"},
		"王小 □ 1234":              {"小 □"},
		"跨行轉帳 ＊":                 nil,
		"王小 ＊ 1234":              {"小 ＊"},
		"王小 X 1234":              {"小 X"},
		"可樂 x 12 罐":              nil,
		"可樂 × 2":                 nil,
		"Fox 福斯":                 nil,
		"**** **** **** 1234 刷卡": nil,
	} {
		runes := []rune(text)
		var got []string
		for _, at := range maskedNames(runes) {
			got = append(got, string(runes[at.start:at.end]))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q 偵測到 %q，要 %q", text, got, want)
		}
	}
}

func TestExactPatternsWinOverMaskedOnes(t *testing.T) {
	t.Parallel()
	masker, err := newPseudonymizer(NicknameConfig{Counterparties: []NicknameRule{
		{Nickname: "室友", Patterns: []string{"王○明"}}, {Nickname: "表哥", Patterns: []string{"王大明"}}, {Nickname: "房東", Patterns: []string{"陳○"}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := masker.apply("王大明與王*明在陳列館", false).text; got != "表哥與室友在陳列館" {
		t.Errorf("得到 %q", got)
	}
}

func TestNicknameConfigValidation(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]NicknameConfig{
		"空白暱稱":       {Counterparties: []NicknameRule{{Nickname: " ", Patterns: []string{"王○明"}}}},
		"暱稱是遮罩姓名":    {Counterparties: []NicknameRule{{Nickname: "王○明", Patterns: []string{"王○明"}}}},
		"暱稱含有本人姓名":   {SelfNames: []string{"林範例"}, Counterparties: []NicknameRule{{Nickname: "林範例的室友", Patterns: []string{"王○明"}}}},
		"沒有比對文字":     {Counterparties: []NicknameRule{{Nickname: "室友"}}},
		"比對文字太短":     {Counterparties: []NicknameRule{{Nickname: "室友", Patterns: []string{"王"}}}},
		"比對文字全是遮罩":   {Counterparties: []NicknameRule{{Nickname: "室友", Patterns: []string{"○○"}}}},
		"比對文字對應 2 人": {Counterparties: []NicknameRule{{Nickname: "室友", Patterns: []string{"王○明"}}, {Nickname: "同事", Patterns: []string{"王○明"}}}},
	} {
		if c.Validate() == nil {
			t.Errorf("%s：沒有錯誤", name)
		}
	}
}

func TestEveryNameProbeFailsClosedOnImportBackfillAndCommit(t *testing.T) {
	t.Parallel()
	branches := Profile{CounterpartyPatterns: []string{`匯款人:(.+)|收款人:(.+)`}}
	uncaptured := Profile{CounterpartyPatterns: []string{`付給(\S+)|轉給\S+`}}
	for _, tc := range []struct {
		text    string
		profile Profile
	}{
		{"匯款人:王大明", Profile{}},
		{"匯款人：王大明", Profile{}},
		{"收款人 王大明", Profile{}},
		{"戶名:王大明", Profile{}},
		{"王 ＊ 明", Profile{}},
		{"王×明", Profile{}},
		{"*小明", Profile{}},
		{"王o明", Profile{}},
		{"王○明", Profile{}},
		{"王 Ｘ 明", Profile{}},
		{"王□明", Profile{}},
		{"戶名 王大明", Profile{}},
		{"戶名王大明", Profile{}},
		{"戶　名：王大明", Profile{}},
		{"收款人：(王大明)", Profile{}},
		{"收款人【王大明】", Profile{}},
		{"匯款人:1234 王大明", Profile{}},
		{"匯款人:1234王大明", Profile{}},
		{"匯款人帳號:1234 王大明", Profile{}},
		{"匯款人:手機轉帳 王大明", Profile{}},
		{"* 小明", Profile{}},
		{"○ 小明", Profile{}},
		{"〇 小明", Profile{}},
		{"◯小明", Profile{}},
		{"＊ 小明", Profile{}},
		{"× 小明", Profile{}},
		{"o 小明", Profile{}},
		{"O 小明", Profile{}},
		{"●小明", Profile{}},
		{"● 小明", Profile{}},
		{"王＊＊", Profile{}},
		{"收 款 人：王大明", Profile{}},
		{"匯　款　人：王大明", Profile{}},
		{"受 款 人 王大明", Profile{}},
		{"付 款 人:王大明", Profile{}},
		{"存 款　人:王大明", Profile{}},
		{"轉 出 人:王大明", Profile{}},
		{"轉 入 人:王大明", Profile{}},
		{"收款 人：王大明", Profile{}},
		{"對象：王大明", Profile{}},
		{"對 象：王大明", Profile{}},
		{"戶 名 稱：王大明", Profile{}},
		{"姓　名：王大明", Profile{}},
		{"轉帳 王小 ＊", Profile{}},
		{"轉帳 王小 ○", Profile{}},
		{"王\u200b＊\u00a0明", Profile{}},
		{"收款人:陳小華", branches},
		{"匯款人:王大明", branches},
		{"轉給陳小華", uncaptured},
		{"付給陳小華", uncaptured},
		{"轉給 陳小華", Profile{}},
		{"轉給陳小華", Profile{}},
		{"轉 給：陳小華", Profile{}},
		{"匯給 陳小華", Profile{}},
		{"轉至 陳小華", Profile{}},
		{"匯至 陳小華", Profile{}},
		{"付給 陳小華", Profile{}},
		{"收自 陳小華", Profile{}},
		{"來自 陳小華", Profile{}},
		{"轉給 陳•華", Profile{}},
		{"陳•華", Profile{}},
		{"陳·華", Profile{}},
		{"陳‧華", Profile{}},
		{"陳・華", Profile{}},
		{"陳••", Profile{}},
		{"陳・・", Profile{}},
		{"王•明", Profile{}},
		{"王•小明", Profile{}},
		{"歐陽・明", Profile{}},
		{"轉帳給王•小明", Profile{}},
		{"收款王•小明", Profile{}},
		{"轉帳給王小明", Profile{}},
		{"匯款給 王小明", Profile{}},
		{"付給 付小華", Profile{}},
		{"付給付小華", Profile{}},
		{"付給 付小華、陳小華", Profile{}},
		{"來自 行小華", Profile{}},
		{"來自行小華", Profile{}},
		{"收自 動小華", Profile{}},
		{"來自 來水明", Profile{}},
		{"支付給付 陳小華", Profile{}},
		{"代收自來水費 陳小華", Profile{}},
	} {
		t.Run(tc.text, func(t *testing.T) {
			l := ledgerOf(1)
			for field, in := range map[string]StatementLine{
				"摘要": {Date: "2026-11-05", Description: tc.text, AmountMilli: -1000},
				"附註": {Date: "2026-11-05", Note: tc.text, AmountMilli: -1000},
				"對象": {Date: "2026-11-05", CounterpartyRaw: tc.text, AmountMilli: -1000},
			} {
				s, dir := openTestStore(t)
				_, err := s.StartSession(StartInput{Statement: Statement{Lines: []StatementLine{in}}, Profile: tc.profile, Ledger: l, Now: testNow})
				if !errors.Is(err, ErrUnmappedCounterparty) || strings.Contains(err.Error(), tc.text) {
					t.Errorf("%s得到 %v，要 ErrUnmappedCounterparty", field, err)
				}
				if files := storedFiles(t, dir); len(files) != 0 {
					t.Errorf("%s被擋下後寫了檔案：%v", field, files)
				}
			}

			s, dir := openTestStore(t)
			draft, err := s.StartSession(StartInput{Statement: Statement{Lines: []StatementLine{line("2026-11-05", "提款", -1000)}}, Profile: tc.profile, Ledger: l, Now: testNow})
			if err != nil {
				t.Fatal(err)
			}
			before := filesUnder(t, dir)
			clean := NewTx{Kind: rules.KindExpense, SubcategoryID: "lunch", Item: "午餐"}
			for field, tx := range map[string]NewTx{
				"品項": {Kind: rules.KindExpense, SubcategoryID: "lunch", Item: tc.text},
				"備註": {Kind: rules.KindExpense, SubcategoryID: "lunch", Note: tc.text},
			} {
				if _, err := decide(s, l, "line-001", ResolutionInput{Action: ActionAddTx, NewTx: &tx}); !errors.Is(err, ErrUnmappedCounterparty) {
					t.Errorf("補記%s得到 %v，要 ErrUnmappedCounterparty", field, err)
				}
			}
			if after := filesUnder(t, dir); !maps.Equal(after, before) {
				t.Error("被擋下的補記改了草稿")
			}

			if draft, err = decide(s, l, "line-001", ResolutionInput{Action: ActionAddTx, NewTx: &clean}); err != nil {
				t.Fatal(err)
			}
			draft.Items[0].Resolution.NewTx.Note = tc.text
			changes, err := draft.BuildCommitChanges(l, CommitOptions{Now: testNow, Nicknames: &NicknameConfig{}})
			if !errors.Is(err, ErrUnmappedCounterparty) || len(changes) != 0 {
				t.Errorf("提交前檢查得到 %d 個變更（%v），要 ErrUnmappedCounterparty", len(changes), err)
			}
		})
	}
}

func TestCommitChecksBackfillsAgainstTheCurrentNicknames(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	if err := s.SaveNicknames(nicknames); err != nil {
		t.Fatal(err)
	}
	l := ledgerOf(1)
	in := StartInput{Statement: Statement{Lines: []StatementLine{line("2026-11-05", "匯款人:王大明", -1000)}}, Profile: Profile{CounterpartyPatterns: []string{`匯款人:(\S+)`}}, Ledger: l, Now: testNow}
	draft, err := s.StartSession(in)
	if err != nil {
		t.Fatal(err)
	}
	draft, err = decide(s, l, "line-001", ResolutionInput{Action: ActionAddTx, NewTx: &NewTx{Kind: rules.KindExpense, SubcategoryID: "lunch", Item: draft.Items[0].Line.Description, Note: "還王大明"}})
	if err != nil {
		t.Fatalf("對象暱稱被當成真實姓名：%v", err)
	}
	changes, err := draft.BuildCommitChanges(l, CommitOptions{Now: testNow, Nicknames: &nicknames})
	if err != nil {
		t.Fatal(err)
	}
	if e := changes[0].(rules.NewTransaction).Entry.(rules.Expense); e.Item != "匯款人:室友" || e.Note != "還室友" {
		t.Errorf("補記 = %q／%q", e.Item, e.Note)
	}
	if _, err := draft.BuildCommitChanges(l, CommitOptions{Now: testNow}); err == nil {
		t.Error("沒有對象暱稱設定時還能提交補記")
	}
	draft.Items[0].Resolution.NewTx.Note = "還王大明"
	if _, err := draft.BuildCommitChanges(l, CommitOptions{Now: testNow, Nicknames: &nicknames}); !errors.Is(err, ErrUnmappedCounterparty) {
		t.Errorf("草稿含有已知姓名時得到 %v", err)
	}
}

func TestNicknamesCannotBeRealNames(t *testing.T) {
	t.Parallel()
	for name, rule := range map[string]NicknameRule{
		"遮罩對應的全名":  {Nickname: "王大明", Patterns: []string{"王○明"}},
		"只露出姓氏的遮罩": {Nickname: "王大明", Patterns: []string{"王○○"}},
		"和比對文字相同":  {Nickname: "陳小華", Patterns: []string{"陳小華"}},
		"夾帶空白的全名":  {Nickname: "王 大 明", Patterns: []string{"王○明"}},
		"其他遮罩符號":   {Nickname: "王×明", Patterns: []string{"0123-456"}},
	} {
		if (NicknameConfig{Counterparties: []NicknameRule{rule}}).Validate() == nil {
			t.Errorf("%s：沒有錯誤", name)
		}
	}
	other := NicknameConfig{Counterparties: []NicknameRule{{Nickname: "陳小華", Patterns: []string{"王○明"}}, {Nickname: "同事", Patterns: []string{"陳○華"}}}}
	if other.Validate() == nil {
		t.Error("別人的真實姓名可以當對象暱稱")
	}
	for _, pattern := range []string{"王○○", "王○明", "王大明"} {
		for _, nickname := range []string{"王大明先生", "室友王大明", "室友 王 大 明 老師"} {
			if (NicknameConfig{Counterparties: []NicknameRule{{Nickname: nickname, Patterns: []string{pattern}}}}).Validate() == nil {
				t.Errorf("比對文字 %q 接受了含有全名的暱稱 %q", pattern, nickname)
			}
		}
	}
	for _, nickname := range []string{"戶名 王大明", "* 小明"} {
		if (NicknameConfig{Counterparties: []NicknameRule{{Nickname: nickname, Patterns: []string{"0123-456"}}}}).Validate() == nil {
			t.Errorf("接受了暱稱 %q", nickname)
		}
	}
}

func TestLongRepeatedNamesAreReplacedInLinearTime(t *testing.T) {
	t.Parallel()
	masker, err := pseudonymizerFor(nicknames, nil)
	if err != nil {
		t.Fatal(err)
	}
	const repeats = 50_000
	began := time.Now()
	got := masker.apply(strings.Repeat("王大明 ", repeats), false)
	if want := strings.Repeat("室友 ", repeats); got.text != want {
		t.Error("沒有換掉全部姓名")
	}
	if took := time.Since(began); took > 10*time.Second {
		t.Errorf("換 %d 個姓名花了 %v", repeats, took)
	}
}

func TestEveryNameAfterALabelMustBeMapped(t *testing.T) {
	t.Parallel()
	masker, err := pseudonymizerFor(nicknames, nil)
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string][]string{
		"匯款人:王大明、李美玲":        {"李美玲"},
		"匯款人:王大明 李美玲":        {"李美玲"},
		"匯款人:王大明,李美玲/張小同":    {"李美玲", "張小同"},
		"匯款人:王大明；(李美玲)":      {"李美玲"},
		"匯款人:王大明 收款人 李美玲":    {"李美玲"},
		"匯款人:王大明 手機轉帳 李美玲":   {"李美玲"},
		"匯款人:室友、陳小華":         nil,
		"匯款人:0012 王大明 手機轉帳":  nil,
		"匯款人:王大明先生 備註:房租":    nil,
		"收款人帳號:0012-3456 轉帳": nil,
		"收款人手續費":             nil,
		"戶名變更":               nil,
		"外幣存款 人民幣 兌換":        nil,
		"付款 人壽保險":            nil,
		"收 款 人：王大明 李美玲":      {"李美玲"},
		"轉給 王大明、李美玲":         {"李美玲"},
		"轉給 室友":              nil,
		"代收自來水費":             nil,
		"代收 自來水費":            nil,
		"往來自行轉帳":             nil,
		"代收自行車租金":            nil,
		"代收自動扣繳":             nil,
		"支付給付款項":             nil,
		"支付 給付款項":            nil,
		"代收自來水費 11月":         nil,
		"代收自來水費 115年11月份":    nil,
		"星巴克・台北店":            nil,
		"全家・便利超商":            nil,
		"轉帳給王•小明":            {"王•小", "王•小明"},
		"收款王•小明":             {"王•小"},
		"轉帳給 王大明":            nil,
		"自動轉帳給李美玲":           {"李美玲"},
		"付給 付小華":             {"付小華"},
		"付給 付小華、李美玲":         {"付小華", "李美玲"},
		"來自 行小華":             {"行小華"},
		"支付給付款項 付小華、李美玲":     {"付小華", "李美玲"},
		"支付給付小華":             {"小華"},
		"代收自來水費 11月 李美玲":     {"李美玲"},
		"代收自動扣繳 付給 付小華":      {"付小華"},
		"代收自行轉入人李美玲":         {"李美玲"},
	} {
		if got := masker.apply(text, false).unmapped; !slices.Equal(got, want) {
			t.Errorf("%q 還沒設定的對象 = %q，要 %q", text, got, want)
		}
	}
}

func TestPreviewsMatchWhatASessionStores(t *testing.T) {
	t.Parallel()
	s, dir := openTestStore(t)
	if err := s.SaveNicknames(nicknames); err != nil {
		t.Fatal(err)
	}
	in := StartInput{Statement: Statement{Lines: []StatementLine{
		{Date: "2026-11-05", Description: "轉給 王○明", AmountMilli: -1000, Note: "還陳小華"},
		{Date: "2026-11-06", Description: "林範例 自行轉入", CounterpartyRaw: "王大明", AmountMilli: 2000},
	}}, Ledger: ledgerOf(1), Now: testNow}
	before := filesUnder(t, dir)
	saved, err := s.Nicknames()
	if err != nil {
		t.Fatal(err)
	}
	lines, err := PreviewStatement(in, saved)
	if err != nil {
		t.Fatal(err)
	}
	text, err := PreviewText(in.Statement.Lines[0].Description, nicknames)
	if err != nil || text != "轉給 室友" {
		t.Errorf("PreviewText() = %q（%v）", text, err)
	}
	for name, preview := range map[string]func() error{
		"文字":  func() error { _, err := PreviewText("轉給 李美玲", nicknames); return err },
		"對帳單": func() error { _, err := PreviewStatement(in, NicknameConfig{}); return err },
	} {
		if err := preview(); !errors.Is(err, ErrUnmappedCounterparty) {
			t.Errorf("預覽%s得到 %v，要 ErrUnmappedCounterparty", name, err)
		}
	}
	if after := filesUnder(t, dir); !maps.Equal(after, before) {
		t.Error("預覽改了檔案")
	}
	stored, err := s.StartSession(in)
	if err != nil {
		t.Fatal(err)
	}
	for i, it := range stored.Items {
		if it.Line != lines[i] {
			t.Errorf("第 %d 筆預覽 = %+v，草稿是 %+v", i+1, lines[i], it.Line)
		}
	}
}
