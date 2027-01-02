package guitest

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

type Rect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"width"`
	H float64 `json:"height"`
}

type Node struct {
	ID     string   `json:"id"`
	Parent string   `json:"parent"`
	Key    any      `json:"key"`
	Role   string   `json:"role"`
	Label  string   `json:"label"`
	Value  string   `json:"value"`
	Bounds Rect     `json:"bounds"`
	States []string `json:"states"`
}

func (n Node) Is(state string) bool { return slices.Contains(n.States, state) }

func KeyString(key any) string {
	switch k := key.(type) {
	case nil:
		return ""
	case string:
		return k
	}
	raw, err := json.Marshal(key)
	if err != nil {
		return fmt.Sprint(key)
	}
	return string(raw)
}

func FindKey(nodes []Node, key string) (Node, bool) {
	i := slices.IndexFunc(nodes, func(n Node) bool { return KeyString(n.Key) == key })
	if key == "" || i < 0 {
		return Node{}, false
	}
	return nodes[i], true
}

func tapTarget(nodes []Node, key string) (Node, error) {
	n, ok := FindKey(nodes, key)
	if !ok {
		return n, errors.New("畫面上沒有")
	}
	if count := DuplicateKeys(nodes)[key]; count > 1 {
		return n, fmt.Errorf("有 %d 個元件用這個 key", count)
	}
	for _, state := range []string{"disabled", "offscreen"} {
		if n.Is(state) {
			return n, fmt.Errorf("元件的狀態是 %s", state)
		}
	}
	if n.Bounds.W <= 0 || n.Bounds.H <= 0 {
		return n, fmt.Errorf("元件的大小是 %v×%v", n.Bounds.W, n.Bounds.H)
	}
	return n, nil
}

func HasKey(nodes []Node, key string) bool {
	_, ok := FindKey(nodes, key)
	return ok
}

func Within(nodes []Node, id string) []Node {
	inside := map[string]bool{id: true}
	var found []Node
	for _, n := range nodes {
		if inside[n.ID] || inside[n.Parent] {
			inside[n.ID] = true
			found = append(found, n)
		}
	}
	return found
}

func HasText(nodes []Node, substr string) bool {
	return slices.ContainsFunc(nodes, func(n Node) bool {
		return strings.Contains(n.Label, substr) || strings.Contains(n.Value, substr)
	})
}

func DuplicateKeys(nodes []Node) map[string]int {
	counts := map[string]int{}
	for _, n := range nodes {
		if key := KeyString(n.Key); key != "" {
			counts[key]++
		}
	}
	for key, n := range counts {
		if n == 1 {
			delete(counts, key)
		}
	}
	return counts
}

func FormatTree(nodes []Node) string {
	var b strings.Builder
	depth := map[string]int{}
	for _, n := range nodes {
		if d, ok := depth[n.Parent]; ok {
			depth[n.ID] = d + 1
		} else {
			depth[n.ID] = 0
		}
		fmt.Fprintf(&b, "%s%s", strings.Repeat("  ", depth[n.ID]), n.Role)
		if key := KeyString(n.Key); key != "" {
			fmt.Fprintf(&b, " key=%s", key)
		}
		if n.Label != "" {
			fmt.Fprintf(&b, " %q", n.Label)
		}
		if n.Value != "" {
			fmt.Fprintf(&b, " value=%q", n.Value)
		}
		if len(n.States) > 0 {
			fmt.Fprintf(&b, " [%s]", strings.Join(n.States, " "))
		}
		b.WriteByte('\n')
	}
	return b.String()
}
