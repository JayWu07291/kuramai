package main

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const indexSchemaVersion = 1

type Heading struct {
	Level int    `json:"level"`
	Title string `json:"title"`
	Slug  string `json:"slug"`
	Line  int    `json:"line"`
}

type Link struct {
	Text     string `json:"text"`
	Raw      string `json:"raw"`
	Kind     string `json:"kind"`
	Resolved string `json:"resolved,omitempty"`
	Fragment string `json:"fragment,omitempty"`
	Line     int    `json:"line"`
}

type DocEntry struct {
	Path     string    `json:"path"`
	Title    string    `json:"title"`
	Summary  string    `json:"summary"`
	Chars    int       `json:"chars"`
	Lines    int       `json:"lines"`
	Headings []Heading `json:"headings"`
	Links    []Link    `json:"links"`
}

type Index struct {
	Schema  int        `json:"schema"`
	Version string     `json:"version"`
	Lang    string     `json:"lang"`
	Subdir  string     `json:"subdir"`
	ModDir  string     `json:"mod_dir"`
	DocsDir string     `json:"docs_dir"`
	Docs    []DocEntry `json:"docs"`
}

var (
	headingRe = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*#*\s*$`)
	fenceRe   = regexp.MustCompile(`^\s*(` + "`{3,}|~{3,})" + `(.*)$`)
	linkRe    = regexp.MustCompile(`(!?)\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
	mdCodeRe  = regexp.MustCompile("`([^`]*)`")
	mdLinkRe  = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
)

func stripInlineCode(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	n := len(s)
	for i := 0; i < n; {
		if s[i] == '`' {
			j := i
			for j < n && s[j] == '`' {
				j++
			}
			ticks := s[i:j]
			if idx := strings.Index(s[j:], ticks); idx >= 0 {
				i = j + idx + len(ticks)
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func slugify(s string) string {
	s = mdCodeRe.ReplaceAllString(s, "$1")
	s = mdLinkRe.ReplaceAllString(s, "$1")
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
			b.WriteRune(r)
			prevDash = false
		case unicode.IsSpace(r) || r == '-':
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	return strings.TrimRight(b.String(), "-")
}

func resolveLink(modDir, docsDir, relFile, raw string) (kind, resolved, frag string) {
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "mailto:") || strings.HasPrefix(raw, "tel:") {
		return "external", "", ""
	}
	if strings.HasPrefix(raw, "#") {
		return "anchor", relFile, strings.TrimPrefix(raw, "#")
	}
	pathPart := raw
	if idx := strings.IndexByte(raw, '#'); idx >= 0 {
		pathPart = raw[:idx]
		frag = raw[idx+1:]
	}
	if idx := strings.IndexByte(pathPart, '?'); idx >= 0 {
		pathPart = pathPart[:idx]
	}

	var candidates []string
	if strings.HasPrefix(pathPart, "/") {
		stripped := strings.TrimLeft(pathPart, "/")
		candidates = []string{
			filepath.Join(docsDir, filepath.FromSlash(stripped)),
			filepath.Join(docsDir, filepath.FromSlash(stripped+".md")),
			filepath.Join(docsDir, filepath.FromSlash(stripped), "index.md"),
			filepath.Join(docsDir, filepath.FromSlash(stripped), "README.md"),
			filepath.Join(modDir, filepath.FromSlash(stripped)),
			filepath.Join(modDir, filepath.FromSlash(stripped+".md")),
		}
	} else {
		base := filepath.Dir(filepath.Join(docsDir, filepath.FromSlash(relFile)))
		candidates = []string{
			filepath.Join(base, filepath.FromSlash(pathPart)),
			filepath.Join(base, filepath.FromSlash(pathPart+".md")),
			filepath.Join(base, filepath.FromSlash(pathPart), "index.md"),
			filepath.Join(base, filepath.FromSlash(pathPart), "README.md"),
		}
	}

	docsClean := filepath.Clean(docsDir)
	modClean := filepath.Clean(modDir)
	for _, c := range candidates {
		c = filepath.Clean(c)
		info, err := os.Stat(c)
		if err != nil {
			continue
		}
		if rel, err := filepath.Rel(docsClean, c); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			if info.IsDir() {
				return "doc_dir", filepath.ToSlash(rel), frag
			}
			return "doc", filepath.ToSlash(rel), frag
		}
		if rel, err := filepath.Rel(modClean, c); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			if info.IsDir() {
				return "mod_dir", filepath.ToSlash(rel), frag
			}
			return "mod_file", filepath.ToSlash(rel), frag
		}
	}
	return "unresolved", "", frag
}

func parseDoc(modDir, docsDir, fullPath, rel string) (DocEntry, error) {
	data, err := os.ReadFile(fullPath)
	if err != nil {
		return DocEntry{}, err
	}
	content := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(content, "\n")
	startIdx := 0
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		for j := 1; j < len(lines); j++ {
			t := strings.TrimSpace(lines[j])
			if t == "---" || t == "..." {
				startIdx = j + 1
				break
			}
		}
	}

	entry := DocEntry{
		Path:     rel,
		Chars:    utf8.RuneCountInString(content),
		Lines:    len(lines),
		Headings: []Heading{},
		Links:    []Link{},
	}

	inFence := false
	var fenceChar byte
	fenceLen := 0
	for i := startIdx; i < len(lines); i++ {
		line := lines[i]
		lineNo := i + 1
		if m := fenceRe.FindStringSubmatch(line); m != nil {
			marker := m[1]
			if !inFence {
				inFence = true
				fenceChar = marker[0]
				fenceLen = len(marker)
				continue
			}
			if marker[0] == fenceChar && len(marker) >= fenceLen && strings.TrimSpace(m[2]) == "" {
				inFence = false
				continue
			}
		}
		if inFence {
			continue
		}
		if m := headingRe.FindStringSubmatch(line); m != nil {
			lvl := len(m[1])
			title := strings.TrimSpace(m[2])
			if lvl == 1 && entry.Title == "" {
				entry.Title = title
			}
			entry.Headings = append(entry.Headings, Heading{
				Level: lvl,
				Title: title,
				Slug:  slugify(title),
				Line:  lineNo,
			})
			continue
		}
		clean := stripInlineCode(line)
		for _, lm := range linkRe.FindAllStringSubmatch(clean, -1) {
			if lm[1] == "!" {
				continue
			}
			kind, resolved, frag := resolveLink(modDir, docsDir, rel, lm[3])
			entry.Links = append(entry.Links, Link{
				Text:     lm[2],
				Raw:      lm[3],
				Kind:     kind,
				Resolved: resolved,
				Fragment: frag,
				Line:     lineNo,
			})
		}
	}

	entry.Summary = extractSummary(lines[startIdx:])
	if entry.Title == "" {
		entry.Title = rel
	}
	return entry, nil
}

func extractSummary(lines []string) string {
	inFence := false
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence || t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, ">") || strings.HasPrefix(t, "<") {
			continue
		}
		return truncateRunes(t, 120)
	}
	return ""
}

func truncateRunes(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	var b strings.Builder
	count := 0
	for _, r := range s {
		if count >= maxRunes {
			break
		}
		b.WriteRune(r)
		count++
	}
	return b.String()
}

func buildIndex(version, lang, subdir, modDir, docsDir string) (Index, error) {
	var files []string
	err := filepath.WalkDir(docsDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() && strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return Index{}, err
	}
	sort.Strings(files)

	idx := Index{
		Schema:  indexSchemaVersion,
		Version: version,
		Lang:    lang,
		Subdir:  subdir,
		ModDir:  modDir,
		DocsDir: docsDir,
		Docs:    make([]DocEntry, 0, len(files)),
	}
	for _, f := range files {
		rel, err := filepath.Rel(docsDir, f)
		if err != nil {
			return Index{}, err
		}
		entry, err := parseDoc(modDir, docsDir, f, filepath.ToSlash(rel))
		if err != nil {
			return Index{}, err
		}
		idx.Docs = append(idx.Docs, entry)
	}
	return idx, nil
}

type SectionSlice struct {
	File          string    `json:"file"`
	Section       string    `json:"section"`
	Slug          string    `json:"slug"`
	StartLine     int       `json:"start_line"`
	EndLine       int       `json:"end_line"`
	TotalChars    int       `json:"total_chars"`
	Offset        int       `json:"offset"`
	ReturnedChars int       `json:"returned_chars"`
	Truncated     bool      `json:"truncated"`
	NextOffset    int       `json:"next_offset,omitempty"`
	Content       string    `json:"content"`
	Subsections   []Heading `json:"subsections,omitempty"`
	Links         []Link    `json:"links"`
}

func findDoc(idx *Index, file string) (*DocEntry, error) {
	want := filepath.ToSlash(strings.TrimPrefix(strings.TrimSpace(file), "./"))
	for i := range idx.Docs {
		if idx.Docs[i].Path == want {
			return &idx.Docs[i], nil
		}
	}
	if !strings.HasSuffix(want, ".md") {
		withExt := want + ".md"
		for i := range idx.Docs {
			if idx.Docs[i].Path == withExt {
				return &idx.Docs[i], nil
			}
		}
	}
	return nil, fmt.Errorf("doc not found: %s", file)
}

func matchHeadingIndex(doc *DocEntry, query string) (int, error) {
	q := strings.TrimSpace(strings.TrimPrefix(query, "#"))
	if q == "" {
		return -1, nil
	}
	qLower := strings.ToLower(q)
	qSlug := slugify(q)
	for i, h := range doc.Headings {
		if h.Slug == qLower || h.Slug == qSlug || strings.EqualFold(h.Title, q) {
			return i, nil
		}
	}
	for i, h := range doc.Headings {
		if strings.Contains(strings.ToLower(h.Title), qLower) || (qSlug != "" && strings.Contains(h.Slug, qSlug)) {
			return i, nil
		}
	}
	return -1, fmt.Errorf("section %q not found in %s", query, doc.Path)
}

func readSection(idx *Index, file, section string, maxChars, offset int) (SectionSlice, error) {
	doc, err := findDoc(idx, file)
	if err != nil {
		return SectionSlice{}, err
	}
	fullPath := filepath.Join(idx.DocsDir, filepath.FromSlash(doc.Path))
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		return SectionSlice{}, err
	}
	content := strings.ReplaceAll(string(raw), "\r\n", "\n")
	lines := strings.Split(content, "\n")

	startLine := 1
	endLine := len(lines)
	secTitle := doc.Title
	secSlug := ""
	var subsecs []Heading

	if strings.TrimSpace(section) != "" {
		hi, err := matchHeadingIndex(doc, section)
		if err != nil {
			return SectionSlice{}, err
		}
		h := doc.Headings[hi]
		startLine = h.Line
		secTitle = h.Title
		secSlug = h.Slug
		for j := hi + 1; j < len(doc.Headings); j++ {
			if doc.Headings[j].Level <= h.Level {
				endLine = doc.Headings[j].Line - 1
				break
			}
			subsecs = append(subsecs, doc.Headings[j])
		}
	} else {
		for _, h := range doc.Headings {
			if h.Level >= 2 {
				subsecs = append(subsecs, h)
			}
		}
	}

	if startLine < 1 {
		startLine = 1
	}
	if endLine > len(lines) {
		endLine = len(lines)
	}
	sectionText := strings.Join(lines[startLine-1:endLine], "\n")

	var links []Link
	for _, lk := range doc.Links {
		if lk.Line >= startLine && lk.Line <= endLine {
			links = append(links, lk)
		}
	}
	if links == nil {
		links = []Link{}
	}

	sliced, totalRunes, returnedRunes, truncated, nextOffset := sliceFenceAware(sectionText, offset, maxChars, 1500)
	return SectionSlice{
		File:          doc.Path,
		Section:       secTitle,
		Slug:          secSlug,
		StartLine:     startLine,
		EndLine:       endLine,
		TotalChars:    totalRunes,
		Offset:        offset,
		ReturnedChars: returnedRunes,
		Truncated:     truncated,
		NextOffset:    nextOffset,
		Content:       sliced,
		Subsections:   subsecs,
		Links:         links,
	}, nil
}

