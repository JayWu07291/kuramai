// Package screen 是畫面狀態：2 台 APP 共用的畫面資料和操作，不含版面（#231 C 節）。
// 它不 import iPhone 版面或 MyGO：Windows APP 之後直接使用。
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

// PaymentAccount 是 GET /api/payment-accounts 的 1 個付款帳戶（api-examples/payment-accounts-200.json）。
type PaymentAccount struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Currency  string `json:"currency"`
	IsCash    bool   `json:"is_cash"`
	Icon      string `json:"icon"`
	SortOrder int    `json:"sort_order"`
	Archived  bool   `json:"archived"`
}

// Balance 是 GET /api/balances 的 1 個付款帳戶的餘額（api-examples/balances-200.json）。
// Amount 是台幣元；外幣帳戶另有 OrigAmount，是原幣的百分之一單位。
type Balance struct {
	PaymentAccountID string `json:"payment_account_id"`
	Amount           int64  `json:"amount"`
	OrigAmount       *int64 `json:"orig_amount,omitempty"`
}

// API 是畫面狀態讀新 Worker 的介面。之後由同步套件提供，加上畫面快取。
type API interface {
	PaymentAccounts(ctx context.Context) ([]PaymentAccount, error)
	Balances(ctx context.Context) ([]Balance, error)
}

// Worker 用 HTTP 讀新 Worker。HTTP client 由登入套件給（auth.Client.HTTPClient），帶 token。
type Worker struct {
	base string
	http *http.Client
}

// NewWorker 建立讀 base（例如 https://kuramai-test.azabu-mai.workers.dev）的 Worker。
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

// get 讀 path 的 JSON。401 表示登入套件更新 token 後 Access 仍拒絕：回 auth.ErrLoginRequired。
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

// StatusError 是新 Worker 回的 200 和 401 以外的狀態碼。
type StatusError struct {
	Path   string
	Status int
}

func (e *StatusError) Error() string { return fmt.Sprintf("%s 回 %d", e.Path, e.Status) }

// IsLoginRequired 回報 err 是不是要使用者重新登入。
func IsLoginRequired(err error) bool { return errors.Is(err, auth.ErrLoginRequired) }
