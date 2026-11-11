package rules

import (
	"bytes"
	"encoding/json"
	"sort"
)

// AuditRow 是 audit_log 表的一列（稽核紀錄的變更列）：一個欄位從什麼值改成什麼值。
// OldValue 和 NewValue 是 JSON 字串。沒有舊值時 OldValue 是 nil（新增的每個欄位、刪除的 deletedAt）；
// 修改時只有一邊有的欄位，另一邊是 JSON 的 "null"。Worker 只新增，不修改也不刪除。
type AuditRow struct {
	TxID      string  `json:"tx_id"`
	Field     string  `json:"field"`
	OldValue  *string `json:"old_value"`
	NewValue  *string `json:"new_value"`
	Reason    string  `json:"reason"`
	Actor     string  `json:"actor"`
	CreatedAt string  `json:"created_at"`
}

// 稽核紀錄的原因。
const (
	reasonNew    = "新增"
	reasonEdit   = "修改"
	reasonDelete = "刪除"
)

// snapshot 是稽核紀錄的快照：使用者看得到、可以修改的欄位。
// 只有部分交易有值的欄位（例如外幣交易的 homeAmount），沒有值時不放進快照：
// 新增台幣交易時才不會多出一列 null 的變更。
type snapshot map[string]any

// audit 是一次寫入的稽核紀錄共用的原因、裝置和時間。
type audit struct{ reason, actor, at string }

// auditChanges 比較 before 和 after，值不同的欄位各一列，依欄位名排序。新增時 before 是 nil。
// 只有一邊有的欄位，另一邊當作 null。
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

// jsonOf 把快照的值編成 JSON。不跳脫 HTML 字元，中文和 & 照原樣存。
func jsonOf(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		// 快照的值只有字串、整數、nil 和它們的指標，不會編碼失敗。
		panic(err)
	}
	return string(bytes.TrimRight(buf.Bytes(), "\n"))
}
