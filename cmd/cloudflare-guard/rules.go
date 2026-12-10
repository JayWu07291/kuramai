package main

import (
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
)

type CallKind string

const (
	CallShell                CallKind = "shell"
	CallCloudflareMCPExecute CallKind = "cloudflare-mcp-execute"
)

type Call struct {
	Kind       CallKind
	Command    string
	ProjectDir string
}

type Decision string

const (
	DecisionNone Decision = ""
	DecisionAsk  Decision = "ask"
)

const askReason = "可能修改雲端資源或觸及正式環境：非唯讀 Cloudflare／R2 操作、正式環境 kuramai 非唯讀子指令或缺少顯式 --env test（ADR-0015）。"

var (
	reLineContinuation = regexp.MustCompile(`\\\r?\n`)
	reQuotedHeredoc    = regexp.MustCompile(`<<-?\s*(?:'([A-Za-z_]\w*)'|"([A-Za-z_]\w*)")`)
	reWritesText       = regexp.MustCompile(`^\s*(cat\s+>>?\s*\S+|git\s+commit\b.*\s-F\s*-|gh\s.*\s(-F|--body-file)\s*-)\s*$`)
	reExecutor         = regexp.MustCompile(`(?m)(^|[\s;&|(` + "`" + `/\\-])(bash|sh|zsh|pwsh|powershell|eval|source|node|python3?|py|tsx|bun|deno|xargs|\.)(\.exe)?(\s|$)|(^|[\s;&|(])\.{1,2}/|\S\.sh(\s|$)`)
	reMessageArgs      = regexp.MustCompile(`(^|\s)(--message|--title|--body|--notes)(\s+|=)("(?:[^"\\]|\\.)*"|'[^']*')`)
	reGitCommit        = regexp.MustCompile(`\bgit\s+(-\S+\s+)*commit\b[^;&|\n]*`)
	reCommitMessage    = regexp.MustCompile(`(\s-m)(\s+|=)("(?:[^"\\]|\\.)*"|'[^']*')`)
	reSegmentSplit     = regexp.MustCompile(`[;&|\n()` + "`" + `]+`)
	reWord             = regexp.MustCompile(`(?:"[^"]*"|'[^']*'|[^\s"'])+`)
	reQuoted           = regexp.MustCompile(`"([^"]*)"|'([^']*)'`)
	reVersionSuffix    = regexp.MustCompile(`@[^@]*$`)
	reExtSuffix        = regexp.MustCompile(`(?i)\.(cmd|exe|ps1)$`)
)

func hasQuotedHeredocDelimiter(line string) (string, int, int, bool) {
	loc := reQuotedHeredoc.FindStringSubmatchIndex(line)
	if loc == nil {
		return "", 0, 0, false
	}
	start := loc[0]
	if start > 0 {
		prev := line[start-1]
		if prev == '<' || prev == '$' || prev == '(' || isIdentChar(prev) {
			return "", 0, 0, false
		}
	}
	if start+2 < len(line) && line[start+2] == '<' {
		return "", 0, 0, false
	}
	delim := ""
	if loc[2] >= 0 {
		delim = line[loc[2]:loc[3]]
	} else if loc[4] >= 0 {
		delim = line[loc[4]:loc[5]]
	}
	return delim, start, loc[1], true
}

func isIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func textHeredoc(line string) (string, bool) {
	delim, start, end, ok := hasQuotedHeredocDelimiter(line)
	if !ok {
		return "", false
	}
	prefix := line[:start]
	consumer := lastSplit(prefix)
	rest := line[end:]
	if !reWritesText.MatchString(consumer) || strings.ContainsAny(rest, "|<") {
		return "", false
	}
	return delim, true
}

func lastSplit(s string) string {
	best := 0
	for _, sep := range []string{"&&", "||", ";"} {
		if i := strings.LastIndex(s, sep); i >= 0 && i+len(sep) > best {
			best = i + len(sep)
		}
	}
	return s[best:]
}

func dropTextHeredocs(command string) string {
	lines := strings.Split(command, "\n")
	var kept []string
	for i := 0; i < len(lines); i++ {
		kept = append(kept, lines[i])
		delim, ok := textHeredoc(lines[i])
		if !ok {
			continue
		}
		for i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != delim {
			i++
		}
		i++
	}
	stripped := strings.Join(kept, "\n")
	if reExecutor.MatchString(stripped) {
		return command
	}
	return stripped
}

func dropMessages(command string) string {
	command = reGitCommit.ReplaceAllStringFunc(command, func(commit string) string {
		return replaceLiteralArgs(commit, reCommitMessage)
	})
	return replaceLiteralArgs(command, reMessageArgs)
}

