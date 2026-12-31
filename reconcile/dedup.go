package reconcile

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

var reDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

type HistoryEntry struct {
	Fingerprint     string     `json:"fingerprint"`
	Date            string     `json:"date"`
	AmountMilli     int64      `json:"amount_milli"`
	OrigCurrency    string     `json:"orig_currency,omitempty"`
	OrigAmountMilli *int64     `json:"orig_amount_milli,omitempty"`
	Status          ItemStatus `json:"status"`
	TxID            string     `json:"tx_id,omitempty"`
	CommittedAt     time.Time  `json:"committed_at"`
}

type History struct {
	SchemaVersion int            `json:"schema_version"`
	Env           Env            `json:"env"`
	AccountID     string         `json:"account_id"`
	Entries       []HistoryEntry `json:"entries"`
}

func (h History) committed() map[string]bool {
	out := map[string]bool{}
	for _, e := range h.Entries {
		out[e.Fingerprint] = true
	}
	return out
}

func (h History) reconciledTxIDs() map[string]bool {
	out := map[string]bool{}
	for _, e := range h.Entries {
		if e.TxID != "" {
			out[e.TxID] = true
		}
	}
	return out
}

func normalizedText(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(halfWidth(s)), " "))
}

func digestOf(parts ...any) string {
	raw, _ := json.Marshal(parts)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func textDigest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

type textPart struct {
	Text   string
	Person string
}

func (l sanitizedLine) content() string {
	return digestOf(l.Date, l.AmountMilli, l.texts, l.Currency, l.OrigCurrency, l.OrigAmountMilli, l.BalanceAfterMilli)
}

func (e HistoryEntry) contradicts(line SanitizedLine) bool {
	if e.Date != line.Date || e.AmountMilli != line.AmountMilli {
		return true
	}
	if e.OrigCurrency != "" && line.OrigCurrency != "" && e.OrigCurrency != line.OrigCurrency {
		return true
	}
	return e.OrigAmountMilli != nil && line.OrigAmountMilli != nil && abs(*e.OrigAmountMilli) != abs(*line.OrigAmountMilli)
}

func fingerprints(accountID string, lines []sanitizedLine) ([]SanitizedLine, error) {
	type source struct {
		number  int
		content string
	}
	numbered, repeated := map[string]source{}, map[string]int{}
	out := make([]SanitizedLine, 0, len(lines))
	for i, line := range lines {
		content := line.content()
		if line.externalID == "" {
			line.Fingerprint = digestOf("content", accountID, content, repeated[content])
			repeated[content]++
			out = append(out, line.SanitizedLine)
			continue
		}
		first, seen := numbered[line.externalID]
		if seen && first.content != content {
			return nil, fmt.Errorf("%w：第 %d 筆和第 %d 筆。外部序號會重複使用時，設定檔不要對映 external_id", ErrExternalIDConflict, first.number, i+1)
		}
		if seen {
			continue
		}
		numbered[line.externalID] = source{i + 1, content}
		line.Fingerprint = digestOf("external", accountID, line.externalID)
		out = append(out, line.SanitizedLine)
	}
	return out, nil
}

func withoutCommitted(lines []SanitizedLine, h History) ([]SanitizedLine, error) {
	committed := map[string]HistoryEntry{}
	for _, e := range h.Entries {
		committed[e.Fingerprint] = e
	}
	var fresh []SanitizedLine
	for _, line := range lines {
		had, ok := committed[line.Fingerprint]
		if !ok {
			fresh = append(fresh, line)
			continue
		}
		if had.contradicts(line) {
			return nil, fmt.Errorf("%w：%s 的明細和 %s 對過帳的明細日期、金額或原幣不同", ErrExternalIDConflict, line.Date, had.Date)
		}
	}
	return fresh, nil
}

func (h History) validate() error {
	seen := map[string]bool{}
	for i, e := range h.Entries {
		if !reDigest.MatchString(e.Fingerprint) || seen[e.Fingerprint] || !validDate(e.Date) || !slices.Contains([]ItemStatus{StatusMatchedAuto, StatusResolved, StatusIgnored}, e.Status) || (e.TxID == "") != (e.Status == StatusIgnored) ||
			(e.OrigCurrency == "") != (e.OrigAmountMilli == nil) || e.OrigCurrency != "" && !validCurrency(e.OrigCurrency) {
			return fmt.Errorf("對帳歷史第 %d 筆的內容無效", i+1)
		}
		seen[e.Fingerprint] = true
	}
	return nil
}
