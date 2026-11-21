package rules

import (
	"bytes"
	"encoding/json"
	"sort"
)

type AuditRow struct {
	TxID      string  `json:"tx_id"`
	Field     string  `json:"field"`
	OldValue  *string `json:"old_value"`
	NewValue  *string `json:"new_value"`
	Reason    string  `json:"reason"`
	Actor     string  `json:"actor"`
	CreatedAt string  `json:"created_at"`
}

const (
	reasonNew    = "新增"
	reasonEdit   = "修改"
	reasonDelete = "刪除"
)

type snapshot map[string]any

type audit struct{ reason, actor, at string }

func auditChanges(txID string, before, after snapshot, a audit) []AuditRow {
	fields := map[string]bool{}
	for f := range before {
		fields[f] = true
	}
	for f := range after {
		fields[f] = true
	}
	names := make([]string, 0, len(fields))
	for f := range fields {
		names = append(names, f)
	}
	sort.Strings(names)
	var rows []AuditRow
	for _, f := range names {
		newValue := jsonOf(after[f])
		var oldValue *string
		if before != nil {
			v := jsonOf(before[f])
			if v == newValue {
				continue
			}
			oldValue = &v
		}
		rows = append(rows, a.row(txID, f, oldValue, &newValue))
	}
	return rows
}

func (a audit) row(txID, field string, oldValue, newValue *string) AuditRow {
	return AuditRow{TxID: txID, Field: field, OldValue: oldValue, NewValue: newValue, Reason: a.reason, Actor: a.actor, CreatedAt: a.at}
}

func jsonOf(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
	return string(bytes.TrimRight(buf.Bytes(), "\n"))
}
