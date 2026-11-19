package seed

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
)

// Defaults 是新帳本的預設主類別、子類別和標籤：api/migrations/0005_default_categories.sql 寫入的列。
// 種子資料的送出要把它們放進記憶體帳本的設定，規則套件才認得交易用到的子類別。
type Defaults struct {
	Categories    []rules.Category
	Subcategories []rules.Subcategory
	Tags          []rules.Tag
}

// ParseDefaults 從 0005 migration 的 SQL 讀出預設值，不在 Go 另外抄一份：migration 改了，種子資料跟著改。
// 只認得那個檔案的寫法：每列一組 VALUES 的括號，字串用單引號，沒有逗號和跳脫的引號。
func ParseDefaults(sql string) (Defaults, error) {
	var d Defaults
	table := ""
	for line := range strings.Lines(sql) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "--") {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "INSERT INTO "); ok {
			table, _, _ = strings.Cut(rest, " ")
			// 單行的 INSERT（標籤）：VALUES 後面就是那一列。
			_, line, _ = strings.Cut(line, " VALUES ")
		}
		start, end := strings.Index(line, "("), strings.LastIndex(line, ")")
		if start < 0 || end < start || !strings.Contains(line, "'") {
			continue
		}
		values := strings.Split(line[start+1:end], ",")
		for i, v := range values {
			values[i] = strings.Trim(strings.TrimSpace(v), "'")
		}
		if err := d.add(table, values); err != nil {
			return Defaults{}, fmt.Errorf("讀不懂 %q：%w", line, err)
		}
	}
	kinds := map[string]rules.Kind{}
	for _, c := range d.Categories {
		kinds[c.ID] = c.Kind
	}
	for i, s := range d.Subcategories {
		kind, ok := kinds[s.CategoryID]
		if !ok {
			return Defaults{}, fmt.Errorf("子類別 %s 的主類別 %s 不在預設值中", s.ID, s.CategoryID)
		}
		d.Subcategories[i].Kind = kind
	}
	return d, nil
}

func (d *Defaults) add(table string, v []string) error {
	switch table {
	case "categories":
		// (id, kind, name, icon, color, sort_order)
		if len(v) != 6 {
			return fmt.Errorf("主類別要 6 個值，收到 %d 個", len(v))
		}
		order, err := strconv.Atoi(v[5])
		d.Categories = append(d.Categories, rules.Category{ID: v[0], Kind: rules.Kind(v[1]), Name: v[2], Icon: v[3], Color: v[4], SortOrder: order})
		return err
	case "subcategories":
		// (id, category_id, name, icon, color, sort_order, is_system)
		if len(v) != 7 {
			return fmt.Errorf("子類別要 7 個值，收到 %d 個", len(v))
		}
		order, err := strconv.Atoi(v[5])
		d.Subcategories = append(d.Subcategories, rules.Subcategory{
			ID: v[0], CategoryID: v[1], Name: v[2], Icon: v[3], Color: v[4], SortOrder: order, IsSystem: v[6] == "1",
		})
		return err
	case "tags":
		// (id, name, sort_order)
		if len(v) != 3 {
			return fmt.Errorf("標籤要 3 個值，收到 %d 個", len(v))
		}
		order, err := strconv.Atoi(v[2])
		d.Tags = append(d.Tags, rules.Tag{ID: v[0], Name: v[1], SortOrder: order})
		return err
	}
	return fmt.Errorf("不認得的資料表 %q", table)
}
