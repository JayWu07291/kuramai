package syncer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"

	"github.com/JayWu07291/kuramai/auth"
)

// APIVersion is the Worker format this APP speaks. The Worker answers UPDATE_REQUIRED below its minimum (api/src/api-version.ts).
const (
	APIVersion       = 1
	APIVersionHeader = "Kuramai-Api-Version"
)

var ErrUpdateRequired = errors.New("APP 版本太舊，請更新 APP")

func IsUpdateRequired(err error) bool { return errors.Is(err, ErrUpdateRequired) }

type StatusError struct {
	Path    string
	Status  int
	Message string
}

func (e *StatusError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("%s 回 %d", e.Path, e.Status)
}

func (e *StatusError) temporary() bool {
	return e.Status >= http.StatusInternalServerError || e.Status == http.StatusTooManyRequests
}

type networkError struct{ err error }

func (e *networkError) Error() string { return e.err.Error() }

func (e *networkError) Unwrap() error { return e.err }

func (e *networkError) neverSent() bool {
	var op *net.OpError
	return errors.As(e.err, &op) && op.Op == "dial"
}

func IsTemporary(err error) bool { return isTemporary(err) }

func isTemporary(err error) bool {
	var network *networkError
	var status *StatusError
	return errors.As(err, &network) || errors.As(err, &status) && status.temporary()
}

func IsLoginRequired(err error) bool { return errors.Is(err, auth.ErrLoginRequired) }

const maxBody = 8 << 20

func (s *Sync) fetch(ctx context.Context, path string) (entry, error) {
	sent := s.cache.now()
	body, err := s.request(ctx, http.MethodGet, path, nil)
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

func (s *Sync) request(ctx context.Context, method, path string, send []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, s.base+path, bytes.NewReader(send))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set(APIVersionHeader, strconv.Itoa(APIVersion))
	if send != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := s.cfg.HTTP.Do(req)
	if IsLoginRequired(err) {
		return nil, err
	}
	if err != nil {
		return nil, &networkError{err}
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return nil, fmt.Errorf("%s：%w", path, auth.ErrLoginRequired)
	case res.StatusCode != http.StatusOK:
		code, message := errorOf(res.Body)
		if code == "UPDATE_REQUIRED" {
			return nil, fmt.Errorf("%s：%w", path, ErrUpdateRequired)
		}
		return nil, &StatusError{Path: path, Status: res.StatusCode, Message: message}
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return nil, &networkError{err}
	}
	return body, nil
}

func errorOf(body io.Reader) (code, message string) {
	var v struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.NewDecoder(io.LimitReader(body, maxBody)).Decode(&v) != nil {
		return "", ""
	}
	return v.Error.Code, v.Error.Message
}
