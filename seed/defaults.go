package seed

import "github.com/JayWu07291/kuramai/rules"

type Defaults struct {
	Categories    []rules.Category
	Subcategories []rules.Subcategory
	Tags          []rules.Tag
}

func DefaultSettings() Defaults {
	s := rules.DefaultSettings()
	return Defaults{Categories: s.Categories, Subcategories: s.Subcategories, Tags: s.Tags}
}
