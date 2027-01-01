package reconcile

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	circleMasks      = "○〇◯●◎⊙⚪⚫￮•"
	symbolMasks      = "*＊∗⁎﹡✱×✕✖╳✗✘□■▢▇█▓★☆·‧・"
	letterMasks      = "OＯoｏXＸxｘ"
	middleDots       = "・·‧•"
	timesMasks       = "×✕✖XＸxｘ"
	allMasks         = circleMasks + symbolMasks + letterMasks
	chineseNumerals  = "一二三四五六七八九十百千零"
	compoundSurnames = "歐陽 司馬 上官 諸葛 司徒 張簡 范姜 端木 皇甫 尉遲 公孫 慕容 夏侯 鍾離 長孫 宇文 令狐 東方 獨孤 南宮"
	maxMaskedRunes   = 3
	nameGap          = `[\s\p{Z}\p{Cf}]*`
	selfEntity       = "self"
	nameLabels       = "匯款人 收款人 受款人 付款人 存款人 轉出人 轉入人 戶名稱 戶名 姓名 對象 轉給 匯給 轉至 匯至 付給 轉帳給 匯款給 付款給 轉出給 收自 來自"
)

var (
	nameLabel    = regexp.MustCompile(`(?:` + spacedWords(nameLabels) + `)+`)
	splitWord    = regexp.MustCompile(`^\p{Han}{2}[\s\p{Z}\p{Cf}]+人(?:民幣|壽保|壽險|工費)`)
	compoundWord = regexp.MustCompile(`(?:支付給付(?:款項?|金)?|給付款項|自來水(?:費|公司)?|自動(?:扣繳|扣款|轉帳|繳費|繳款|提款|儲值)|自行(?:轉帳|轉入|轉出|匯款)|自行車(?:租金|費)?|自助(?:加油|洗衣|繳費)|自備款)` +
		`(?:` + nameGap + `[\d０-９]{1,5}(?:年|月份?|期))*`)
	fieldEnd   = regexp.MustCompile(`。|(?:備註|附言|附註|摘要|用途|說明|訊息|留言|事由)` + nameGap + `[:：]`)
	nameSplit  = regexp.MustCompile(`[^\s\p{Z}\p{Cf},，、;；:：/／\\＼|｜&＆+＋()（）\[\]［］【】「」『』〔〕<>＜＞《》〈〉"'“”‘’]+`)
	nameDigits = regexp.MustCompile(`^[\d０-９#＃-]+`)
	bankTerm   = regexp.MustCompile(`(?i)手機|轉帳|匯款|匯入|匯出|轉入|轉出|存入|存款|提款|入帳|扣款|跨行|自行|本行|他行|網路|網銀|銀行|行動|臨櫃|現金|` +
		`手續費|費用|利息|薪資|帳號|帳戶|代號|代碼|編號|號碼|資料|資訊|變更|不符|備註|附言|附註|摘要|用途|說明|訊息|留言|事由|金額|日期|時間|名稱|` +
		`末四碼|後四碼|末五碼|後五碼|先生|小姐|女士|ATM|ACH|APP|TWD|NTD`)
	nameBorder  = regexp.MustCompile(bankTerm.String() + `|[收付還退繳借]?款|給`)
	quantity    = regexp.MustCompile(`^[\d０-９]{1,2}(?:$|[^\d０-９/／:：.-])`)
	bankTermEnd = regexp.MustCompile(`(?:` + bankTerm.String() + `)$`)
)

func spacedWords(words string) string {
	fields := strings.Fields(words)
	for i, word := range fields {
		fields[i] = strings.Join(strings.Split(word, ""), nameGap)
	}
	return strings.Join(fields, "|")
}

func isMask(r rune) bool { return strings.ContainsRune(allMasks, r) }

func isName(r rune) bool { return unicode.Is(unicode.Han, r) && !isMask(r) }

