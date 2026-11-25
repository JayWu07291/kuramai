package syncer

import (
	"context"
	"encoding/json"

	"github.com/JayWu07291/kuramai/rules"
)

const subcategoryUsesPath = "/api/subcategory-uses"

func (s *Sync) CachedSubcategoryUses() (rules.Uses, bool) {
	e, ok := s.cache.load(subcategoryUsesPath)
	if !ok {
		return rules.Uses{}, false
	}
	var u rules.Uses
	return u, json.Unmarshal(e.Body, &u) == nil
}

func (s *Sync) ReadSubcategoryUses(ctx context.Context) (rules.Uses, error) {
	began := s.cache.now()
	e, err := s.fetch(ctx, subcategoryUsesPath)
	if err != nil {
		return rules.Uses{}, err
	}
	var u rules.Uses
	if err := json.Unmarshal(e.Body, &u); err != nil {
		return rules.Uses{}, err
	}
	s.cache.store(began, map[string]entry{subcategoryUsesPath: e})
	return u, nil
}
