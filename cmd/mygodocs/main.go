package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		printUsage()
		return nil
	}
	switch args[0] {
	case "outline":
		return runOutline(args[1:])
	case "read":
		return runRead(args[1:])
	case "follow":
		return runFollow(args[1:])
	case "doc":
		return runGoDoc(args[1:])
	case "warmup":
		return runWarmup(args[1:])
	case "info":
		return runInfo(args[1:])
	case "-h", "--help", "help":
		printUsage()
		return nil
	default:
		return fmt.Errorf("unknown subcommand %q (expected outline, read, follow, doc, warmup, info)", args[0])
	}
}

func printUsage() {
	fmt.Println(`mygodocs - version-synced local MyGo documentation reader

Usage:
  mygodocs outline [--depth 2] [--prefix ui/] [--filter kw] [--no-summary] [--lang en|zh] [--version ver] [--json]
  mygodocs read --file <path> [--section <heading|slug>] [--max-chars 8000] [--offset 0] [--visited a.md,b.md] [--hop 0] [--max-hops 2] [--lang en|zh] [--version ver] [--json]
  mygodocs follow --file <path> [--section <heading|slug>] [--max-hops 2] [--max-pages 8] [--lang en|zh] [--version ver] [--json]
  mygodocs doc <symbol-or-pkg>
  mygodocs warmup [--rebuild] [--lang en|zh] [--version ver]
  mygodocs info [--lang en|zh] [--version ver] [--json]`)
}

func runOutline(args []string) error {
	fs := flag.NewFlagSet("outline", flag.ContinueOnError)
	depth := fs.Int("depth", 2, "heading depth to include (1-4)")
	prefix := fs.String("prefix", "", "filter doc path by prefix")
	filter := fs.String("filter", "", "case-insensitive substring filter")
	noSummary := fs.Bool("no-summary", false, "omit one-line summary")
	lang := fs.String("lang", "en", "docs language: en or zh")
	version := fs.String("version", "", "explicit mygo version (defaults to go.mod)")
	rebuild := fs.Bool("rebuild", false, "force index cache rebuild")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	idx, src, err := loadOrBuildIndex(*version, *lang, *rebuild)
	if err != nil {
		return err
	}
	wantPrefix := strings.TrimPrefix(strings.ReplaceAll(*prefix, "\\", "/"), "./")
	wantFilter := strings.ToLower(strings.TrimSpace(*filter))
	maxDepth := min(max(*depth, 1), 4)

	type outlineItem struct {
		Path     string    `json:"path"`
		Title    string    `json:"title"`
		Summary  string    `json:"summary,omitempty"`
		Chars    int       `json:"chars"`
		Headings []Heading `json:"headings"`
	}
	var items []outlineItem
	for _, d := range idx.Docs {
		if wantPrefix != "" && !strings.HasPrefix(d.Path, wantPrefix) {
			continue
		}
		if wantFilter != "" && !docMatchesFilter(d, wantFilter) {
			continue
		}
		var hs []Heading
		for _, h := range d.Headings {
			if h.Level >= 2 && h.Level <= maxDepth {
				hs = append(hs, h)
			}
		}
		sum := d.Summary
		if *noSummary {
			sum = ""
		}
		items = append(items, outlineItem{
			Path:     d.Path,
			Title:    d.Title,
			Summary:  sum,
			Chars:    d.Chars,
			Headings: hs,
		})
	}

	if *asJSON {
		return writeJSON(map[string]any{
			"version": src.Version,
			"lang":    src.Lang,
			"docs":    items,
		})
	}

	fmt.Printf("mygo %s (%s, %d/%d files)\n", src.Version, src.Subdir, len(items), len(idx.Docs))
	for _, item := range items {
		if item.Summary != "" {
			fmt.Printf("%s | %s — %s\n", item.Path, item.Title, item.Summary)
		} else {
			fmt.Printf("%s | %s\n", item.Path, item.Title)
		}
		for _, h := range item.Headings {
			fmt.Printf("%s%s %s [#%s]\n", strings.Repeat("  ", h.Level-1), strings.Repeat("#", h.Level), h.Title, h.Slug)
		}
	}
	return nil
}

func docMatchesFilter(d DocEntry, kw string) bool {
	if strings.Contains(strings.ToLower(d.Path), kw) || strings.Contains(strings.ToLower(d.Title), kw) || strings.Contains(strings.ToLower(d.Summary), kw) {
		return true
	}
	for _, h := range d.Headings {
		if strings.Contains(strings.ToLower(h.Title), kw) || strings.Contains(h.Slug, kw) {
			return true
		}
	}
	return false
}