func sliceFenceAware(text string, offset, maxChars, grace int) (out string, totalRunes, returnedRunes int, truncated bool, nextOffset int) {
	runes := []rune(text)
	totalRunes = len(runes)
	if offset < 0 {
		offset = 0
	}
	if offset >= totalRunes {
		return "", totalRunes, 0, false, 0
	}
	rem := string(runes[offset:])
	remRunes := len(runes) - offset
	if maxChars <= 0 || remRunes <= maxChars {
		return rem, totalRunes, remRunes, false, 0
	}

	scanner := bufio.NewScanner(strings.NewReader(rem))
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var b strings.Builder
	consumed := 0
	inFence := false
	fenceMarker := ""
	hardLimit := maxChars + grace

	for scanner.Scan() {
		line := scanner.Text()
		lineRunes := utf8.RuneCountInString(line) + 1
		nextInFence := inFence
		nextMarker := fenceMarker
		if m := fenceRe.FindStringSubmatch(line); m != nil {
			mk := m[1]
			if !inFence {
				nextInFence = true
				nextMarker = mk
			} else if mk[0] == fenceMarker[0] && len(mk) >= len(fenceMarker) && strings.TrimSpace(m[2]) == "" {
				nextInFence = false
				nextMarker = ""
			}
		}

		if consumed > 0 && consumed+lineRunes > maxChars {
			if !inFence {
				break
			}
			if consumed+lineRunes > hardLimit {
				break
			}
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(line)
		consumed += lineRunes
		inFence = nextInFence
		fenceMarker = nextMarker
		if !inFence && consumed >= maxChars {
			break
		}
	}

	result := b.String()
	if result == "" {
		cut := min(maxChars, remRunes)
		result = string(runes[offset : offset+cut])
		consumed = cut
	}
	if inFence && fenceMarker != "" {
		result += "\n" + fenceMarker
	}
	nextPos := min(offset+consumed, totalRunes)
	return result, totalRunes, utf8.RuneCountInString(result), nextPos < totalRunes, nextPos
}
