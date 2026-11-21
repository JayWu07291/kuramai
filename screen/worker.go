package screen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/JayWu07291/kuramai/auth"
)

type PaymentAccount struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Currency  string `json:"currency"`
	IsCash    bool   `json:"is_cash"`
	Icon      string `json:"icon"`
	SortOrder int    `json:"sort_order"`
	Archived  bool   `json:"archived"`
}

type Balance struct {
	PaymentAccountID string `json:"payment_account_id"`
	Amount           int64  `json:"amount"`
	OrigAmount       *int64 `json:"orig_amount,omitempty"`
}

type API interface {
	PaymentAccounts(ctx context.Context) ([]PaymentAccount, error)
	Balances(ctx context.Context) ([]Balance, error)
}

type Worker struct {
	base string
	http *http.Client
}

func NewWorker(base string, c *http.Client) *Worker {
	return &Worker{base: strings.TrimSuffix(base, "/"), http: c}
}

func (w *Worker) PaymentAccounts(ctx context.Context) ([]PaymentAccount, error) {
	var out struct {
		PaymentAccounts []PaymentAccount `json:"payment_accounts"`
	}
	err := w.get(ctx, "/api/payment-accounts", &out)
	return out.PaymentAccounts, err
}

func (w *Worker) Balances(ctx context.Context) ([]Balance, error) {
	var out struct {
		Balances []Balance `json:"balances"`
	}
	err := w.get(ctx, "/api/balances", &out)
	return out.Balances, err
}

func (w *Worker) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, w.base+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	res, err := w.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return err
	}
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return fmt.Errorf("%s：%w", path, auth.ErrLoginRequired)
	case res.StatusCode != http.StatusOK:
		return &StatusError{Path: path, Status: res.StatusCode}
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%s 的回應無法解析：%w", path, err)
	}
	return nil
}

type StatusError struct {
	Path   string
	Status int
}

func (e *StatusError) Error() string { return fmt.Sprintf("%s 回 %d", e.Path, e.Status) }

func IsLoginRequired(err error) bool { return errors.Is(err, auth.ErrLoginRequired) }
