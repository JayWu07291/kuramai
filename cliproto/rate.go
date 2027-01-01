package cliproto

import (
	"context"
	"errors"
	"fmt"
	"math"
)

type RateQuery struct {
	Currency string `json:"currency"`
	Date     string `json:"date"`
}

type RateGetRequest struct {
	Queries []RateQuery `json:"queries"`
}

type RateItem struct {
	RateQuery
	Rate  *float64 `json:"rate"`
	Error *Error   `json:"error"`
}

type RateGetResult struct {
	Rates []RateItem `json:"rates"`
}

func (r RateGetResult) validate() error {
	if r.Rates == nil {
		return errors.New("缺少 rates")
	}
	for i, item := range r.Rates {
		if item.Currency == "" || item.Date == "" {
			return fmt.Errorf("rates 第 %d 筆缺少 currency 或 date", i+1)
		}
		if (item.Rate == nil) == (item.Error == nil) {
			return fmt.Errorf("rates 第 %d 筆的 rate 與 error 必須剛好有 1 個", i+1)
		}
		if item.Rate != nil {
			if rate := *item.Rate; !(rate > 0) || math.IsInf(rate, 0) {
				return fmt.Errorf("rates 第 %d 筆的 rate %v 不是正數", i+1, rate)
			}
			continue
		}
		if err := item.Error.validate(); err != nil {
			return fmt.Errorf("rates 第 %d 筆：%w", i+1, err)
		}
	}
	return nil
}

func (r RateGetResult) answers(queries []RateQuery) error {
	if len(r.Rates) != len(queries) {
		return fmt.Errorf("rates 有 %d 筆，查詢有 %d 筆", len(r.Rates), len(queries))
	}
	for i, item := range r.Rates {
		if item.RateQuery != queries[i] {
			return fmt.Errorf("rates 第 %d 筆是 %s %s，查詢是 %s %s", i+1, item.Currency, item.Date, queries[i].Currency, queries[i].Date)
		}
	}
	return nil
}

type RateFillRequest struct {
	Sync bool
}

type PendingRate struct {
	RateQuery
	TransactionIDs []string `json:"transaction_ids"`
}

type RateFillResult struct {
	FilledRates      int           `json:"filled_rates"`
	RemainingPending []PendingRate `json:"remaining_pending"`
	LedgerVersion    *int64        `json:"ledger_version"`
}

func (c *Client) RateGet(ctx context.Context, req RateGetRequest) (Result[RateGetResult], error) {
	res, err := call[RateGetResult](ctx, c, invocation{args: []string{"rate", "get"}, input: req})
	if err != nil {
		return res, err
	}
	if err := res.Data.answers(req.Queries); err != nil {
		return inconsistent(res, err)
	}
	return res, nil
}

func (c *Client) RateFill(ctx context.Context, req RateFillRequest) (Result[RateFillResult], error) {
	res, err := call[RateFillResult](ctx, c, invocation{args: append([]string{"rate", "fill"}, syncArgs(req.Sync)...)})
	if err == nil && res.Outcome == OutcomeOK && res.Data.LedgerVersion == nil {
		return inconsistent(res, errors.New("ok 的 rate fill 缺少 ledger_version"))
	}
	return res, err
}

func inconsistent[T any](res Result[T], reason error) (Result[T], error) {
	exit := Envelope{Outcome: res.Outcome}.ExitCode()
	return Result[T]{}, malformed(Response{ExitCode: exit}, fmt.Errorf("%w：%w", ErrInconsistentEnvelope, reason))
}
