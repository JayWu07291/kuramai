package syncer

import (
	"context"
	"encoding/json"

	"github.com/JayWu07291/kuramai/rules"
)

const (
	subcategoryUsesPath = "/api/subcategory-uses"
	merchantTagUsesPath = "/api/merchant-tag-uses"
)

func (s *Sync) CachedSubcategoryUses() (rules.Uses, bool) {
	return cachedRead[rules.Uses](s, subcategoryUsesPath)
}

func (s *Sync) ReadSubcategoryUses(ctx context.Context) (rules.Uses, error) {
	return readCaching[rules.Uses](ctx, s, subcategoryUsesPath)
}

func (s *Sync) CachedMerchantTagUses() (rules.MerchantTagUses, bool) {
	return cachedRead[rules.MerchantTagUses](s, merchantTagUsesPath)
}

func (s *Sync) ReadMerchantTagUses(ctx context.Context) (rules.MerchantTagUses, error) {
	return readCaching[rules.MerchantTagUses](ctx, s, merchantTagUsesPath)
}

func cachedRead[T any](s *Sync, path string) (T, bool) {
	var v T
	e, ok := s.cache.load(path)
	if !ok {
		return v, false
	}
	return v, json.Unmarshal(e.Body, &v) == nil
}

func readCaching[T any](ctx context.Context, s *Sync, path string) (T, error) {
	var v T
	began := s.cache.now()
	e, err := s.fetch(ctx, path)
	if err != nil {
		return v, err
	}
	if err := json.Unmarshal(e.Body, &v); err != nil {
		var zero T
		return zero, err
	}
	s.cache.store(began, map[string]entry{path: e})
	return v, nil
}
