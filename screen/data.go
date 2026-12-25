package screen

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

type AccountDateKey struct {
	AccountID, Date, TxID string
	Stamp                 view.ReadStamp
}

type CashCountTrial struct {
	AccountDateKey
	Currency string
}

type CashCountResult struct {
	BookBalance int64
	Rate        *rules.Rate
}

type Submission struct {
	ID          string
	Changes     []rules.Change
	Unavailable []rules.RateDay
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
	_, err := l.Assemble(rules.AssembleInput{Changes: []rules.Change{c}, Now: time.Unix(0, 0)})
	var missing *rules.MissingError
	if !errors.As(err, &missing) {
		return err
	}
	var required []string
	for _, item := range missing.Items {
		if item.Required {
			required = append(required, item.ID+" "+item.Date)
		}
	}
	if len(required) > 0 {
		return &rules.InputError{Code: rules.CodeMarketRateUnavailable, Message: "取不到這些市場匯率，這次修改要用它們重算：" + strings.Join(required, "、") + "。請連上網路補算後再試"}
	}
	return nil
}

func errorText(err error) string {
	var input *rules.InputError
	if errors.As(err, &input) {
		return input.Message
	}
	var sent *url.Error
	var network net.Error
	if errors.As(err, &sent) && errors.As(err, &network) {
		return "連不上伺服器"
	}
	return err.Error()
}
