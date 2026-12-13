package rates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

var defaultURLs = []string{
	"https://cdn.jsdelivr.net/npm/@fawazahmed0/currency-api@{tag}/v1/currencies/{code}.min.json",
	"https://{tag}.currency-api.pages.dev/v1/currencies/{code}.min.json",
}

const (
	defaultTimeout = 3 * time.Second
	latestTag      = "latest"
	maxBody        = 1 << 20
)

var (
	taipeiZone      = time.FixedZone("Asia/Taipei", 8*60*60)
	errRateNotFound = errors.New("匯率來源沒有這一天的匯率")
)

type Config struct {
	HTTP    *http.Client
	URLs    []string
	Timeout time.Duration
	Now     func() time.Time
}

type Client struct {
	cfg   Config
	mu    sync.Mutex
	cache map[rules.RateDay]rules.Rate
}

func New(cfg Config) *Client {
	return &Client{
		cfg:   cfg,
		cache: map[rules.RateDay]rules.Rate{},
	}
}

func TodayAt(t time.Time) string {
	return t.In(taipeiZone).Format(time.DateOnly)
}

func (c *Client) Today() string {
	now := c.cfg.Now
	if now == nil {
		now = time.Now
	}
	return TodayAt(now())
}

func (c *Client) Cached(currency, date string) (rules.Rate, bool) {
	key := rules.RateDay{Currency: currency, Date: date}
	c.mu.Lock()
	rate, ok := c.cache[key]
	c.mu.Unlock()
	return rate, ok
}

func (c *Client) MarketRate(ctx context.Context, currency, date string) (rules.Rate, error) {
	if rate, ok := c.Cached(currency, date); ok {
		return rate, nil
	}
	key := rules.RateDay{Currency: currency, Date: date}
	rate, err := c.fetchMarketRate(ctx, currency, date)
	if err != nil {
		return 0, fmt.Errorf("取不到 %s %s 的市場匯率：%w", currency, date, err)
	}
	c.mu.Lock()
	c.cache[key] = rate
	c.mu.Unlock()
	return rate, nil
}

func (c *Client) FetchBatch(ctx context.Context, days []rules.RateDay, out *rules.Rates) error {
	got := make([]rules.Rate, len(days))
	failed := make([]error, len(days))
	var wg sync.WaitGroup
	for i, d := range days {
		wg.Go(func() { got[i], failed[i] = c.MarketRate(ctx, d.Currency, d.Date) })
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	for i, d := range days {
		if failed[i] != nil {
			out.Unavailable = append(out.Unavailable, d)
			continue
		}
		if out.Market == nil {
			out.Market = map[string]map[string]rules.Rate{}
		}
		if out.Market[d.Currency] == nil {
			out.Market[d.Currency] = map[string]rules.Rate{}
		}
		out.Market[d.Currency][d.Date] = got[i]
	}
	return nil
}

func (c *Client) fetchMarketRate(ctx context.Context, currency, date string) (rules.Rate, error) {
	code := strings.ToLower(currency)
	if date >= c.Today() {
		return c.rateAt(ctx, latestTag, code)
	}
	rate, err := c.rateAt(ctx, date, code)
	if errors.Is(err, errRateNotFound) {
		return c.rateAt(ctx, latestTag, code)
	}
	return rate, err
}

func (c *Client) rateAt(ctx context.Context, tag, code string) (rules.Rate, error) {
	urls := c.cfg.URLs
	if len(urls) == 0 {
		urls = defaultURLs
	}
	failed := errRateNotFound
	for _, u := range urls {
		rate, err := c.rateFrom(ctx, strings.NewReplacer("{tag}", tag, "{code}", code).Replace(u), code)
		if err == nil {
			return rate, nil
		}
		if !errors.Is(err, errRateNotFound) {
			failed = err
		}
	}
	return 0, failed
}

func (c *Client) rateFrom(ctx context.Context, url, code string) (rules.Rate, error) {
	timeout := c.cfg.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	client := c.cfg.HTTP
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
	var byCurrency map[string]json.Number
	err = json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(&body)
	if err == nil {
		err = json.Unmarshal(body[code], &byCurrency)
	}
	if err != nil {
		return 0, fmt.Errorf("匯率來源的回應無法解析：%w", err)
	}
	twd, ok := byCurrency[strings.ToLower(rules.HomeCurrency)]
	if !ok {
		return 0, errors.New("匯率來源的回應沒有台幣匯率")
	}
	return parseRate(twd)
}

func parseRate(n json.Number) (rules.Rate, error) {
	r, err := n.Float64()
	if err != nil || !(r > 0) {
		return 0, fmt.Errorf("匯率 %s 不是正數", n)
	}
	return rules.Rate(r), nil
}
