package syncer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/JayWu07291/kuramai/auth"
)

type StatusError struct {
	Path   string
	Status int
}

func (e *StatusError) Error() string { return fmt.Sprintf("%s 回 %d", e.Path, e.Status) }

func IsLoginRequired(err error) bool { return errors.Is(err, auth.ErrLoginRequired) }

const maxBody = 8 << 20

func (s *Sync) fetch(ctx context.Context, path string) (entry, error) {
	sent := s.cache.sending()
	body, err := s.get(ctx, path)
	if err != nil {
		return entry{}, err
	}
	var head struct {
		LedgerVersion *int `json:"ledgerVersion"`
	}
	if err := json.Unmarshal(body, &head); err != nil {
		return entry{}, fmt.Errorf("%s 的回應無法解析：%w", path, err)
	}
	if head.LedgerVersion == nil {
		return entry{}, fmt.Errorf("%s 的回應沒有帳本版本號", path)
	}
	s.cache.observe(sent, *head.LedgerVersion)
	return entry{Format: cacheFormat, LedgerVersion: *head.LedgerVersion, Body: body}, nil
}

func (s *Sync) get(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	res, err := s.cfg.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return nil, fmt.Errorf("%s：%w", path, auth.ErrLoginRequired)
	case res.StatusCode != http.StatusOK:
		return nil, &StatusError{Path: path, Status: res.StatusCode}
	}
	return io.ReadAll(io.LimitReader(res.Body, maxBody))
}
