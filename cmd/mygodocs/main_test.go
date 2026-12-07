package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTempDoc(t *testing.T, root, rel, body string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParseDocSkipsCodeFencesAndInlineCode(t *testing.T) {
	modDir := t.TempDir()
	docsDir := filepath.Join(modDir, "docs")
	writeTempDoc(t, modDir, "docs/a.md", strings.Join([]string{
		"---",
		"title: Front",
		"---",
		"# Alpha Guide",
		"",
		"Intro paragraph describing alpha.",
		"",
		"## Signals",
		"",
		"See [Beta](b.md#details) and inline `[fake](nope.md)` and [ext](https://example.com).",
		"",
		"```go",
		"# not a heading",
		"// [fake link](b.md)",
		"```",
		"",
		"### Deep Note",
		"",
		"Back to [self](#signals) and [example](../examples/demo).",
	}, "\n"))
	writeTempDoc(t, modDir, "docs/b.md", "# Beta\n\n## Details\n\nBack to [Alpha](a.md).\n")
	if err := os.MkdirAll(filepath.Join(modDir, "examples", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}

	idx, err := buildIndex("v1.0.0-beta.1", "en", "docs", modDir, docsDir)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := findDoc(&idx, "a.md")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Title != "Alpha Guide" {
		t.Fatalf("title = %q, want Alpha Guide", doc.Title)
	}
	if doc.Summary != "Intro paragraph describing alpha." {
		t.Fatalf("summary = %q", doc.Summary)
	}
	if len(doc.Headings) != 3 {
		t.Fatalf("headings = %+v, want 3", doc.Headings)
	}
	if len(doc.Links) != 4 {
		t.Fatalf("links = %+v, want 4", doc.Links)
	}
	if doc.Links[0].Kind != "doc" || doc.Links[0].Resolved != "b.md" || doc.Links[0].Fragment != "details" {
		t.Errorf("first link = %+v", doc.Links[0])
	}
	if doc.Links[1].Kind != "external" {
		t.Errorf("second link = %+v", doc.Links[1])
	}
	if doc.Links[2].Kind != "anchor" || doc.Links[2].Fragment != "signals" {
		t.Errorf("third link = %+v", doc.Links[2])
	}
	if doc.Links[3].Kind != "mod_dir" || doc.Links[3].Resolved != "examples/demo" {
		t.Errorf("fourth link = %+v", doc.Links[3])
	}
}

func TestReadSectionSlicesAndRespectsCodeFenceLimit(t *testing.T) {
	modDir := t.TempDir()
	docsDir := filepath.Join(modDir, "docs")
	codeLine := strings.Repeat("x", 80)
	var lines []string
	lines = append(lines, "# Guide", "", "## First", "Short first.", "", "## Second", "Intro line.", "", "```go")
	for range 40 {
		lines = append(lines, codeLine)
	}
	lines = append(lines, "```", "", "After fence.", "See [Other](other.md).", "", "## Third", "Third section.")
	writeTempDoc(t, modDir, "docs/guide.md", strings.Join(lines, "\n"))
	writeTempDoc(t, modDir, "docs/other.md", "# Other\n\nBody.\n")

	idx, err := buildIndex("v1.0.0-beta.1", "en", "docs", modDir, docsDir)
	if err != nil {
		t.Fatal(err)
	}

	first, err := readSection(&idx, "guide.md", "First", 8000, 0)
	if err != nil {
		t.Fatal(err)
	}
	if first.Truncated || !strings.Contains(first.Content, "Short first.") || strings.Contains(first.Content, "## Second") {
		t.Errorf("unexpected first slice: %+v", first)
	}
	if len(first.Links) != 0 {
		t.Errorf("first section should have 0 links, got %+v", first.Links)
	}

	capped, err := readSection(&idx, "guide.md", "second", 500, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !capped.Truncated || capped.NextOffset == 0 {
		t.Fatalf("expected truncated slice, got %+v", capped)
	}
	if strings.Count(capped.Content, "```")%2 != 0 {
		t.Errorf("unbalanced code fence after truncation:\n%s", capped.Content)
	}
	if len(capped.Links) != 1 || capped.Links[0].Resolved != "other.md" {
		t.Errorf("second section links = %+v", capped.Links)
	}
}

func TestTraverseDocsPreventsCyclesAndEnforcesMaxHops(t *testing.T) {
	modDir := t.TempDir()
	docsDir := filepath.Join(modDir, "docs")
	writeTempDoc(t, modDir, "docs/a.md", "# A\n\nSee [B](b.md).\n")
	writeTempDoc(t, modDir, "docs/b.md", "# B\n\nBack to [A](a.md) and forward to [C](c.md).\n")
	writeTempDoc(t, modDir, "docs/c.md", "# C\n\nForward to [D](d.md).\n")
	writeTempDoc(t, modDir, "docs/d.md", "# D\n\nEnd.\n")

	idx, err := buildIndex("v1.0.0-beta.1", "en", "docs", modDir, docsDir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := traverseDocs(&idx, "a.md", "", 2, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Visited) != 3 {
		t.Fatalf("visited = %+v, want 3 (a, b, c)", res.Visited)
	}
	if len(res.CyclesSkipped) != 1 || res.CyclesSkipped[0].From != "b.md" || res.CyclesSkipped[0].Target != "a.md" {
		t.Errorf("cycles = %+v, want b.md -> a.md", res.CyclesSkipped)
	}
	if len(res.HopLimitStopped) != 1 || res.HopLimitStopped[0].From != "c.md" || res.HopLimitStopped[0].Target != "d.md" {
		t.Errorf("hop limit stopped = %+v, want c.md -> d.md", res.HopLimitStopped)
	}
}

func TestVersionedCacheIsolation(t *testing.T) {
	base := t.TempDir()
	p0 := cacheFilePath(base, "v0.10.0", "en")
	p1 := cacheFilePath(base, "v1.0.0-beta.1", "en")
	p1zh := cacheFilePath(base, "v1.0.0-beta.1", "zh")
	if p0 == p1 || p1 == p1zh {
		t.Fatalf("cache paths collided: %q, %q, %q", p0, p1, p1zh)
	}
	idx := Index{Schema: indexSchemaVersion, Version: "v1.0.0-beta.1", Lang: "en", DocsDir: "/docs", Docs: []DocEntry{}}
	if _, err := writeIndexWithFallback(p1, "v1.0.0-beta.1", "en", &idx); err != nil {
		t.Fatal(err)
	}
	if _, ok := tryReadIndex(p1, "v1.0.0-beta.1", "en", "/docs"); !ok {
		t.Fatal("expected cache hit for matching version and docsDir")
	}
	if _, ok := tryReadIndex(p1, "v0.10.0", "en", "/docs"); ok {
		t.Fatal("expected cache miss for different version")
	}
}

func TestExpandMygoTarget(t *testing.T) {
	cases := map[string]string{
		"ui.Dialog":                      "github.com/egoist/mygo/ui.Dialog",
		"style.Padding":                  "github.com/egoist/mygo/style.Padding",
		"mygo":                           "github.com/egoist/mygo",
		"mygo.Window":                    "github.com/egoist/mygo.Window",
		"github.com/egoist/mygo/ui.Show": "github.com/egoist/mygo/ui.Show",
	}
	for in, want := range cases {
		if got := expandMygoTarget(in); got != want {
			t.Errorf("expandMygoTarget(%q) = %q, want %q", in, got, want)
		}
	}
}
