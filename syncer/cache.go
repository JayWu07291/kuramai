package syncer

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"sync"
)

const cacheFormat = 1

type entry struct {
	Format        int             `json:"format"`
	LedgerVersion int             `json:"ledgerVersion"`
	Body          json.RawMessage `json:"body"`
}

type cache struct {
	dir string

	mu      sync.Mutex
	latest  int
	cleared int
}

type sending struct{ latest, cleared int }

func newCache(parent string) *cache {
	c := &cache{}
	if parent != "" {
		c.dir = filepath.Join(parent, "screens")
	}
	return c
}

func (c *cache) file(path string) string {
	return filepath.Join(c.dir, url.QueryEscape(path)+".json")
}

func (c *cache) load(path string) (entry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dir == "" {
		return entry{}, false
	}
	var e entry
	data, err := os.ReadFile(c.file(path))
	if err != nil || json.Unmarshal(data, &e) != nil {
		return entry{}, false
	}
	if e.Format != cacheFormat {
		_ = c.clearLocked()
		return entry{}, false
	}
	return e, true
}

func (c *cache) current(e entry) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return e.Body != nil && e.LedgerVersion == c.latest
}

func (c *cache) sending() sending {
	c.mu.Lock()
	defer c.mu.Unlock()
	return sending{latest: c.latest, cleared: c.cleared}
}

func (c *cache) observe(s sending, version int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if version > c.latest || version < s.latest {
		c.latest = version
	}
}

func (c *cache) store(s sending, path string, e entry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dir == "" || s.cleared != c.cleared || e.LedgerVersion != c.latest {
		return
	}
	data, err := json.Marshal(e)
	if err != nil || os.MkdirAll(c.dir, 0o755) != nil {
		return
	}
	_ = WriteFile(c.file(path), data)
}

func (c *cache) clear() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.clearLocked()
}

func (c *cache) clearLocked() error {
	c.cleared++
	if c.dir == "" {
		return nil
	}
	return os.RemoveAll(c.dir)
}
