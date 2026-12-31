package rules

import "fmt"

func DecodeRow(row TransactionRow, accountCurrency string) (Entry, error) {
	switch row.Kind {
	case KindExpense, KindIncome:
		if row.SubcategoryID == nil {
			return nil, fmt.Errorf("交易 %s 沒有子類別", row.ID)
		}
		foreignOnHome := row.OrigCurrency != HomeCurrency && accountCurrency == HomeCurrency
		var settledHome *int64
		if amount := row.SubcatAmount; foreignOnHome && !row.IsEstimate {
			settledHome = &amount
		}
		if row.Kind == KindIncome {
			return Income{
				Date: row.Date, Item: row.Item, MerchantID: deref(row.MerchantID), Note: deref(row.Note),
				SubcategoryID: *row.SubcategoryID, PaymentAccountID: row.AccountID,
				Amount: row.OrigAmount, Currency: row.OrigCurrency, SettledHomeAmount: settledHome, TagIDs: row.TagIDs,
			}, nil
		}
		e := Expense{
			Date: row.Date, Item: row.Item, MerchantID: deref(row.MerchantID), Note: deref(row.Note),
			SubcategoryID: *row.SubcategoryID, PaymentAccountID: row.AccountID, PaymentMethod: deref(row.PaymentMethod),
			Amount: row.OrigAmount, Currency: row.OrigCurrency, TagIDs: row.TagIDs,
		}
		if e.PaymentMethod != MethodEPay {
			e.SettledHomeAmount = settledHome
		} else if foreignOnHome {
			e.HomeAmount = row.SubcatAmount
		}
		return e, nil
	case KindTransfer:
		if row.ToAccountID == nil {
			return nil, fmt.Errorf("轉帳 %s 沒有轉入帳戶", row.ID)
		}
		return Transfer{
			Date: row.Date, Item: row.Item, Note: deref(row.Note), FromAccountID: row.AccountID, ToAccountID: *row.ToAccountID,
			Amount: row.OrigAmount, ToAmount: deref(row.ToOrigAmount), TagIDs: row.TagIDs,
		}, nil
	case KindCashCount:
		if row.ActualAmount == nil {
			return nil, fmt.Errorf("盤點 %s 沒有實際金額", row.ID)
		}
		return CashCount{Date: row.Date, PaymentAccountID: row.AccountID, ActualAmount: *row.ActualAmount}, nil
	case KindOpeningBalance:
		return OpeningBalance{Date: row.Date, PaymentAccountID: row.AccountID, Amount: row.OrigAmount}, nil
	}
	return nil, fmt.Errorf("交易 %s 的種類 %q 不認得", row.ID, row.Kind)
}
