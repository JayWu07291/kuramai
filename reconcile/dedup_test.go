package reconcile

import (
	"errors"
	"slices"
	"testing"
)

func startStatement(s *Store, l LedgerState, lines ...StatementLine) (Session, error) {
	return s.StartSession(StartInput{Statement: Statement{Lines: lines}, Ledger: l, Now: testNow})
}

func TestDifferentCounterpartiesAreNotTheSameLine(t *testing.T) {
	t.Parallel()
	s, dir := openTestStore(t)
	if err := s.SaveNicknames(nicknames); err != nil {
		t.Fatal(err)
	}
	l := ledgerOf(1)
	base := line("2026-11-05", "轉帳 王○明", -1000)
	ignoreAll(t, s, l, start(t, s, l, base))

	other, viaField, noted, foreign, balanced := base, base, base, base, base
	other.Description = "轉帳 陳○華"
	viaField.Description, viaField.CounterpartyRaw = "轉帳", "陳○華"
	noted.Note = "房租"
	foreign.OrigCurrency, foreign.OrigAmountMilli = "JPY", ptr(int64(-5000))
	balanced.BalanceAfterMilli = ptr(int64(9000))
	got := start(t, s, l, base, other, viaField, noted, foreign, balanced)
	if got.AlreadyCommitted != 1 || len(got.Items) != 5 {
		t.Errorf("跳過 %d 筆、留下 %d 筆，要 1 筆和 5 筆", got.AlreadyCommitted, len(got.Items))
	}
	checkNoRealNames(t, dir)
}

func TestCounterpartyIdentitySurvivesRenamesAndNewPatterns(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	if err := s.SaveNicknames(nicknames); err != nil {
		t.Fatal(err)
	}
	before, err := s.Nicknames()
	if err != nil {
		t.Fatal(err)
	}
	l := ledgerOf(1)
	ignoreAll(t, s, l, start(t, s, l, line("2026-11-05", "轉帳 陳小華", -1000)))
	renamed := NicknameConfig{SelfNames: nicknames.SelfNames, Counterparties: []NicknameRule{
		{Nickname: "舊同事", Patterns: []string{"陳小華", "陳＊華", "陳 小花"}}, {Nickname: "室友", Patterns: []string{"王*明"}},
	}}
	if err := s.SaveNicknames(renamed); err != nil {
		t.Fatal(err)
	}
	after, err := s.Nicknames()
	if err != nil {
		t.Fatal(err)
	}
	if after.Counterparties[0].ID != before.Counterparties[1].ID || after.Counterparties[1].ID != before.Counterparties[0].ID || after.Counterparties[0].ID == "" {
		t.Errorf("改暱稱後識別碼 = %+v，原本 %+v", after.Counterparties, before.Counterparties)
	}
	if got := start(t, s, l, line("2026-11-05", "轉帳 陳小華", -1000)); got.AlreadyCommitted != 1 || len(got.Items) != 0 {
		t.Errorf("改暱稱後又留下 %+v", got.Items)
	}
}

func TestExternalIDsIdentifyOneLine(t *testing.T) {
	t.Parallel()
	s, dir := openTestStore(t)
	numbered := line("2026-11-05", "超市", -1000)
	numbered.ExternalID = "R1"
	conflicting, moved, reworded := numbered, numbered, numbered
	conflicting.AmountMilli = -2000
	moved.Date = "2026-11-06"
	reworded.Description = "全聯"
	l := ledgerOf(1, spend("a", "2026-11-05", 1000))

	for name, twin := range map[string]StatementLine{"金額": conflicting, "日期": moved, "摘要": reworded} {
		if _, err := startStatement(s, l, numbered, twin); !errors.Is(err, ErrExternalIDConflict) {
			t.Errorf("檔案內%s不同得到 %v，要 ErrExternalIDConflict", name, err)
		}
	}
	first := start(t, s, l, numbered, numbered)
	if len(first.Items) != 1 || first.Items[0].Status != StatusMatchedAuto {
		t.Fatalf("重複列沒有合併：%+v", first.Items)
	}
	ignoreAll(t, s, l, first)
	before := filesUnder(t, dir)
	for name, again := range map[string]StatementLine{"金額": conflicting, "日期": moved} {
		if _, err := startStatement(s, l, again); !errors.Is(err, ErrExternalIDConflict) {
			t.Errorf("和歷史的%s不同得到 %v，要 ErrExternalIDConflict", name, err)
		}
	}
	if after := filesUnder(t, dir); len(after) != len(before) {
		t.Error("衝突的對帳單留下草稿")
	}
	for name, lines := range map[string][]StatementLine{"相同的列": {numbered, numbered}, "改寫摘要": {reworded}} {
		again := start(t, s, l, lines...)
		if again.AlreadyCommitted != 1 || len(again.Items) != 0 {
			t.Errorf("重新匯入%s留下 %+v", name, again.Items)
		}
		if err := s.AbortSession(bank.ID); err != nil {
			t.Fatal(err)
		}
	}
}

