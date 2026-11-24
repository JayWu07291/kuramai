package syncer

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

type Config struct {
	BaseURL  string
	HTTP     *http.Client
	CacheDir string
	Now      func() time.Time
	Sleep    func(ctx context.Context, d time.Duration) error
	Actor    string

	RateURLs    []string
	RateHTTP    *http.Client
	RateTimeout time.Duration
}

type Sync struct {
	cfg   Config
	base  string
	cache *cache

	sending    sync.Mutex
	unanswered map[string]attempt

	ledgerMu sync.Mutex
	ledger   *rules.Ledger
	dropped  int

	ratesMu sync.Mutex
	rates   map[rules.RateDay]rules.Rate
}

func New(cfg Config) *Sync {
	return &Sync{cfg: cfg, base: strings.TrimSuffix(cfg.BaseURL, "/"), cache: newCache(cfg.CacheDir), unanswered: map[string]attempt{}, rates: map[rules.RateDay]rules.Rate{}}
}

func (s *Sync) ClearCache() error {
	s.dropLedger()
	return s.cache.clear()
}

var taiwan = time.FixedZone("Asia/Taipei", 8*60*60)

func (s *Sync) Today() string { return s.cfg.Now().In(taiwan).Format(time.DateOnly) }

func (s *Sync) ExpireCache() {
	s.dropLedger()
	s.cache.expire()
}