func runRead(args []string) error {
	fs := flag.NewFlagSet("read", flag.ContinueOnError)
	file := fs.String("file", "", "relative doc path (e.g. ui/migration.md)")
	section := fs.String("section", "", "heading title or slug")
	maxChars := fs.Int("max-chars", 8000, "maximum characters to return")
	offset := fs.Int("offset", 0, "character offset for paginated section read")
	visited := fs.String("visited", "", "comma-separated visited doc paths for cycle skipping")
	hop := fs.Int("hop", 0, "current traversal hop depth")
	maxHops := fs.Int("max-hops", 2, "maximum cross-page hops allowed")
	lang := fs.String("lang", "en", "docs language: en or zh")
	version := fs.String("version", "", "explicit mygo version (defaults to go.mod)")
	rebuild := fs.Bool("rebuild", false, "force index cache rebuild")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*file) == "" {
		return fmt.Errorf("--file is required")
	}
	idx, src, err := loadOrBuildIndex(*version, *lang, *rebuild)
	if err != nil {
		return err
	}
	slice, err := readSection(idx, *file, *section, *maxChars, *offset)
	if err != nil {
		return err
	}

	visitedList := slice.File
	if strings.TrimSpace(*visited) != "" {
		visitedList = *visited + "," + slice.File
	}
	allowed, skipped := filterOutboundLinks(slice.Links, visitedList, *hop, *maxHops)

	if *asJSON {
		return writeJSON(map[string]any{
			"version":       src.Version,
			"lang":          src.Lang,
			"source_path":   src.Subdir + "/" + slice.File,
			"slice":         slice,
			"allowed_links": allowed,
			"skipped_links": skipped,
		})
	}

	fmt.Printf("SOURCE: mygo@%s %s/%s:%d-%d (%s)\n", src.Version, src.Subdir, slice.File, slice.StartLine, slice.EndLine, slice.Section)
	fmt.Printf("CHARS: %d/%d (offset=%d, truncated=%v)\n\n", slice.ReturnedChars, slice.TotalChars, slice.Offset, slice.Truncated)
	fmt.Println(slice.Content)
	if slice.Truncated {
		fmt.Printf("\n[TRUNCATED: use --offset %d to continue", slice.NextOffset)
		if len(slice.Subsections) > 0 {
			var names []string
			for _, sub := range slice.Subsections {
				names = append(names, sub.Slug)
			}
			fmt.Printf(", or narrow with --section (%s)", strings.Join(names, ", "))
		}
		fmt.Println("]")
	}
	if len(allowed) > 0 {
		fmt.Println("\nOUTBOUND_LINKS:")
		for _, lk := range allowed {
			switch lk.Kind {
			case "doc":
				target := lk.Resolved
				if lk.Fragment != "" {
					target += "#" + lk.Fragment
				}
				fmt.Printf("  - [doc] %s -> %s\n", lk.Text, target)
			case "anchor":
				fmt.Printf("  - [anchor] %s -> #%s\n", lk.Text, lk.Fragment)
			case "mod_file", "mod_dir":
				fmt.Printf("  - [%s] %s -> %s\n", lk.Kind, lk.Text, lk.Resolved)
			case "external":
				fmt.Printf("  - [external] %s -> %s\n", lk.Text, lk.Raw)
			default:
				fmt.Printf("  - [unresolved] %s -> %s\n", lk.Text, lk.Raw)
			}
		}
	}
	if len(skipped) > 0 {
		fmt.Println("\nSKIPPED_LINKS:")
		for _, st := range skipped {
			fmt.Printf("  - %s (%s)\n", st.Target, st.Reason)
		}
	}
	return nil
}