func TestExternalIDsAreScopedToTheAccount(t *testing.T) {
	t.Parallel()
	one := sanitizedLine{SanitizedLine: SanitizedLine{Date: "2026-11-05"}, externalID: "R1"}
	a, errA := fingerprints("bank", []sanitizedLine{one})
	b, errB := fingerprints("yen", []sanitizedLine{one})
	if err := errors.Join(errA, errB); err != nil {
		t.Fatal(err)
	}
	if a[0].Fingerprint == b[0].Fingerprint {
		t.Error("2 個付款帳戶的同一個外部序號指紋相同")
	}
}

func TestNicknameIDsAreUniqueIgnoringCase(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	for _, ids := range [][2]string{{"X", "x"}, {"self-2", "SELF-2"}, {"SELF", "y"}} {
		c := NicknameConfig{Counterparties: []NicknameRule{
			{ID: ids[0], Nickname: "室友", Patterns: []string{"王○明"}}, {ID: ids[1], Nickname: "同事甲", Patterns: []string{"陳○華"}},
		}}
		if err := s.SaveNicknames(c); err == nil {
			t.Errorf("接受了識別碼 %q", ids)
		}
	}
	if err := s.SaveNicknames(NicknameConfig{Counterparties: []NicknameRule{{ID: "X", Nickname: "室友", Patterns: []string{"王○明"}}}}); err != nil {
		t.Fatal(err)
	}
	taken := NicknameConfig{Counterparties: []NicknameRule{{ID: "x", Nickname: "同事甲", Patterns: []string{"陳○華"}}, {Nickname: "室友", Patterns: []string{"王○明"}}}}
	if err := s.SaveNicknames(taken); err != nil {
		t.Errorf("自動沿用的識別碼和指定的只差大小寫：%v", err)
	}
}

func TestEntityIDsStayApartFromText(t *testing.T) {
	t.Parallel()
	person := func(entity, matched string) textPart { return nameRule{entity: entity}.identity([]rune(matched)) }
	seen := map[string]int{}
	for i, parts := range [][]textPart{
		{{Text: "轉帳"}, person("X", "王○明")}, {{Text: "轉帳"}, person("x", "王○明")}, {{Text: "轉帳"}, {Text: "x"}}, {{Text: "轉帳 x"}},
		{{Text: "轉帳\x00x\x00"}}, {{Text: "轉帳"}, person("x", "王大明")}, {{Text: "轉帳"}, {Text: person("x", "王大明").Person}},
	} {
		content := sanitizedLine{texts: [3][]textPart{parts}}.content()
		if had, ok := seen[content]; ok {
			t.Errorf("第 %d 組和第 %d 組的內容相同", i, had)
		}
		seen[content] = i
	}
}

func TestNamesGuessedFromOneMaskAreNotMergedAsOnePerson(t *testing.T) {
	t.Parallel()
	s, dir := openTestStore(t)
	if err := s.SaveNicknames(NicknameConfig{Counterparties: []NicknameRule{{Nickname: "室友", Patterns: []string{"王○明"}}}}); err != nil {
		t.Fatal(err)
	}
	l := ledgerOf(1)
	first := line("2026-11-05", "轉帳 王大明", -1000)
	ignoreAll(t, s, l, start(t, s, l, first))
	got := start(t, s, l, line("2026-11-05", "轉帳 王小明", -1000))
	if got.AlreadyCommitted != 0 || !slices.Equal(statuses(got), []ItemStatus{StatusPending}) {
		t.Errorf("另一個人的明細跳過 %d 筆，留下 %v，要 1 筆待確認", got.AlreadyCommitted, statuses(got))
	}
	if err := s.AbortSession(bank.ID); err != nil {
		t.Fatal(err)
	}
	if again := start(t, s, l, first); again.AlreadyCommitted != 1 {
		t.Errorf("同一個人的明細跳過 %d 筆，要 1 筆", again.AlreadyCommitted)
	}
	checkNoRealNames(t, dir)
}

