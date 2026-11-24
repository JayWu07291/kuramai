package main

import (
	"embed"
	"io/fs"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"
)

//go:embed icons/category/*.svg
var categorySVGs embed.FS

var categoryIcons = parseCategoryIcons()

func parseCategoryIcons() map[string]*ui.SVG {
	files, err := fs.Glob(categorySVGs, "icons/category/*.svg")
	if err != nil {
		panic(err)
	}
	icons := map[string]*ui.SVG{}
	for _, f := range files {
		b, err := categorySVGs.ReadFile(f)
		if err != nil {
			panic(err)
		}
		icons[strings.TrimSuffix(path.Base(f), ".svg")] = ui.MustParseSVG(b)
	}
	return icons
}

func categoryIcon(code string) *ui.SVG {
	if icon, ok := categoryIcons[code]; ok {
		return icon
	}
	return categoryIcons["ellipsis"]
}
