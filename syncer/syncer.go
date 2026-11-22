package syncer

import (
	"net/http"
	"strings"
	"time"
)

type Config struct {
	BaseURL  string
	HTTP     *http.Client
	CacheDir string
	Now      func() time.Time
}

type Sync struct {
	cfg   Config
	base  string
	cache *cache
}

func New(cfg Config) *Sync {
	return &Sync{cfg: cfg, base: strings.TrimSuffix(cfg.BaseURL, "/"), cache: newCache(cfg.CacheDir)}
}

func (s *Sync) ClearCache() error { return s.cache.clear() }

var taiwan = time.FixedZone("Asia/Taipei", 8*60*60)

func (s *Sync) Today() string { return s.cfg.Now().In(taiwan).Format(time.DateOnly) }

func (s *Sync) ExpireCache() { s.cache.expire() }