func runFollow(args []string) error {
	fs := flag.NewFlagSet("follow", flag.ContinueOnError)
	file := fs.String("file", "", "starting relative doc path")
	section := fs.String("section", "", "optional starting heading or slug")
	maxHops := fs.Int("max-hops", 2, "maximum cross-page hops (0-5)")
	maxPages := fs.Int("max-pages", 8, "maximum pages to visit")
	lang := fs.String("lang", "en", "docs language: en or zh")
	version := fs.String("version", "", "explicit mygo version (defaults to go.mod)")
	rebuild := fs.Bool("rebuild", false, "force index cache rebuild")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*file) == "" {
		return fmt.Errorf("--file is required")
	}
	idx, _, err := loadOrBuildIndex(*version, *lang, *rebuild)
	if err != nil {
		return err
	}
	res, err := traverseDocs(idx, *file, *section, *maxHops, *maxPages)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(res)
	}
	fmt.Printf("FOLLOW: mygo@%s (%s) start=%s max_hops=%d max_pages=%d\n", res.Version, res.Lang, res.StartFile, res.MaxHops, res.MaxPages)
	fmt.Printf("VISITED (%d):\n", len(res.Visited))
	for _, n := range res.Visited {
		loc := n.File
		if n.Section != "" {
			loc += "#" + n.Section
		}
		fmt.Printf("  [hop %d] %s | %s\n", n.Hop, loc, n.Title)
	}
	if len(res.CyclesSkipped) > 0 {
		fmt.Printf("CYCLES_SKIPPED (%d):\n", len(res.CyclesSkipped))
		for _, c := range res.CyclesSkipped {
			fmt.Printf("  - %s -> %s (hop %d)\n", c.From, c.Target, c.Hop)
		}
	}
	if len(res.HopLimitStopped) > 0 {
		fmt.Printf("HOP_LIMIT_STOPPED (%d):\n", len(res.HopLimitStopped))
		for _, c := range res.HopLimitStopped {
			fmt.Printf("  - %s -> %s (hop %d > %d)\n", c.From, c.Target, c.Hop, res.MaxHops)
		}
	}
	if len(res.PageLimitStopped) > 0 {
		fmt.Printf("PAGE_LIMIT_STOPPED (%d):\n", len(res.PageLimitStopped))
		for _, c := range res.PageLimitStopped {
			fmt.Printf("  - %s -> %s\n", c.From, c.Target)
		}
	}
	return nil
}

func runGoDoc(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: mygodocs doc <symbol-or-package> (e.g. ui.Dialog, style.Padding, mygo.Window)")
	}
	target := expandMygoTarget(args[0])
	cmdArgs := append([]string{"doc", target}, args[1:]...)
	cmd := exec.Command("go", cmdArgs...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func expandMygoTarget(arg string) string {
	if strings.HasPrefix(arg, mygoModule) {
		return arg
	}
	if arg == "mygo" {
		return mygoModule
	}
	if strings.HasPrefix(arg, "mygo.") {
		return mygoModule + "." + strings.TrimPrefix(arg, "mygo.")
	}
	return mygoModule + "/" + strings.TrimPrefix(arg, "/")
}

func runWarmup(args []string) error {
	fs := flag.NewFlagSet("warmup", flag.ContinueOnError)
	lang := fs.String("lang", "en", "docs language: en or zh")
	version := fs.String("version", "", "explicit mygo version (defaults to go.mod)")
	rebuild := fs.Bool("rebuild", true, "rebuild index cache")
	if err := fs.Parse(args); err != nil {
		return err
	}
	idx, src, err := loadOrBuildIndex(*version, *lang, *rebuild)
	if err != nil {
		return err
	}
	headings, links := countIndexStats(idx)
	fmt.Printf("mygodocs warmup ok: version=%s lang=%s files=%d headings=%d links=%d cache=%s\n",
		src.Version, src.Lang, len(idx.Docs), headings, links, src.CacheFile)
	return nil
}

func runInfo(args []string) error {
	fs := flag.NewFlagSet("info", flag.ContinueOnError)
	lang := fs.String("lang", "en", "docs language: en or zh")
	version := fs.String("version", "", "explicit mygo version (defaults to go.mod)")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	idx, src, err := loadOrBuildIndex(*version, *lang, false)
	if err != nil {
		return err
	}
	headings, links := countIndexStats(idx)
	info := map[string]any{
		"version":    src.Version,
		"lang":       src.Lang,
		"subdir":     src.Subdir,
		"origin":     src.Origin,
		"mod_dir":    src.ModDir,
		"docs_dir":   src.DocsDir,
		"cache_file": src.CacheFile,
		"cache_hit":  src.CacheHit,
		"files":      len(idx.Docs),
		"headings":   headings,
		"links":      links,
	}
	if *asJSON {
		return writeJSON(info)
	}
	fmt.Printf("version:    %s\nlang:       %s (%s)\norigin:     %s\nmod_dir:    %s\ndocs_dir:   %s\ncache_file: %s (hit=%v)\nstats:      %d files, %d headings, %d links\n",
		src.Version, src.Lang, src.Subdir, src.Origin, src.ModDir, src.DocsDir, src.CacheFile, src.CacheHit, len(idx.Docs), headings, links)
	return nil
}

func countIndexStats(idx *Index) (headings, links int) {
	for _, d := range idx.Docs {
		headings += len(d.Headings)
		links += len(d.Links)
	}
	return headings, links
}

func writeJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}
