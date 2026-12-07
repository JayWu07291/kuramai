package main

import (
	"fmt"
	"strings"
)

type TraverseNode struct {
	Hop      int      `json:"hop"`
	File     string   `json:"file"`
	Section  string   `json:"section,omitempty"`
	Title    string   `json:"title"`
	Summary  string   `json:"summary,omitempty"`
	Outbound []string `json:"outbound"`
}

type TraverseStop struct {
	From   string `json:"from"`
	Target string `json:"target"`
	Hop    int    `json:"hop"`
	Reason string `json:"reason"`
}

type TraverseResult struct {
	Version          string         `json:"version"`
	Lang             string         `json:"lang"`
	StartFile        string         `json:"start_file"`
	StartSection     string         `json:"start_section,omitempty"`
	MaxHops          int            `json:"max_hops"`
	MaxPages         int            `json:"max_pages"`
	Visited          []TraverseNode `json:"visited"`
	CyclesSkipped    []TraverseStop `json:"cycles_skipped"`
	HopLimitStopped  []TraverseStop `json:"hop_limit_stopped"`
	PageLimitStopped []TraverseStop `json:"page_limit_stopped"`
}

type queueItem struct {
	file     string
	fragment string
	hop      int
}

func traverseDocs(idx *Index, startFile, startSection string, maxHops, maxPages int) (TraverseResult, error) {
	if maxHops < 0 {
		maxHops = 0
	}
	if maxHops > 5 {
		maxHops = 5
	}
	if maxPages <= 0 {
		maxPages = 8
	}
	startDoc, err := findDoc(idx, startFile)
	if err != nil {
		return TraverseResult{}, err
	}

	res := TraverseResult{
		Version:          idx.Version,
		Lang:             idx.Lang,
		StartFile:        startDoc.Path,
		StartSection:     startSection,
		MaxHops:          maxHops,
		MaxPages:         maxPages,
		Visited:          []TraverseNode{},
		CyclesSkipped:    []TraverseStop{},
		HopLimitStopped:  []TraverseStop{},
		PageLimitStopped: []TraverseStop{},
	}

	seen := map[string]bool{startDoc.Path: true}
	queue := []queueItem{{file: startDoc.Path, fragment: startSection, hop: 0}}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]

		doc, err := findDoc(idx, cur.file)
		if err != nil {
			continue
		}

		links := doc.Links
		secTitle := doc.Title
		if cur.fragment != "" {
			if hi, err := matchHeadingIndex(doc, cur.fragment); err == nil && hi >= 0 {
				h := doc.Headings[hi]
				secTitle = h.Title
				startLine := h.Line
				endLine := doc.Lines
				for j := hi + 1; j < len(doc.Headings); j++ {
					if doc.Headings[j].Level <= h.Level {
						endLine = doc.Headings[j].Line - 1
						break
					}
				}
				var filtered []Link
				for _, lk := range doc.Links {
					if lk.Line >= startLine && lk.Line <= endLine {
						filtered = append(filtered, lk)
					}
				}
				links = filtered
			}
		}

		node := TraverseNode{
			Hop:      cur.hop,
			File:     doc.Path,
			Section:  cur.fragment,
			Title:    secTitle,
			Summary:  doc.Summary,
			Outbound: []string{},
		}

		edgeSeen := map[string]bool{}
		for _, lk := range links {
			if lk.Kind != "doc" || lk.Resolved == "" {
				continue
			}
			targetKey := lk.Resolved
			if lk.Fragment != "" {
				targetKey = lk.Resolved + "#" + lk.Fragment
			}
			if edgeSeen[targetKey] {
				continue
			}
			edgeSeen[targetKey] = true
			node.Outbound = append(node.Outbound, targetKey)

			if seen[lk.Resolved] {
				res.CyclesSkipped = append(res.CyclesSkipped, TraverseStop{
					From:   doc.Path,
					Target: targetKey,
					Hop:    cur.hop + 1,
					Reason: "cycle",
				})
				continue
			}
			if cur.hop >= maxHops {
				res.HopLimitStopped = append(res.HopLimitStopped, TraverseStop{
					From:   doc.Path,
					Target: targetKey,
					Hop:    cur.hop + 1,
					Reason: "max_hops",
				})
				continue
			}
			if len(seen) >= maxPages {
				res.PageLimitStopped = append(res.PageLimitStopped, TraverseStop{
					From:   doc.Path,
					Target: targetKey,
					Hop:    cur.hop + 1,
					Reason: "max_pages",
				})
				continue
			}
			seen[lk.Resolved] = true
			queue = append(queue, queueItem{file: lk.Resolved, fragment: lk.Fragment, hop: cur.hop + 1})
		}

		res.Visited = append(res.Visited, node)
	}
	return res, nil
}

func filterOutboundLinks(links []Link, visitedCSV string, currentHop, maxHops int) (allowed []Link, skipped []TraverseStop) {
	visited := map[string]bool{}
	for _, item := range strings.Split(visitedCSV, ",") {
		k := strings.TrimSpace(item)
		if k != "" {
			visited[k] = true
		}
	}
	for _, lk := range links {
		if lk.Kind != "doc" {
			allowed = append(allowed, lk)
			continue
		}
		target := lk.Resolved
		if lk.Fragment != "" {
			target += "#" + lk.Fragment
		}
		if visited[lk.Resolved] || visited[target] {
			skipped = append(skipped, TraverseStop{Target: target, Hop: currentHop + 1, Reason: "cycle"})
			continue
		}
		if maxHops >= 0 && currentHop >= maxHops {
			skipped = append(skipped, TraverseStop{Target: target, Hop: currentHop + 1, Reason: fmt.Sprintf("max_hops(%d)", maxHops)})
			continue
		}
		allowed = append(allowed, lk)
	}
	return allowed, skipped
}