func TestExternalIDsConflictWhenTheOriginalCurrencyDiffersAcrossFiles(t *testing.T) {
	t.Parallel()
	s, _ := openTestStore(t)
	l := ledgerOf(1)
	yenLine := line("2026-11-05", "JR EAST", -95000)
	yenLine.ExternalID, yenLine.OrigCurrency, yenLine.OrigAmountMilli = "R1", "JPY", ptr(int64(-500000))
	ignoreAll(t, s, l, start(t, s, l, yenLine))
	history, err := s.History(bank.ID)
	if err != nil {
		t.Fatal(err)
	}
	if e := history.Entries[0]; e.OrigCurrency != "JPY" || e.OrigAmountMilli == nil || *e.OrigAmountMilli != -500000 {
		t.Errorf("歷史 = %+v，要記住原幣", e)
	}
	dollars, amount := yenLine, yenLine
	dollars.OrigCurrency, dollars.OrigAmountMilli = "USD", ptr(int64(-3000))
	amount.OrigAmountMilli = ptr(int64(-600000))
	for name, again := range map[string]StatementLine{"原幣幣別": dollars, "原幣金額": amount} {
		if got, err := startStatement(s, l, again); !errors.Is(err, ErrExternalIDConflict) {
			t.Errorf("%s不同得到 %+v（%v），要 ErrExternalIDConflict", name, got, err)
		}
	}
	plain, unsigned := yenLine, yenLine
	plain.OrigCurrency, plain.OrigAmountMilli = "", nil
	unsigned.OrigAmountMilli = ptr(int64(500000))
	for name, again := range map[string]StatementLine{"沒有原幣": plain, "原幣沒有正負號": unsigned} {
		if got := start(t, s, l, again); got.AlreadyCommitted != 1 {
			t.Errorf("%s：跳過 %d 筆，要 1 筆", name, got.AlreadyCommitted)
		}
		if err := s.AbortSession(bank.ID); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAddingAnExactPatternDoesNotReopenCommittedLines(t *testing.T) {
	t.Parallel()
	s, dir := openTestStore(t)
	if err := s.SaveNicknames(NicknameConfig{Counterparties: []NicknameRule{{Nickname: "室友", Patterns: []string{"王○明"}}}}); err != nil {
		t.Fatal(err)
	}
	paid := line("2026-11-05", "轉帳 王大明", -90000)
	first := start(t, s, ledgerOf(1, spend("a", "2026-11-05", 90000)), paid)
	if !slices.Equal(statuses(first), []ItemStatus{StatusMatchedAuto}) {
		t.Fatalf("狀態 = %v，要自動配對", statuses(first))
	}
	if err := commit(s); err != nil {
		t.Fatal(err)
	}
	twice := ledgerOf(2, spend("a", "2026-11-05", 90000), spend("b", "2026-11-05", 90000))
	for name, rule := range map[string]NicknameRule{
		"新增全名":    {Nickname: "室友", Patterns: []string{"王○明", "王大明"}},
		"新增全名並改名": {Nickname: "阿明", Patterns: []string{"王○明", "王大明"}},
		"只改名":     {Nickname: "老王", Patterns: []string{"王○明"}},
	} {
		if err := s.SaveNicknames(NicknameConfig{Counterparties: []NicknameRule{rule}}); err != nil {
			t.Fatal(err)
		}
		if got := start(t, s, twice, paid); got.AlreadyCommitted != 1 || len(got.Items) != 0 {
			t.Errorf("%s：跳過 %d 筆，又留下 %+v", name, got.AlreadyCommitted, got.Items)
		}
		if err := s.AbortSession(bank.ID); err != nil {
			t.Fatal(err)
		}
		other := line("2026-11-05", "轉帳 王小明", -90000)
		if got := start(t, s, twice, other); got.AlreadyCommitted != 0 || len(got.Items) != 1 {
			t.Errorf("%s：另一個人的明細跳過 %d 筆", name, got.AlreadyCommitted)
		}
		if err := s.AbortSession(bank.ID); err != nil {
			t.Fatal(err)
		}
	}
	checkNoRealNames(t, dir)
}
