package screen

import (
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

type SummaryCell struct {
	SubcategoryID string
	Amount        int64
}

type Month struct {
	Transactions []rules.TransactionRow
	Summary      []SummaryCell
	Settings     rules.Settings
}

type AccountBalance struct {
	PaymentAccountID string
	Amount           int64
}

type Opening struct {
	Date   string
	Amount int64
}

type AccountsData struct {
	PaymentAccounts []rules.PaymentAccount
	Balances        []AccountBalance
	Openings        map[string]Opening
}

type CashCountTrial struct {
	TxID  string
	Count rules.CashCount
}

type CashCountResult struct {
	BookBalance    int64
	Difference     int64
	HomeDifference *int64
}

type Submission struct {
	ID      string
	Changes []rules.Change
}

func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func validateChange(s rules.Settings, c rules.Change, seen ...rules.TransactionRow) error {
	l := rules.NewLedger(0, s).WithTransactions(seen...)
	in := rules.AssembleInput{Changes: []rules.Change{c}, Now: time.Unix(0, 0)}
	_, err := l.Assemble(in)
	var missing *rules.MissingError
	if !errors.As(err, &missing) {
		return err
	}
	for _, item := range missing.Items {
		in.Rates.Unavailable = append(in.Rates.Unavailable, rules.RateDay{Currency: item.ID, Date: item.Date})
	}
	_, err = l.Assemble(in)
	return err
}