func replaceLiteralArgs(s string, rx *regexp.Regexp) string {
	return rx.ReplaceAllStringFunc(s, func(m string) string {
		parts := rx.FindStringSubmatch(m)
		if len(parts) < 4 {
			return m
		}
		val := parts[len(parts)-1]
		if strings.Contains(val, "$(") || strings.Contains(val, "`") {
			return m
		}
		return strings.Join(parts[1:len(parts)-1], "") + "''"
	})
}

func segments(command string) []string {
	raw := reSegmentSplit.Split(command, -1)
	var out []string
	for _, s := range raw {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

func quotedCommands(command string) []string {
	matches := reQuoted.FindAllStringSubmatch(command, -1)
	var out []string
	for _, m := range matches {
		q := m[1]
		if q == "" {
			q = m[2]
		}
		if strings.ContainsAny(strings.TrimSpace(q), " \t\r\n") {
			out = append(out, q)
		}
	}
	return out
}

func words(segment string) []string {
	raw := reWord.FindAllString(segment, -1)
	var out []string
	for _, w := range raw {
		clean := strings.ReplaceAll(strings.ReplaceAll(w, `"`, ""), "'", "")
		for part := range strings.SplitSeq(clean, "=") {
			if part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

func baseName(w string) string {
	return path.Base(strings.ReplaceAll(w, `\`, "/"))
}

func programName(w string) string {
	name := baseName(w)
	name = reVersionSuffix.ReplaceAllString(name, "")
	name = reExtSuffix.ReplaceAllString(name, "")
	return strings.ToLower(name)
}

var (
	cfReadVerbs      = map[string]bool{"list": true, "get": true, "whoami": true, "version": true, "info": true}
	cfWriteVerbs     = map[string]bool{"create": true, "update": true, "delete": true, "edit": true, "put": true, "rm": true, "remove": true, "deploy": true, "rollback": true, "upload": true, "secret": true, "secrets": true, "restore": true, "rotate": true, "refresh": true, "revoke": true, "execute": true, "query": true, "raw": true, "apply": true, "lock": true, "unlock": true, "set": true, "make-reusable": true, "--remote": true}
	wranglerReads    = map[string]bool{"whoami": true, "--version": true, "-v": true}
	rcloneReads      = map[string]bool{"ls": true, "lsl": true, "lsd": true, "lsf": true, "lsjson": true, "size": true, "check": true, "hashsum": true, "md5sum": true, "sha1sum": true, "cat": true, "tree": true, "about": true, "listremotes": true, "version": true}
	awsS3Reads       = map[string]bool{"ls": true, "presign": true}
	kuramaiReadCmds  = map[string]bool{"list": true, "show": true, "get": true, "search": true, "balance": true, "balances": true, "summary": true, "status": true, "version": true, "help": true}
	kuramaiReadGroup = map[string]bool{"accounts": true, "categories": true, "category": true, "merchants": true, "tags": true, "snapshots": true}
	kuramaiWriteSubs = map[string]bool{"add": true, "new": true, "create": true, "edit": true, "update": true, "set": true, "delete": true, "rm": true, "remove": true, "archive": true, "unarchive": true, "rename": true, "restore": true, "clear": true, "reset": true}
)

func isHelpOrDryRun(ws []string) bool {
	return slices.Contains(ws, "--dry-run") || slices.Contains(ws, "--help") || slices.Contains(ws, "-h")
}

func decideCF(ws []string) Decision {
	if isHelpOrDryRun(ws) {
		return DecisionNone
	}
	for _, w := range ws {
		if cfWriteVerbs[strings.ToLower(w)] {
			return DecisionAsk
		}
	}
	for _, w := range ws {
		if cfReadVerbs[strings.ToLower(w)] {
			return DecisionNone
		}
	}
	return DecisionAsk
}

func decideWrangler(ws []string) Decision {
	if isHelpOrDryRun(ws) {
		return DecisionNone
	}
	for _, w := range ws {
		if wranglerReads[strings.ToLower(w)] {
			return DecisionNone
		}
	}
	return DecisionAsk
}

func decideAWSS3(ws []string, idx int) Decision {
	if isHelpOrDryRun(ws) {
		return DecisionNone
	}
	if idx+2 >= len(ws) {
		return DecisionAsk
	}
	service := strings.ToLower(ws[idx+1])
	action := strings.ToLower(ws[idx+2])
	switch service {
	case "s3":
		if awsS3Reads[action] {
			return DecisionNone
		}
		return DecisionAsk
	case "s3api":
		if strings.HasPrefix(action, "list-") || strings.HasPrefix(action, "get-") || strings.HasPrefix(action, "head-") {
			return DecisionNone
		}
		return DecisionAsk
	}
	return DecisionNone
}

func decideRclone(ws []string, idx int) Decision {
	if isHelpOrDryRun(ws) {
		return DecisionNone
	}
	for _, w := range ws[idx+1:] {
		if strings.HasPrefix(w, "-") {
			continue
		}
		if rcloneReads[strings.ToLower(w)] {
			return DecisionNone
		}
		return DecisionAsk
	}
	return DecisionAsk
}

func decideCurlR2(ws []string) Decision {
	if isHelpOrDryRun(ws) {
		return DecisionNone
	}
	touchesR2 := false
	for _, w := range ws {
		if strings.Contains(strings.ToLower(w), "r2.cloudflarestorage.com") {
			touchesR2 = true
			break
		}
	}
	if !touchesR2 {
		return DecisionNone
	}
	for i := 0; i < len(ws); i++ {
		w := ws[i]
		switch w {
		case "-T", "--upload-file", "-d", "--data", "--data-raw", "--data-binary", "--data-ascii", "--data-urlencode", "-F", "--form":
			return DecisionAsk
		case "-X", "--request":
			if i+1 >= len(ws) {
				return DecisionAsk
			}
			method := strings.ToUpper(ws[i+1])
			if method != "GET" && method != "HEAD" {
				return DecisionAsk
			}
		}
	}
	return DecisionNone
}

func kuramaiInvocation(ws []string) (int, bool) {
	for i, w := range ws {
		if programName(w) == "kuramai" {
			if i > 0 && programName(ws[i-1]) == "go" {
				continue
			}
			return i, true
		}
		if i >= 2 && programName(ws[i-2]) == "go" && ws[i-1] == "run" && strings.HasSuffix(strings.ReplaceAll(w, `\`, "/"), "/cmd/kuramai") {
			return i, true
		}
	}
	return -1, false
}

func isHelpOnly(ws []string) bool {
	for _, w := range ws {
		if w == "--help" || w == "-h" || w == "help" {
			return true
		}
	}
	return false
}

func decideKuramai(ws []string, idx int) Decision {
	args := ws[idx+1:]
	if isHelpOnly(args) {
		return DecisionNone
	}
	var envs []string
	var positionals []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--env" || a == "-env" {
			if i+1 < len(args) {
				envs = append(envs, strings.ToLower(args[i+1]))
				i++
			} else {
				envs = append(envs, "")
			}
			continue
		}
		if val, ok := strings.CutPrefix(a, "--env="); ok {
			envs = append(envs, strings.ToLower(val))
			continue
		}
		if val, ok := strings.CutPrefix(a, "-env="); ok {
			envs = append(envs, strings.ToLower(val))
			continue
		}
		if strings.HasPrefix(a, "-") {
			if len(positionals) == 0 {
				return DecisionAsk
			}
			continue
		}
		positionals = append(positionals, strings.ToLower(a))
	}
	isTestOnly := len(envs) > 0
	for _, e := range envs {
		if e != "test" {
			isTestOnly = false
			break
		}
	}
	if isTestOnly {
		return DecisionNone
	}
	if len(positionals) == 0 {
		return DecisionAsk
	}
	cmd := positionals[0]
	if kuramaiReadCmds[cmd] {
		return DecisionNone
	}
	if kuramaiReadGroup[cmd] {
		if len(positionals) == 1 {
			return DecisionNone
		}
		sub := positionals[1]
		if kuramaiWriteSubs[sub] {
			return DecisionAsk
		}
		if kuramaiReadCmds[sub] {
			return DecisionNone
		}
		return DecisionAsk
	}
	return DecisionAsk
}

var (
	reRepoSlug     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*/[A-Za-z0-9_.-]+$`)
	reSingleQuoted = regexp.MustCompile(`'[^']*'`)
	reJoinedLines  = regexp.MustCompile(`\S\\\r?\n\S`)
	reGitBashDrive = regexp.MustCompile(`^/([A-Za-z])(/|$)`)
	reAssignment   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	reShellSyntax  = regexp.MustCompile("[$`()<>;|&!{}]")
	ghRepoCommands = map[string]bool{
		"issue": true, "pr": true, "repo": true, "run": true, "search": true, "label": true, "release": true, "workflow": true,
	}
)

func shellInert(token string) bool {
	return token != "" && !reShellSyntax.MatchString(token)
}

func joinsWords(command string) bool {
	text := reSingleQuoted.ReplaceAllString(command, "''")
	return strings.Contains(text, "`") || reJoinedLines.MatchString(text)
}

func unquoted(token string) string { return strings.Trim(token, `"'`) }

func normalizedPath(p string) string {
	p = strings.ReplaceAll(unquoted(p), `\`, "/")
	p = reGitBashDrive.ReplaceAllString(p, "$1:/")
	return strings.ToLower(strings.TrimRight(p, "/"))
}

func isRepoRoot(token, projectDir string) bool {
	return projectDir != "" && shellInert(token) && normalizedPath(token) == normalizedPath(projectDir)
}

func withoutRepoArgs(segment, projectDir string) string {
	tokens := reWord.FindAllString(segment, -1)
	start := 0
	for start < len(tokens) && reAssignment.MatchString(tokens[start]) {
		start++
	}
	if start == len(tokens) || !shellInert(tokens[start]) {
		return segment
	}
	drop := map[int]bool{}
	switch programName(tokens[start]) {
	case "cd", "pushd":
		dropDirectory(tokens, start+1, projectDir, drop)
	case "git":
		dropGitDirectories(tokens, start+1, projectDir, drop)
	case "gh":
		dropGhRepo(tokens, start+1, drop)
	}
	if len(drop) == 0 {
		return segment
	}
	kept := make([]string, 0, len(tokens))
	for i, t := range tokens {
		if !drop[i] {
			kept = append(kept, t)
		}
	}
	return strings.Join(kept, " ")
}

func dropDirectory(tokens []string, i int, projectDir string, drop map[int]bool) {
	for i < len(tokens) && (tokens[i] == "-L" || tokens[i] == "-P" || tokens[i] == "--") {
		i++
	}
	if i < len(tokens) && isRepoRoot(tokens[i], projectDir) {
		drop[i] = true
	}
}

func dropGitDirectories(tokens []string, i int, projectDir string, drop map[int]bool) {
	found := map[int]bool{}
	for ; i < len(tokens) && strings.HasPrefix(tokens[i], "-"); i++ {
		switch {
		case tokens[i] == "-C" && i+1 < len(tokens) && isRepoRoot(tokens[i+1], projectDir):
			found[i+1] = true
			i++
		case strings.HasPrefix(tokens[i], "-C") && isRepoRoot(tokens[i][2:], projectDir):
			found[i] = true
		case tokens[i] == "--no-pager" || tokens[i] == "-P":
		default:
			return
		}
	}
	maps.Copy(drop, found)
}

func dropGhRepo(tokens []string, i int, drop map[int]bool) {
	if i >= len(tokens) || !ghRepoCommands[tokens[i]] {
		return
	}
	for i++; i < len(tokens); i++ {
		t := tokens[i]
		switch {
		case (t == "-R" || t == "--repo") && i+1 < len(tokens):
			if isRepoSlug(tokens[i+1]) {
				drop[i], drop[i+1] = true, true
			}
			i++
		case strings.HasPrefix(t, "--repo=") && isRepoSlug(strings.TrimPrefix(t, "--repo=")):
			drop[i] = true
		}
	}
}

func isRepoSlug(token string) bool {
	return shellInert(token) && reRepoSlug.MatchString(unquoted(token))
}

func decideSegment(segment, projectDir string) Decision {
	ws := words(withoutRepoArgs(segment, projectDir))
	if len(ws) == 0 {
		return DecisionNone
	}
	for i, w := range ws {
		switch programName(w) {
		case "cf":
			if decideCF(ws) == DecisionAsk {
				return DecisionAsk
			}
		case "wrangler":
			if decideWrangler(ws) == DecisionAsk {
				return DecisionAsk
			}
		case "aws":
			if decideAWSS3(ws, i) == DecisionAsk {
				return DecisionAsk
			}
		case "rclone":
			if decideRclone(ws, i) == DecisionAsk {
				return DecisionAsk
			}
		case "curl":
			if decideCurlR2(ws) == DecisionAsk {
				return DecisionAsk
			}
		}
	}
	if idx, ok := kuramaiInvocation(ws); ok {
		return decideKuramai(ws, idx)
	}
	return DecisionNone
}

func decideCommand(command, projectDir string) Decision {
	for _, q := range quotedCommands(command) {
		if isRepoRoot(q, projectDir) {
			continue
		}
		if decideCommand(q, projectDir) == DecisionAsk {
			return DecisionAsk
		}
	}
	for _, seg := range segments(command) {
		if decideSegment(seg, projectDir) == DecisionAsk {
			return DecisionAsk
		}
	}
	return DecisionNone
}

func Decide(call Call) Decision {
	if call.Kind == CallCloudflareMCPExecute {
		return DecisionAsk
	}
	text := dropMessages(dropTextHeredocs(call.Command))
	projectDir := call.ProjectDir
	if joinsWords(text) {
		projectDir = ""
	}
	text = reLineContinuation.ReplaceAllString(text, " ")
	return decideCommand(text, projectDir)
}