func isSpace(r rune) bool {
	return unicode.IsSpace(r) || unicode.Is(unicode.Z, r) || unicode.Is(unicode.Cf, r)
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func skipSpace(text []rune, at, step int) int {
	for at >= 0 && at < len(text) && isSpace(text[at]) {
		at += step
	}
	return at
}

type span struct{ start, end int }

func spacedTrailingMask(text []rune, before int, mask rune, after int) bool {
	if strings.ContainsRune(timesMasks, mask) && quantity.MatchString(string(text[after:min(len(text), after+3)])) {
		return false
	}
	return !bankTermEnd.MatchString(string(text[max(0, before-3) : before+1]))
}

func joinsLongNames(text []rune, before, after int) bool {
	start, end := before, after+1
	for start > 0 && isName(text[start-1]) {
		start--
	}
	for end < len(text) && isName(text[end]) {
		end++
	}
	left, right := string(text[start:before+1]), string(text[after:end])
	if terms := nameBorder.FindAllStringIndex(left, -1); len(terms) > 0 && terms[len(terms)-1][1] < len(left) {
		left = left[terms[len(terms)-1][1]:]
	}
	if term := nameBorder.FindStringIndex(right); term != nil && term[0] > 0 {
		right = right[:term[0]]
	}
	given := utf8.RuneCountInString(right)
	surname := slices.ContainsFunc(strings.Fields(compoundSurnames), func(s string) bool { return strings.HasSuffix(left, s) })
	return utf8.RuneCountInString(left) >= 2 && given >= 2 && (!surname || given > 2)
}

func maskedNames(text []rune) []span {
	var out []span
	nameAt := func(i int) bool { return i >= 0 && i < len(text) && isName(text[i]) }
	for i := 0; i < len(text); i++ {
		if !isMask(text[i]) {
			continue
		}
		start, count := i, 1
		for next := skipSpace(text, i+1, 1); next < len(text) && isMask(text[next]); next = skipSpace(text, next+1, 1) {
			i, count = next, count+1
		}
		run := string(text[start : i+1])
		before, after := skipSpace(text, start-1, -1), skipSpace(text, i+1, 1)
		nameBefore, nameAfter := nameAt(before), nameAt(after)
		circled := strings.ContainsAny(run, circleMasks)
		if nameBefore && nameAfter && strings.Trim(run, "〇") == "" && strings.ContainsRune(chineseNumerals, text[before]) && strings.ContainsRune(chineseNumerals, text[after]) {
			continue
		}
		if nameBefore && nameAfter && strings.Trim(run, middleDots) == "" && joinsLongNames(text, before, after) {
			continue
		}
		if !nameBefore || !nameAfter {
			closed := i+1 == len(text) || !isWordRune(text[i+1])
			standalone := start == 0 || !isWordRune(text[start-1])
			trailing := nameBefore && (circled || closed && (before == start-1 || count > 1 || spacedTrailingMask(text, before, text[i], after)))
			leading := !nameBefore && nameAfter && (circled || standalone)
			if count > maxMaskedRunes || !trailing && !leading {
				continue
			}
		}
		found := span{start, i + 1}
		if nameBefore {
			found.start = before
			if before > 0 && slices.Contains(strings.Fields(compoundSurnames), string(text[before-1:before+1])) {
				found.start = before - 1
			}
		}
		if nameAfter {
			found.end = after + 1
		}
		out = append(out, found)
	}
	return out
}

type nameRule struct {
	pattern  string
	entity   string
	nickname string
	masked   bool
	rx       *regexp.Regexp
	reveals  *regexp.Regexp
}

type pseudonymizer struct {
	rules     []nameRule
	nicknames []string
	patterns  []*regexp.Regexp
}

func compileName(pattern string) (nameRule, error) {
	runes := []rune(strings.Join(strings.FieldsFunc(pattern, isSpace), ""))
	masks := make([]bool, len(runes))
	visible := 0
	for i, r := range runes {
		masks[i] = isMask(r) && (!strings.ContainsRune(letterMasks, r) || i > 0 && (isName(runes[i-1]) || masks[i-1]))
		if !masks[i] {
			visible++
		}
	}
	if len(runes) < 2 || visible == 0 {
		return nameRule{}, errors.New("對象暱稱的比對文字至少要 2 個字，而且不得全部是遮罩")
	}
	maskClass := "[" + regexp.QuoteMeta(allMasks) + "]"
	guess := "(?:" + maskClass + `|\p{Han})`
	hidden := maskClass
	if visible >= 2 {
		hidden = guess
	}
	var canonical strings.Builder
	parts, guesses := make([]string, len(runes)), make([]string, len(runes))
	rule := nameRule{}
	for i, r := range runes {
		if masks[i] {
			rule.masked = true
			canonical.WriteRune('○')
			parts[i], guesses[i] = hidden, guess
			continue
		}
		canonical.WriteRune(unicode.ToLower(r))
		parts[i] = regexp.QuoteMeta(string(r))
		guesses[i] = parts[i]
	}
	rule.pattern = canonical.String()
	var err error
	if rule.rx, err = regexp.Compile("(?i)" + strings.Join(parts, nameGap)); err != nil {
		return nameRule{}, errors.New("對象暱稱的比對文字無法使用")
	}
	if rule.reveals, err = regexp.Compile("(?i)" + strings.Join(guesses, nameGap)); err != nil {
		return nameRule{}, errors.New("對象暱稱的比對文字無法使用")
	}
	return rule, nil
}

func (r nameRule) identity(matched []rune) textPart {
	token := strings.Map(func(char rune) rune {
		switch {
		case isSpace(char):
			return -1
		case isMask(char):
			return '○'
		}
		return char
	}, normalizedText(string(matched)))
	return textPart{Person: textDigest(r.entity + "\x00" + token)}
}

func (c NicknameConfig) Validate() error {
	_, err := newPseudonymizer(c, nil)
	return err
}

func (r NicknameRule) canonicalPatterns() []string {
	var out []string
	for _, pattern := range r.Patterns {
		if rule, err := compileName(pattern); err == nil {
			out = append(out, rule.pattern)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (r NicknameRule) entity() string {
	if r.ID != "" {
		return r.ID
	}
	sum := sha256.Sum256([]byte(strings.Join(r.canonicalPatterns(), "\x00")))
	return hex.EncodeToString(sum[:])
}

func (c NicknameConfig) withStableIDs(previous NicknameConfig) NicknameConfig {
	c.SelfNames, c.Counterparties = slices.Clone(c.SelfNames), slices.Clone(c.Counterparties)
	taken := map[string]bool{}
	for _, rule := range c.Counterparties {
		taken[strings.ToLower(rule.ID)] = true
	}
	for i := range c.Counterparties {
		rule := &c.Counterparties[i]
		if rule.ID != "" {
			continue
		}
		patterns := rule.canonicalPatterns()
		for _, old := range previous.Counterparties {
			shared := slices.ContainsFunc(old.canonicalPatterns(), func(p string) bool { return slices.Contains(patterns, p) })
			if shared && !taken[strings.ToLower(old.ID)] {
				rule.ID = old.ID
				break
			}
		}
		if rule.ID == "" {
			rule.ID = newID()
		}
		taken[strings.ToLower(rule.ID)] = true
	}
	return c
}

func newPseudonymizer(c NicknameConfig, patterns []*regexp.Regexp) (pseudonymizer, error) {
	p := pseudonymizer{nicknames: []string{SelfNickname}, patterns: patterns}
	owner := map[string]string{}
	add := func(pattern, nickname, entity string) error {
		rule, err := compileName(pattern)
		if err != nil {
			return err
		}
		if had, ok := owner[rule.pattern]; ok && had != entity {
			return errors.New("同一個比對文字不得對應 2 個對象暱稱")
		}
		owner[rule.pattern] = entity
		rule.nickname, rule.entity = nickname, entity
		p.rules = append(p.rules, rule)
		return nil
	}
	for _, name := range c.SelfNames {
		if err := add(name, SelfNickname, selfEntity); err != nil {
			return pseudonymizer{}, err
		}
	}
	ids := map[string]bool{selfEntity: true}
	for _, rule := range c.Counterparties {
		nickname := strings.TrimSpace(rule.Nickname)
		if nickname == "" || nickname == SelfNickname {
			return pseudonymizer{}, fmt.Errorf("對象暱稱不得是空白或「%s」", SelfNickname)
		}
		if len(maskedNames([]rune(nickname))) > 0 || len(labeledNames(indexText(nickname), make([]bool, utf8.RuneCountInString(nickname)))) > 0 {
			return pseudonymizer{}, errors.New("對象暱稱不得含有真實姓名或遮罩姓名")
		}
		if len(rule.Patterns) == 0 {
			return pseudonymizer{}, errors.New("對象暱稱至少要有 1 個比對文字")
		}
		entity := rule.entity()
		if ids[strings.ToLower(entity)] {
			return pseudonymizer{}, errors.New("2 個對象暱稱的識別碼相同（不分大小寫）")
		}
		ids[strings.ToLower(entity)] = true
		for _, pattern := range rule.Patterns {
			if err := add(pattern, nickname, entity); err != nil {
				return pseudonymizer{}, err
			}
		}
		p.nicknames = append(p.nicknames, nickname)
	}
	for _, nickname := range p.nicknames[1:] {
		if slices.ContainsFunc(p.rules, func(r nameRule) bool { return r.reveals.MatchString(nickname) }) {
			return pseudonymizer{}, errors.New("對象暱稱不得含有真實姓名或遮罩姓名")
		}
	}
	slices.SortStableFunc(p.rules, func(a, b nameRule) int {
		if a.masked != b.masked {
			if a.masked {
				return 1
			}
			return -1
		}
		return cmp.Compare(utf8.RuneCountInString(b.pattern), utf8.RuneCountInString(a.pattern))
	})
	return p, nil
}

type indexedText struct {
	text   string
	runes  []rune
	runeAt []int
}

func indexText(text string) indexedText {
	t := indexedText{text: text, runes: make([]rune, 0, len(text)), runeAt: make([]int, len(text)+1)}
	for at, r := range text {
		t.runeAt[at] = len(t.runes)
		t.runes = append(t.runes, r)
	}
	t.runeAt[len(text)] = len(t.runes)
	return t
}

func (t indexedText) span(start, end int) span { return span{t.runeAt[start], t.runeAt[end]} }

type replacement struct {
	span
	rule nameRule
}

func (p pseudonymizer) replacements(t indexedText) ([]replacement, []bool) {
	var out []replacement
	taken := make([]bool, len(t.runes))
	for _, rule := range p.rules {
		for _, m := range rule.rx.FindAllStringIndex(t.text, -1) {
			at := t.span(m[0], m[1])
			if slices.Contains(taken[at.start:at.end], true) {
				continue
			}
			mark(taken, at)
			out = append(out, replacement{at, rule})
		}
	}
	slices.SortFunc(out, func(a, b replacement) int { return cmp.Compare(a.start, b.start) })
	return out, taken
}

func mark(taken []bool, at span) {
	for i := at.start; i < at.end; i++ {
		taken[i] = true
	}
}

func (t indexedText) covered(at span, taken []bool, matters func(rune) bool) bool {
	for i := at.start; i < at.end; i++ {
		if matters(t.runes[i]) && !taken[i] {
			return false
		}
	}
	return true
}

func (p pseudonymizer) withNicknames(t indexedText, taken []bool) []bool {
	out := slices.Clone(taken)
	for _, nickname := range p.nicknames {
		for from := 0; ; {
			at := strings.Index(t.text[from:], nickname)
			if at < 0 {
				break
			}
			start := from + at
			from = start + len(nickname)
			mark(out, t.span(start, from))
		}
	}
	return out
}

func capturedNames(rx *regexp.Regexp, text string) [][2]int {
	var out [][2]int
	for _, m := range rx.FindAllStringSubmatchIndex(text, -1) {
		participated := false
		for group := 2; group < len(m); group += 2 {
			participated = participated || m[group] >= 0
			if m[group] >= 0 && m[group] < m[group+1] {
				out = append(out, [2]int{m[group], m[group+1]})
			}
		}
		if !participated {
			out = append(out, [2]int{m[0], m[1]})
		}
	}
	return out
}

func labeledNames(t indexedText, known []bool) []span {
	var out []span
	labels := slices.DeleteFunc(nameLabel.FindAllStringIndex(t.text, -1), func(label []int) bool {
		return splitWord.MatchString(t.text[label[0]:])
	})
	compounds := compoundWord.FindAllStringIndex(t.text, -1)
	for i, label := range labels {
		from, end := label[1], len(t.text)
		for _, word := range compounds {
			if word[0] < label[1] && label[0] < word[1] {
				from = max(from, word[1])
			}
		}
		if i+1 < len(labels) {
			end = max(from, labels[i+1][0])
		}
		if stop := fieldEnd.FindStringIndex(t.text[from:end]); stop != nil {
			end = from + stop[0]
		}
		for _, m := range nameSplit.FindAllStringIndex(t.text[from:end], -1) {
			start, stop := from+m[0], from+m[1]
			start += len(nameDigits.FindString(t.text[start:stop]))
			at := t.span(start, stop)
			unknown := slices.Clone(t.runes[at.start:at.end])
			for j := range unknown {
				if known[at.start+j] {
					unknown[j] = ' '
				}
			}
			if strings.IndexFunc(bankTerm.ReplaceAllString(string(unknown), " "), unicode.IsLetter) >= 0 {
				out = append(out, at)
			}
		}
	}
	return out
}

type pseudonymized struct {
	text      string
	parts     []textPart
	nicknames []string
	unmapped  []string
}

func (p pseudonymizer) apply(text string, wholeIsName bool) pseudonymized {
	t := indexText(text)
	done, taken := p.replacements(t)
	var out pseudonymized
	flag := func(at span) {
		out.unmapped = append(out.unmapped, strings.TrimSpace(string(t.runes[at.start:at.end])))
	}
	whole := span{0, len(t.runes)}
	if wholeIsName && strings.TrimSpace(text) != "" && (len(done) == 0 || !t.covered(whole, taken, unicode.IsLetter)) {
		flag(whole)
	} else {
		for _, at := range maskedNames(t.runes) {
			if !t.covered(at, taken, isMask) {
				flag(at)
			}
		}
	}
	named := p.withNicknames(t, taken)
	for _, at := range labeledNames(t, named) {
		flag(at)
	}
	for _, rx := range p.patterns {
		for _, m := range capturedNames(rx, text) {
			if at := t.span(m[0], m[1]); !t.covered(at, named, unicode.IsLetter) {
				flag(at)
			}
		}
	}
	var clean strings.Builder
	keep := func(text string) {
		clean.WriteString(text)
		if text = normalizedText(text); text != "" {
			out.parts = append(out.parts, textPart{Text: text})
		}
	}
	next := 0
	for _, r := range done {
		keep(string(t.runes[next:r.start]))
		clean.WriteString(r.rule.nickname)
		out.parts = append(out.parts, r.rule.identity(t.runes[r.start:r.end]))
		next = r.end
		if !slices.Contains(out.nicknames, r.rule.nickname) {
			out.nicknames = append(out.nicknames, r.rule.nickname)
		}
	}
	keep(string(t.runes[next:]))
	out.text = clean.String()
	return out
}

func (p pseudonymizer) checkClean(texts ...string) error {
	var unmapped []string
	for _, text := range texts {
		got := p.apply(text, false)
		unmapped = append(unmapped, got.unmapped...)
		if got.text != text && len(got.unmapped) == 0 {
			unmapped = append(unmapped, text)
		}
	}
	return unmappedError(unmapped)
}

func PreviewText(text string, names NicknameConfig) (string, error) {
	masker, err := newPseudonymizer(names, nil)
	if err != nil {
		return "", err
	}
	got := masker.apply(text, false)
	if err := unmappedError(got.unmapped); err != nil {
		return "", err
	}
	return got.text, nil
}

func PreviewStatement(in StartInput, names NicknameConfig) ([]SanitizedLine, error) {
	statement, err := in.sanitized(names)
	if err != nil {
		return nil, err
	}
	return fingerprints(statement.AccountID, statement.lines)
}

func unmappedError(names []string) error {
	if len(names) == 0 {
		return nil
	}
	seen := map[string]bool{}
	names = slices.DeleteFunc(slices.Clone(names), func(name string) bool {
		had := seen[name]
		seen[name] = true
		return had
	})
	return &UnmappedCounterpartyError{Names: names}
}

type sanitizedLine struct {
	SanitizedLine
	texts      [3][]textPart
	externalID string
}

func sanitize(lines []StatementLine, masker pseudonymizer) ([]sanitizedLine, error) {
	var unmapped []string
	out := make([]sanitizedLine, len(lines))
	for i, line := range lines {
		description, note := masker.apply(line.Description, false), masker.apply(line.Note, false)
		counterparty := masker.apply(line.CounterpartyRaw, true)
		unmapped = append(unmapped, slices.Concat(counterparty.unmapped, description.unmapped, note.unmapped)...)
		nicknames := counterparty.nicknames
		if len(nicknames) == 0 {
			nicknames = slices.Concat(description.nicknames, note.nicknames)
			slices.Sort(nicknames)
			nicknames = slices.Compact(nicknames)
		}
		out[i] = sanitizedLine{
			SanitizedLine: SanitizedLine{
				Date: line.Date, Description: description.text, CounterpartyNickname: strings.Join(nicknames, "、"),
				AmountMilli: line.AmountMilli, Currency: line.Currency, BalanceAfterMilli: line.BalanceAfterMilli, Note: note.text,
				OrigCurrency: line.OrigCurrency, OrigAmountMilli: line.OrigAmountMilli,
			},
			texts: [3][]textPart{description.parts, counterparty.parts, note.parts}, externalID: strings.TrimSpace(line.ExternalID),
		}
	}
	return out, unmappedError(unmapped)
}
