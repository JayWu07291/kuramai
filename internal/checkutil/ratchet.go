package checkutil

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
)

type Baseline map[string][]string

func without(from []string, remove []string) []string {
	left := slices.Clone(from)
	for _, h := range remove {
		if i := slices.Index(left, h); i >= 0 {
			left = slices.Delete(left, i, i+1)
		}
	}
	return left
}

func Compare[T any](base Baseline, current map[string][]T, fp func(T) string) (added map[string][]T, removed map[string]int) {
	added = map[string][]T{}
	removed = map[string]int{}
	files := map[string]bool{}
	for f := range base {
		files[f] = true
	}
	for f := range current {
		files[f] = true
	}
	for f := range files {
		budget := slices.Clone(base[f])
		for _, item := range current[f] {
			h := fp(item)
			if i := slices.Index(budget, h); i >= 0 {
				budget = slices.Delete(budget, i, i+1)
			} else {
				added[f] = append(added[f], item)
			}
		}
		if len(budget) > 0 {
			removed[f] = len(budget)
		}
	}
	return added, removed
}

func Lowered[T any](base Baseline, current map[string][]T, fp func(T) string) Baseline {
	next := Baseline{}
	for f, allowed := range base {
		hashes := make([]string, 0, len(current[f]))
		for _, item := range current[f] {
			hashes = append(hashes, fp(item))
		}
		kept := without(allowed, without(allowed, hashes))
		sort.Strings(kept)
		if len(kept) > 0 {
			next[f] = kept
		}
	}
	return next
}

func BaselineFrom[T any](current map[string][]T, fp func(T) string) Baseline {
	b := Baseline{}
	for f, items := range current {
		if len(items) == 0 {
			continue
		}
		hashes := make([]string, 0, len(items))
		for _, item := range items {
			hashes = append(hashes, fp(item))
		}
		sort.Strings(hashes)
		b[f] = hashes
	}
	return b
}

func FormatBaseline(base Baseline) string {
	if len(base) == 0 {
		return "{}\n"
	}
	files := make([]string, 0, len(base))
	for f := range base {
		files = append(files, f)
	}
	sort.Strings(files)
	lines := make([]string, 0, len(files))
	for _, f := range files {
		name, _ := json.Marshal(f)
		list, _ := json.Marshal(base[f])
		lines = append(lines, fmt.Sprintf("  %s: %s", name, list))
	}
	return "{\n" + strings.Join(lines, ",\n") + "\n}\n"
}

func Total(base Baseline) int {
	n := 0
	for _, hashes := range base {
		n += len(hashes)
	}
	return n
}

func ScanFiles[T any](files []string, read func(string) (string, error), find func(string, string) []T) (map[string][]T, error) {
	found := map[string][]T{}
	for _, file := range files {
		source, err := read(file)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}
		items := find(file, source)
		if len(items) > 0 {
			found[file] = items
		}
	}
	return found, nil
}
