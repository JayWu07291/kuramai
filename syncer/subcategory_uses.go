package syncer

import (
	"context"
	"encoding/json"
	"net/url"

	"github.com/JayWu07291/kuramai/rules"
)

const subcategoryUsesPath = "/api/subcategory-uses"

func (s *Sync) CachedSubcategoryUses() (rules.SubcategoryUses, bool) {
	e, ok := s.cache.load(subcategoryUsesPath)
	if !ok {
		return rules.SubcategoryUses{}, false
	}
	var u rules.SubcategoryUses
	return u, json.Unmarshal(e.Body, &u) == nil
}

func (s *Sync) ReadSubcategoryUses(ctx context.Context) (rules.SubcategoryUses, error) {
	began := s.cache.now()
	query := url.Values{"since": {rules.UsageSince(s.Today())}}
	e, err := s.fetch(ctx, subcategoryUsesPath+"?"+query.Encode())
	if err != nil {
		return rules.SubcategoryUses{}, err
	}
	var u rules.SubcategoryUses
	if err := json.Unmarshal(e.Body, &u); err != nil {
		return rules.SubcategoryUses{}, err
	}
	s.cache.store(began, map[string]entry{subcategoryUsesPath: e})
	return u, nil
}
