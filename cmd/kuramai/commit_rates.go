package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

const (
	rateWorkers   = 8
	maxRateRounds = 16
)

type rateOptions struct {
	Offline     bool
	ManualRates map[rules.RateDay]rules.Rate
}

func addRateFlags(fs *flag.FlagSet) *rateOptions {
	opts := &rateOptions{ManualRates: map[rules.RateDay]rules.Rate{}}
	fs.BoolVar(&opts.Offline, "offline", false, "不連網查詢市場匯率，可省略的匯率改記成待補算")
	fs.Func("rate", "指定市場匯率，格式是 <幣別>:<YYYY-MM-DD>=<匯率>，可重複傳入", opts.addManualRate)
	return opts
}

func (o *rateOptions) addManualRate(raw string) error {
	key, value, hasValue := strings.Cut(raw, "=")
	currency, date, hasDate := strings.Cut(key, ":")
	if !hasValue || !hasDate {
		return errors.New("格式必須是 <幣別>:<YYYY-MM-DD>=<匯率>")
	}
	day := rules.RateDay{Currency: currency, Date: date}
	if invalid := checkRateDay(day); invalid != nil {
		return errors.New(invalid.Message)
	}
	rate, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(rate) || math.IsInf(rate, 0) || rate <= 0 {
		return errors.New("匯率必須是正數")
	}
	if _, dup := o.ManualRates[day]; dup {
		return fmt.Errorf("%s %s 的匯率重複指定", currency, date)
	}
	o.ManualRates[day] = rules.Rate(rate)
	return nil
}

func checkRateDay(day rules.RateDay) *rules.InputError {
	if day.Currency == rules.HomeCurrency || !slices.Contains(rules.Currencies, day.Currency) {
		return &rules.InputError{Code: rules.CodeUnsupportedCurrency, Message: fmt.Sprintf("市場匯率不支援幣別 %q", day.Currency)}
	}
	if _, err := time.Parse(time.DateOnly, day.Date); err != nil {
		return &rules.InputError{Code: rules.CodeInvalidDate, Message: fmt.Sprintf("交易日必須是 YYYY-MM-DD 格式的日期，收到 %q", day.Date)}
	}
	return nil
}

type fetchedRate struct {
	rate rules.Rate
	err  error
}

func fetchRates(ctx context.Context, fetcher ledger.RateFetcher, days []rules.RateDay) ([]fetchedRate, error) {
	got := make([]fetchedRate, len(days))
	slots := make(chan struct{}, rateWorkers)
	var wg sync.WaitGroup
	for i, day := range days {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			got[i].rate, got[i].err = fetcher.MarketRate(ctx, day.Currency, day.Date)
		})
	}
	wg.Wait()
	return got, ctx.Err()
}

func (c *cli) commitWithRates(ctx context.Context, store *ledger.Store, expected *expectedVersion, changes []rules.Change, opts rateOptions) (view.CommitResult, error) {
	if err := expected.check(ctx, store); err != nil {
		return view.CommitResult{}, err
	}
	now := c.d.now()
	return retryWithRates(ctx, c, opts, func(known rules.Rates) (view.CommitResult, error) {
		return expected.commit(ctx, store, changes, now, known)
	})
}

func retryWithRates[T any](ctx context.Context, c *cli, opts rateOptions, commit func(rules.Rates) (T, error)) (T, error) {
	var none T
	var known rules.Rates
	for day, rate := range opts.ManualRates {
		known.SetMarket(day.Currency, day.Date, rate)
	}
	var err error
	for range maxRateRounds {
		var res T
		res, err = commit(known)
		optional, required, missing := splitMissingRates(err)
		if !missing {
			return res, err
		}
		if opts.Offline {
			if len(required) > 0 {
				return none, err
			}
			known.Unavailable = append(known.Unavailable, optional...)
			continue
		}
		days := append(optional, required...)
		fetched, ferr := fetchRates(ctx, c.d.rateFetcher(), days)
		if ferr != nil {
			return none, ferr
		}
		for i, day := range days {
			if fetched[i].err != nil {
				known.Unavailable = append(known.Unavailable, day)
				continue
			}
			known.SetMarket(day.Currency, day.Date, fetched[i].rate)
		}
	}
	return none, err
}

func splitMissingRates(err error) (optional, required []rules.RateDay, ok bool) {
	var missing *rules.MissingError
	if !errors.As(err, &missing) {
		return nil, nil, false
	}
	for _, it := range missing.Items {
		if it.Kind != rules.MissingMarketRate {
			return nil, nil, false
		}
		day := rules.RateDay{Currency: it.ID, Date: it.Date}
		if it.Required {
			required = append(required, day)
			continue
		}
		optional = append(optional, day)
	}
	return optional, required, len(missing.Items) > 0
}
