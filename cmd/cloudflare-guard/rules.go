package main

import (
	"cmp"
	"os"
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

const curlValueFlags = "TdFXoHuAbcemwxKrCyYzEQtPDUh"

const askReason = "可能修改雲端資源或觸及正式環境：非唯讀 Cloudflare／R2 操作、正式環境 kuramai 非唯讀子指令或缺少顯式 --env test。"

var (
	reQuotedHeredoc = regexp.MustCompile(`<<-?\s*(?:'([A-Za-z_]\w*)'|"([A-Za-z_]\w*)")`)
	reWritesText    = regexp.MustCompile(`^\s*(cat\s+>>?\s*\S+|git\s+commit\b.*\s-F\s*-|(?:gh|src)\s.*\s(-F|--body-file)\s*-)\s*$`)
	reExecutor      = regexp.MustCompile(`(?m)(^|[\s;&|(` + "`" + `/\\-])(bash|sh|zsh|pwsh|powershell|eval|source|node|python3?|py|tsx|bun|deno|xargs|\.)(\.exe)?(\s|$)|(^|[\s;&|(])\.{1,2}/|\S\.sh(\s|$)`)
	reMessageArgs   = regexp.MustCompile(`(^|\s)(--message|--title|--body|--notes)(\s+|=)("(?:[^"\\]|\\.)*"|'[^']*')`)
	reGitCommit     = regexp.MustCompile(`\bgit\s+(-\S+\s+)*commit\b[^;&|\n]*`)
	reCommitMessage = regexp.MustCompile(`(\s-m)(\s+|=)("(?:[^"\\]|\\.)*"|'[^']*')`)
	reVersionSuffix = regexp.MustCompile(`@[^@]*$`)
	reExtSuffix     = regexp.MustCompile(`(?i)\.(cmd|exe|ps1)$`)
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
	cfReadVerbs       = map[string]bool{"list": true, "get": true, "whoami": true, "version": true, "info": true}
	cfWriteVerbs      = map[string]bool{"create": true, "update": true, "delete": true, "edit": true, "put": true, "rm": true, "remove": true, "deploy": true, "rollback": true, "upload": true, "secret": true, "secrets": true, "restore": true, "rotate": true, "refresh": true, "revoke": true, "execute": true, "query": true, "raw": true, "apply": true, "lock": true, "unlock": true, "set": true, "make-reusable": true, "--remote": true}
	wranglerReads     = map[string]bool{"whoami": true, "--version": true, "-v": true}
	rcloneReads       = map[string]bool{"ls": true, "lsl": true, "lsd": true, "lsf": true, "lsjson": true, "size": true, "check": true, "hashsum": true, "md5sum": true, "sha1sum": true, "cat": true, "tree": true, "about": true, "listremotes": true, "version": true}
	awsS3Reads        = map[string]bool{"ls": true, "presign": true}
	awsBoolFlags      = map[string]bool{"--debug": true, "--no-verify-ssl": true, "--no-paginate": true, "--no-sign-request": true, "--no-cli-pager": true, "--cli-auto-prompt": true, "--no-cli-auto-prompt": true, "--version": true}
	kuramaiReadCmds   = map[string]bool{"list": true, "show": true, "get": true, "search": true, "balance": true, "balances": true, "summary": true, "status": true, "version": true, "help": true}
	kuramaiReadGroup  = map[string]bool{"accounts": true, "categories": true, "category": true, "merchants": true, "tags": true, "snapshots": true}
	kuramaiWriteSubs  = map[string]bool{"add": true, "new": true, "create": true, "edit": true, "update": true, "set": true, "delete": true, "rm": true, "remove": true, "archive": true, "unarchive": true, "rename": true, "restore": true, "clear": true, "reset": true}
	srcSecretReads    = map[string]bool{"list": true, "audit": true}
	srcVaultReads     = map[string]bool{"list": true}
	srcEnvReads       = map[string]bool{"list": true, "create": true}
	srcVariableReads  = map[string]bool{"list": true, "get": true}
	srcGuardedCmds    = map[string]bool{"secret": true, "vault": true, "env": true, "variable": true, "api": true, "factory": true, "mcp": true}
	srcFactoryWrites  = map[string]bool{"set-key": true, "remove-key": true, "delete-key": true, "configure": true}
	srcMCPWrites      = map[string]bool{"connect": true, "disconnect": true, "set": true, "delete": true, "remove": true}
	srcAPIMutateFlags = map[string]bool{"--field": true, "--raw-field": true, "--input": true}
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

func awsPositionals(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		switch {
		case !strings.HasPrefix(args[i], "-"):
			out = append(out, args[i])
		case !awsBoolFlags[args[i]] && !strings.Contains(args[i], "="):
			i++
		}
	}
	return out
}

func decideAWSS3(args []string) Decision {
	if isHelpOrDryRun(args) {
		return DecisionNone
	}
	positionals := append(awsPositionals(args), "", "")
	action := strings.ToLower(positionals[1])
	switch strings.ToLower(positionals[0]) {
	case "s3":
		if !awsS3Reads[action] {
			return DecisionAsk
		}
	case "s3api":
		if !strings.HasPrefix(action, "list-") && !strings.HasPrefix(action, "get-") && !strings.HasPrefix(action, "head-") {
			return DecisionAsk
		}
	}
	return DecisionNone
}

func decideRclone(ws []string) Decision {
	if isHelpOrDryRun(ws) {
		return DecisionNone
	}
	for _, w := range ws {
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

func isSrcHelpOnly(args []string) bool {
	if len(args) == 0 {
		return false
	}
	last := args[len(args)-1]
	if last != "--help" && last != "-h" {
		return false
	}
	for _, a := range args[:len(args)-1] {
		if strings.HasPrefix(a, "-") {
			return false
		}
	}
	return true
}

func decideSrcAPI(args []string) Decision {
	for i, a := range args {
		low := strings.ToLower(a)
		if srcAPIMutateFlags[low] || strings.HasPrefix(a, "-f") || strings.HasPrefix(a, "-F") {
			return DecisionAsk
		}
		method, attached := strings.CutPrefix(a, "-X")
		if attached || low == "--method" {
			if !attached || method == "" {
				method = strings.Join(args[i+1:min(i+2, len(args))], "")
			}
			if !isReadMethod(method) {
				return DecisionAsk
			}
			continue
		}
		if strings.Contains(low, "/secrets") || strings.Contains(low, "/vault") || strings.Contains(low, "/cloudflare") || strings.Contains(low, "/environments") {
			return DecisionAsk
		}
	}
	return DecisionNone
}

func decideSrc(args []string) Decision {
	if len(args) == 0 || isSrcHelpOnly(args) {
		return DecisionNone
	}
	if strings.HasPrefix(args[0], "-") {
		for _, a := range args {
			if srcGuardedCmds[strings.ToLower(a)] {
				return DecisionAsk
			}
		}
		return DecisionNone
	}
	cmd := strings.ToLower(args[0])
	sub := ""
	if len(args) > 1 {
		sub = strings.ToLower(args[1])
	}
	switch cmd {
	case "secret":
		if srcSecretReads[sub] {
			return DecisionNone
		}
		return DecisionAsk
	case "vault":
		if srcVaultReads[sub] {
			return DecisionNone
		}
		return DecisionAsk
	case "env":
		if srcEnvReads[sub] {
			return DecisionNone
		}
		if sub == "cloudflare" {
			for _, a := range args[2:] {
				if strings.EqualFold(a, "--disconnect") {
					return DecisionAsk
				}
			}
			return DecisionNone
		}
		return DecisionAsk
	case "variable":
		if srcVariableReads[sub] {
			return DecisionNone
		}
		return DecisionAsk
	case "api":
		return decideSrcAPI(args[1:])
	case "factory":
		if srcFactoryWrites[sub] || strings.HasPrefix(sub, "-") {
			return DecisionAsk
		}
	case "mcp":
		if srcMCPWrites[sub] || strings.HasPrefix(sub, "-") {
			return DecisionAsk
		}
	}
	return DecisionNone
}

func decideCurlR2(ws []string) Decision {
	touchesR2 := slices.ContainsFunc(ws, func(w string) bool {
		return strings.Contains(strings.ToLower(w), "r2.cloudflarestorage.com")
	})
	if !touchesR2 || isHelpOrDryRun(ws) {
		return DecisionNone
	}
	for i, w := range ws {
		next := ""
		if i+1 < len(ws) {
			next = ws[i+1]
		}
		if curlWrites(w, next) {
			return DecisionAsk
		}
	}
	return DecisionNone
}

func curlWrites(arg, next string) bool {
	if strings.HasPrefix(arg, "--") {
		if arg == "--request" {
			return !isReadMethod(next)
		}
		return arg == "--upload-file" || arg == "--json" || strings.HasPrefix(arg, "--data") || strings.HasPrefix(arg, "--form")
	}
	flags, ok := strings.CutPrefix(arg, "-")
	i := strings.IndexAny(flags, curlValueFlags)
	if !ok || i < 0 {
		return false
	}
	switch flags[i] {
	case 'T', 'd', 'F':
		return true
	case 'X':
		return !isReadMethod(cmp.Or(flags[i+1:], next))
	}
	return false
}

func isReadMethod(method string) bool {
	return strings.EqualFold(method, "GET") || strings.EqualFold(method, "HEAD")
}

func isHelpOnly(ws []string) bool {
	for _, w := range ws {
		if w == "--help" || w == "-h" || w == "help" {
			return true
		}
	}
	return false
}

func decideKuramai(args []string) Decision {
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

type guardScope struct {
	projectDir string
	homeDir    string
	goFlags    string
}

var splitValueRules = map[string]func([]string) Decision{
	"cf":       decideCF,
	"wrangler": decideWrangler,
	"rclone":   decideRclone,
	"curl":     decideCurlR2,
	"src":      decideSrc,
}

func decideText(text string, scope guardScope) Decision {
	for _, command := range lex(text) {
		for _, substitution := range command.substitutions {
			if decideText(substitution, scope) == DecisionAsk {
				return DecisionAsk
			}
		}
		inv := findInvocation(command.words)
		if decideInvocation(inv, scope) == DecisionAsk {
			return DecisionAsk
		}
		scope.goFlags = goFlagsAfter(command.words, inv, scope.goFlags)
	}
	return DecisionNone
}

func decideInvocation(inv invocation, scope guardScope) Decision {
	args := texts(inv.args)
	scope.goFlags = assignedGoFlags(inv.env, scope.goFlags)
	if decide, ok := splitValueRules[inv.program]; ok {
		return decide(splitValues(args))
	}
	switch {
	case posixShells[inv.program]:
		return decideText(posixShellScript(args), scope)
	case commandShells[inv.program]:
		return decideText(commandShellScript(args), scope)
	case textRunners[inv.program]:
		return decideText(strings.Join(args, " "), scope)
	case launchers[inv.program]:
		if i := slices.Index(args, "--"); i >= 0 {
			return decideInvocation(findInvocation(inv.args[i+1:]), scope)
		}
		return DecisionNone
	}
	switch inv.program {
	case "aws":
		return decideAWSS3(args)
	case "kuramai":
		return decideKuramai(args)
	case "go":
		return decideGo(args, scope.goFlags)
	case "cd", "pushd":
		return decideDirectory(inv.args, scope)
	}
	return DecisionNone
}

func splitValues(args []string) []string {
	var out []string
	for _, a := range args {
		for part := range strings.SplitSeq(a, "=") {
			if part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

func Decide(call Call) Decision {
	if call.Kind == CallCloudflareMCPExecute {
		return DecisionAsk
	}
	text := dropMessages(dropTextHeredocs(call.Command))
	scope := guardScope{projectDir: call.ProjectDir, goFlags: os.Getenv("GOFLAGS")}
	if !reHomeOverride.MatchString(text) {
		scope.homeDir = userHome()
	}
	return decideText(text, scope)
}
