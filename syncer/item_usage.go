package syncer

import (
	"context"
	"encoding/json"
	"net/url"

	"github.com/JayWu07291/kuramai/rules"
)

const itemUsagePath = "/api/item-usage"

func itemUsageKey(subcategoryID string) string {
	return itemUsagePath + "?" + url.Values{"subcategory": {subcategoryID}}.Encode()
}

func (s *Sync) CachedItemUsage(subcategoryID string) (rules.ItemUsage, bool) {
	e, ok := s.cache.load(itemUsageKey(subcategoryID))
	if !ok {
		return rules.ItemUsage{}, false
	}
	var u rules.ItemUsage
	return u, json.Unmarshal(e.Body, &u) == nil
}

func (s *Sync) ReadItemUsage(ctx context.Context, subcategoryID string) (rules.ItemUsage, error) {
	began := s.cache.now()
	query := url.Values{"subcategory": {subcategoryID}, "since": {rules.UsageSince(s.Today())}}
	e, err := s.fetch(ctx, itemUsagePath+"?"+query.Encode())
	if err != nil {
		return rules.ItemUsage{}, err
	}
	var u rules.ItemUsage
	if err := json.Unmarshal(e.Body, &u); err != nil {
		return rules.ItemUsage{}, err
	}
	s.cache.store(began, map[string]entry{itemUsageKey(subcategoryID): e})
	return u, nil
}
