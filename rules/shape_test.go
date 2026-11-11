package rules_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// readExample 讀 api-examples/ 的 JSON 範例。範例是 Go 和 Worker 共用的送出形狀。
func readExample(t *testing.T, name string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "api-examples", name))
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("%s 不是合法的 JSON：%v", name, err)
	}
	return v
}

// asJSON 把值轉成 JSON 再讀回，得到和範例一樣的 map、slice 和基本型別。
func asJSON(t *testing.T, v any) map[string]any {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// shapeDiff 比對 got 和 want 的形狀：物件的鍵相同、每個值的 JSON 型別相同（null 只對 null）。
// 陣列中 got 的每個元素要符合 want 中某一個元素的形狀（例如記在子類別和記在付款帳戶的分錄），
// 都不符合時回報最接近的那個的不同處。回傳所有不同處，形狀相同時是空的。
func shapeDiff(path string, got, want any) []string {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s：要物件，收到 %s", path, kind(got))}
		}
		var diffs []string
		for _, k := range sortedKeys(w) {
			gv, ok := g[k]
			if !ok {
				diffs = append(diffs, fmt.Sprintf("%s.%s：缺少", path, k))
				continue
			}
			diffs = append(diffs, shapeDiff(path+"."+k, gv, w[k])...)
		}
		for _, k := range sortedKeys(g) {
			if _, ok := w[k]; !ok {
				diffs = append(diffs, fmt.Sprintf("%s.%s：範例沒有這個鍵", path, k))
			}
		}
		return diffs
	case []any:
		g, ok := got.([]any)
		if !ok {
			return []string{fmt.Sprintf("%s：要陣列，收到 %s", path, kind(got))}
		}
		if len(w) == 0 {
			return nil
		}
		var diffs []string
		for i, gv := range g {
			p := fmt.Sprintf("%s[%d]", path, i)
			closest := shapeDiff(p, gv, w[0])
			for _, wv := range w[1:] {
				if len(closest) == 0 {
					break
				}
				if d := shapeDiff(p, gv, wv); len(d) < len(closest) {
					closest = d
				}
			}
			diffs = append(diffs, closest...)
		}
		return diffs
	default:
		if kind(got) != kind(want) {
			return []string{fmt.Sprintf("%s：要 %s，收到 %s", path, kind(want), kind(got))}
		}
		return nil
	}
}

func kind(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case float64:
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return fmt.Sprintf("%T", v)
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func assertShape(t *testing.T, got, want any) {
	t.Helper()
	if diffs := shapeDiff("$", got, want); len(diffs) > 0 {
		t.Errorf("形狀和範例不同：\n%s", strings.Join(diffs, "\n"))
	}
}
