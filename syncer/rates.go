package syncer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

var rateURLs = []string{
	"https://cdn.jsdelivr.net/npm/@fawazahmed0/currency-api@{tag}/v1/currencies/{code}.min.json",
	"https://{tag}.currency-api.pages.dev/v1/currencies/{code}.min.json",
}

const (
	defaultRateTimeout = 3 * time.Second
	latestTag          = "latest"
)

var errRateNotFound = errors.New("匯率來源沒有這一天的匯率")

func (s *Sync) MarketRate(ctx context.Context, currency, date string) (int64, error) {
	key := rules.RateDay{Currency: currency, Date: date}
	s.ratesMu.Lock()
	rate, ok := s.rates[key]
	s.ratesMu.Unlock()
	if ok {
		return rate, nil
	}
	rate, err := s.fetchMarketRate(ctx, currency, date)
	if err != nil {
		return 0, fmt.Errorf("取不到 %s %s 的市場匯率：%w", currency, date, err)
	}
	s.ratesMu.Lock()
	s.rates[key] = rate
	s.ratesMu.Unlock()
	return rate, nil
}

func (s *Sync) fetchMarketRate(ctx context.Context, currency, date string) (int64, error) {
	code := strings.ToLower(currency)
	if date >= s.Today() {
		return s.rateAt(ctx, latestTag, code)
	}
	rate, err := s.rateAt(ctx, date, code)
	if errors.Is(err, errRateNotFound) {
		return s.rateAt(ctx, latestTag, code)
	}
	return rate, err
}

func (s *Sync) rateAt(ctx context.Context, tag, code string) (int64, error) {
	urls := s.cfg.RateURLs
	if len(urls) == 0 {
		urls = rateURLs
	}
	failed := errRateNotFound
	for _, u := range urls {
		rate, err := s.rateFrom(ctx, strings.NewReplacer("{tag}", tag, "{code}", code).Replace(u), code)
		if err == nil {
			return rate, nil
		}
		if !errors.Is(err, errRateNotFound) {
			failed = err
		}
	}
	return 0, failed
}

func (s *Sync) rateFrom(ctx context.Context, url, code string) (int64, error) {
	timeout := s.cfg.RateTimeout
	if timeout <= 0 {
		timeout = defaultRateTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	client := s.cfg.RateHTTP
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusNotFound:
		return 0, errRateNotFound
	case res.StatusCode != http.StatusOK:
		return 0, fmt.Errorf("匯率來源回 %d", res.StatusCode)
	}
	var body map[string]json.RawMessage
	var rates map[string]json.Number
	err = json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(&body)
	if err == nil {
		err = json.Unmarshal(body[code], &rates)
	}
	if err != nil {
		return 0, fmt.Errorf("匯率來源的回應無法解析：%w", err)
	}
	twd, ok := rates[strings.ToLower(rules.HomeCurrency)]
	if !ok {
		return 0, errors.New("匯率來源的回應沒有台幣匯率")
	}
	return scaledRate(twd)
}

func scaledRate(n json.Number) (int64, error) {
	r, ok := new(big.Rat).SetString(n.String())
	if !ok || r.Sign() <= 0 {
		return 0, fmt.Errorf("匯率 %s 不是正數", n)
	}
	r.Mul(r, new(big.Rat).SetInt64(rules.RateScale))
	r.Add(r, big.NewRat(1, 2))
	rounded := new(big.Int).Quo(r.Num(), r.Denom())
	if !rounded.IsInt64() || rounded.Sign() <= 0 {
		return 0, fmt.Errorf("匯率 %s 超出範圍", n)
	}
	return rounded.Int64(), nil
}

func (s *Sync) fetchRates(ctx context.Context, items []rules.MissingItem, rates *rules.Rates) error {
	var days []rules.RateDay
	for _, it := range items {
		if it.Kind == rules.MissingMarketRate {
			days = append(days, rules.RateDay{Currency: it.ID, Date: it.Date})
		}
	}
	got := make([]int64, len(days))
	failed := make([]error, len(days))
	var wg sync.WaitGroup
	for i, d := range days {
		wg.Go(func() { got[i], failed[i] = s.MarketRate(ctx, d.Currency, d.Date) })
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	for i, d := range days {
		if failed[i] != nil {
			rates.Unavailable = append(rates.Unavailable, d)
			continue
		}
		if rates.Market == nil {
			rates.Market = map[string]map[string]int64{}
		}
		if rates.Market[d.Currency] == nil {
			rates.Market[d.Currency] = map[string]int64{}
		}
		rates.Market[d.Currency][d.Date] = got[i]
	}
	return nil
}
