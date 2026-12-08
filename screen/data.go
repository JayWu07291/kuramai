package screen

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

type SummaryCell struct {
	PaymentAccountID *string `json:"payment_account_id"`
	SubcategoryID    *string `json:"subcategory_id"`
	Amount           int64   `json:"amount"`
	OrigAmount       *int64  `json:"orig_amount"`
}

type Month struct {
	Transactions []rules.StoredTransaction
	Summary      []SummaryCell
	Settings     rules.Settings
}

type AccountBalance struct {
	PaymentAccountID string `json:"payment_account_id"`
	Amount           int64  `json:"amount"`
	OrigAmount       *int64 `json:"orig_amount"`
}

type Opening struct {
	Date       string
	Amount     int64
	OrigAmount int64
	Version    int
}

type AccountsData struct {
	LedgerVersion   int
	PaymentAccounts []rules.PaymentAccount
	Balances        []AccountBalance
	Openings        map[string]Opening
}

type CashCountTrial struct {
	TxID        string
	SeenVersion int
	Count       rules.CashCount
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

func writeFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

func validateChange(s rules.Settings, c rules.Change, seen ...rules.StoredTransaction) error {
	l, err := rules.Replay(0, s, seen)
	if err != nil {
		return err
	}
	var rates rules.Rates
	for range 5 {
		_, err = l.Assemble(rules.AssembleInput{Changes: []rules.Change{c}, Now: time.Unix(0, 0), Rates: rates})
		var missing *rules.MissingError
		if !errors.As(err, &missing) {
			return err
		}
		for _, item := range missing.Items {
			switch item.Kind {
			case rules.MissingCurrency:
				l, err = l.WithCurrency(0, item.ID, nil)
			case rules.MissingAccount:
				l, err = l.WithAccount(0, item.ID, nil)
			case rules.MissingMarketRate:
				rates.Unavailable = append(rates.Unavailable, rules.RateDay{Currency: item.ID, Date: item.Date})
				err = nil
			default:
				return err
			}
			if err != nil {
				return err
			}
		}
	}
	return err
}
