package syncer

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/JayWu07291/kuramai/rules"
)

type Read struct {
	LedgerVersion int
	Transactions  []rules.StoredTransaction
}

func (s *Sync) FxTransactions(ctx context.Context, currency string) (Read, error) {
	return s.readForCalculation(ctx, "/api/fx-transactions", url.Values{"currency": {currency}})
}

func (s *Sync) AccountTransactions(ctx context.Context, accountID string) (Read, error) {
	return s.readForCalculation(ctx, "/api/account-transactions", url.Values{"account": {accountID}})
}

func (s *Sync) TransactionsByID(ctx context.Context, ids []string) (Read, error) {
	return s.readForCalculation(ctx, "/api/transactions-by-id", url.Values{"id": ids})
}

func (s *Sync) EstimateTransactions(ctx context.Context) (Read, error) {
	return s.readForCalculation(ctx, "/api/estimate-transactions", nil)
}

func (s *Sync) readForCalculation(ctx context.Context, path string, q url.Values) (Read, error) {
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	e, err := s.fetch(ctx, path)
	if err != nil {
		return Read{}, err
	}
	var body struct {
		Transactions []rules.StoredTransaction `json:"transactions"`
	}
	if err := json.Unmarshal(e.Body, &body); err != nil {
		return Read{}, fmt.Errorf("%s 的回應無法解析：%w", path, err)
	}
	return Read{LedgerVersion: e.LedgerVersion, Transactions: body.Transactions}, nil
}
