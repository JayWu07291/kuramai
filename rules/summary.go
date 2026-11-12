package rules

import (
	"fmt"
	"sort"
)

// MonthlySummaryRow 是 monthly_summary 表的一格：月份 × 付款帳戶或子類別。
// PaymentAccountID 和 SubcategoryID 剛好一個有值，和分錄相同。
// Amount 是這格的新值：該月（依交易日）記在這個帳戶或子類別上、沒有刪除的交易的全部分錄的總和。
// Worker 直接覆寫，不加減（ADR-0008）。
type MonthlySummaryRow struct {
	Month            string  `json:"month"`
	PaymentAccountID *string `json:"payment_account_id"`
	SubcategoryID    *string `json:"subcategory_id"`
	Amount           int64   `json:"amount"`
}

// summaryCell 是月彙總一格的位置。account 和 subcategory 剛好一個不是空字串。
type summaryCell struct{ month, account, subcategory string }

// monthOf 是交易日（YYYY-MM-DD）所在的月份（YYYY-MM）。
// 不到 7 個字元的交易日原樣回傳，不 panic：那個月份不會在 History 中，AssembleCommit 回傳缺少月份的錯誤。
func monthOf(date string) string {
	if len(date) < 7 {
		return date
	}
	return date[:7]
}

// cellOf 是記在 account 或 subcategory 上的分錄在 month 的那一格。
func cellOf(month string, account, subcategory *string) summaryCell {
	c := summaryCell{month: month}
	if account != nil {
		c.account = *account
	}
	if subcategory != nil {
		c.subcategory = *subcategory
	}
	return c
}

// monthlySummary 算出這次送出影響的每一格的新值。
// 受影響的格：目標交易送出前的分錄所在的格，和送出後的分錄所在的格。交易改到別的月份時，兩個月份的格都受影響。
// 新值是該格全部分錄的總和：從 history 讀到的該月交易，換成目標交易送出後的內容再加總。
// befores 是修改和刪除的目標交易和連帶交易讀取時的內容。
func monthlySummary(commit Commit, befores []StoredTransaction, history History) ([]MonthlySummaryRow, error) {
	// sent 是這次送出有交易列的交易：目標交易和連帶交易，它們用送出後的分錄。
	sent := map[string]bool{}
	for _, t := range commit.Rows.Transactions {
		sent[t.ID] = true
	}
	touched := map[summaryCell]bool{}
	for _, b := range befores {
		for _, p := range b.Postings {
			touched[cellOf(monthOf(b.Date), p.PaymentAccountID, p.SubcategoryID)] = true
		}
	}
	// 送出後的分錄記在哪個月份：依送出的交易列的交易日。刪除的交易沒有送分錄，不計入。
	afterMonth := map[string]string{}
	for _, t := range commit.Rows.Transactions {
		if t.DeletedAt == nil {
			afterMonth[t.ID] = monthOf(t.Date)
		}
	}
	sums := map[summaryCell]int64{}
	for _, p := range commit.Rows.Postings {
		month, ok := afterMonth[p.TxID]
		if !ok {
			continue
		}
		c := cellOf(month, p.PaymentAccountID, p.SubcategoryID)
		touched[c] = true
		sums[c] += p.Amount
	}
	months := map[string]bool{}
	for c := range touched {
		months[c.month] = true
	}
	for month := range months {
		txs, ok := history.MonthTransactions[month]
		if !ok {
			return nil, fmt.Errorf("history 缺少 %s 的交易：算不出這個月份的月彙總", month)
		}
		for _, t := range txs {
			// 目標交易和連帶交易用送出後的內容，已經加過；已刪除的交易不計入。
			if sent[t.ID] || t.DeletedAt != nil {
				continue
			}
			for _, p := range t.Postings {
				sums[cellOf(month, p.PaymentAccountID, p.SubcategoryID)] += p.Amount
			}
		}
	}
	cells := make([]summaryCell, 0, len(touched))
	for c := range touched {
		cells = append(cells, c)
	}
	sort.Slice(cells, func(i, j int) bool {
		a, b := cells[i], cells[j]
		if a.month != b.month {
			return a.month < b.month
		}
		if a.account != b.account {
			return a.account < b.account
		}
		return a.subcategory < b.subcategory
	})
	rows := make([]MonthlySummaryRow, 0, len(cells))
	for _, c := range cells {
		rows = append(rows, MonthlySummaryRow{
			Month:            c.month,
			PaymentAccountID: optional(c.account),
			SubcategoryID:    optional(c.subcategory),
			Amount:           sums[c],
		})
	}
	return rows, nil
}
