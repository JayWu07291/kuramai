package syncer

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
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

	mu        sync.Mutex
	latest    int
	cleared   int
	expired   int
	confirmed map[string]bool
}

type moment struct{ latest, cleared, expired int }

func newCache(parent string) *cache {
	c := &cache{confirmed: map[string]bool{}}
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
	return c.loadLocked(path)
}

func (c *cache) loadLocked(path string) (entry, bool) {
	if c.dir == "" {
		return entry{}, false
	}
	var e entry
	data, err := os.ReadFile(c.file(path))
	if err != nil || json.Unmarshal(data, &e) != nil {
		return entry{}, false
	}
	if e.Format != cacheFormat {
		_ = c.deleteLocked()
		return entry{}, false
	}
	return e, true
}

func (c *cache) loadCurrent(path string) (entry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.confirmed[path] {
		return entry{}, false
	}
	e, ok := c.loadLocked(path)
	return e, ok && e.LedgerVersion == c.latest
}

func (c *cache) isConfirmed(path string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.confirmed[path]
}

func (c *cache) current(e entry) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return e.Body != nil && e.LedgerVersion == c.latest
}

func (c *cache) now() moment {
	c.mu.Lock()
	defer c.mu.Unlock()
	return moment{latest: c.latest, cleared: c.cleared, expired: c.expired}
}

func (c *cache) observe(sent moment, version int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case version < sent.latest:
		c.latest = version
		_ = c.deleteLocked()
	case version > c.latest:
		c.latest = version
	}
}

func (c *cache) store(began moment, entries map[string]entry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dir == "" || began.cleared != c.cleared {
		return
	}
	for path, e := range entries {
		if e.LedgerVersion != c.latest {
			return
		}
		if old, ok := c.loadLocked(path); ok && old.LedgerVersion > c.latest {
			_ = c.deleteLocked()
		}
	}
	if os.MkdirAll(c.dir, 0o755) != nil {
		return
	}
	for path, e := range entries {
		data, err := json.Marshal(e)
		if err == nil && WriteFile(c.file(path), data) == nil {
			c.confirmed[path] = began.expired == c.expired
		}
	}
}

func (c *cache) advance(began moment, from, to int, change func(path string, body json.RawMessage) (json.RawMessage, error)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.latest = max(c.latest, to)
	if c.dir == "" || began.cleared != c.cleared {
		return
	}
	files, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	for _, f := range files {
		path, err := url.QueryUnescape(strings.TrimSuffix(f.Name(), ".json"))
		if err != nil {
			continue
		}
		e, ok := c.loadLocked(path)
		if !ok || e.LedgerVersion != from {
			continue
		}
		e.LedgerVersion = to
		if e.Body, err = change(path, e.Body); err != nil {
			continue
		}
		if data, err := json.Marshal(e); err == nil {
			_ = WriteFile(c.file(path), data)
		}
	}
}

func (c *cache) expire() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.expired++
	clear(c.confirmed)
}

func (c *cache) clear() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cleared++
	return c.deleteLocked()
}

func (c *cache) deleteLocked() error {
	clear(c.confirmed)
	if c.dir == "" {
		return nil
	}
	return os.RemoveAll(c.dir)
}
