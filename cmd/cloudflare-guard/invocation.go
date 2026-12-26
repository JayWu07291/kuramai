package main

import (
	"regexp"
	"slices"
	"strings"
)

type invocation struct {
	program string
	args    []word
	env     []string
}

type wrapper struct {
	valueFlags  []string
	subcommands []string
	positionals int
	callsScript bool
}

var (
	npmFlags           = []string{"-p", "--package", "--prefix", "-C", "-w", "--workspace"}
	uvFlags            = []string{"--project", "--directory", "--with", "--with-editable", "--with-requirements", "-p", "--python", "--from", "--extra", "--group", "--env-file", "--package", "--index", "--index-url"}
	reAssignment       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	reShellCommandFlag = regexp.MustCompile(`(?i)^(?:-[a-z]*c|-command|/{1,2}[ck])$`)
	shellKeywords      = map[string]bool{"if": true, "then": true, "elif": true, "else": true, "while": true, "until": true, "do": true, "!": true, "{": true}
	posixShells        = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true}
	commandShells      = map[string]bool{"pwsh": true, "powershell": true, "cmd": true}
	textRunners        = map[string]bool{"eval": true, "ssh": true, "watch": true}
	launchers          = map[string]bool{"rex": true, "op": true, "aws-vault": true}
	wrappers           = map[string]wrapper{
		"env":           {valueFlags: []string{"-u", "--unset", "-C", "--chdir"}},
		"sudo":          {valueFlags: []string{"-u", "--user", "-g", "--group", "-h", "--host", "-p", "--prompt", "-D", "--chdir"}},
		"timeout":       {valueFlags: []string{"-s", "--signal", "-k", "--kill-after"}, positionals: 1},
		"time":          {valueFlags: []string{"-f", "--format", "-o", "--output"}},
		"nice":          {valueFlags: []string{"-n", "--adjustment"}},
		"nohup":         {},
		"gsudo":         {},
		"entr":          {},
		"command":       {},
		"exec":          {valueFlags: []string{"-a"}},
		"xargs":         {valueFlags: []string{"-I", "-n", "--max-args", "-P", "--max-procs", "-L", "--max-lines", "-d", "--delimiter", "-s", "-a", "--arg-file", "-E"}},
		"stdbuf":        {valueFlags: []string{"-i", "--input", "-o", "--output", "-e", "--error"}},
		"setsid":        {},
		"call":          {},
		"start-process": {},
		"npx":           {valueFlags: npmFlags, callsScript: true},
		"npm":           {valueFlags: npmFlags, subcommands: []string{"exec", "x", "run"}, callsScript: true},
		"pnpm":          {valueFlags: []string{"-C", "--dir", "-F", "--filter", "--package"}, subcommands: []string{"exec", "dlx", "run"}},
		"yarn":          {valueFlags: []string{"--cwd", "-p", "--package"}, subcommands: []string{"exec", "dlx", "run"}},
		"bun":           {valueFlags: []string{"--cwd", "-p", "--package"}, subcommands: []string{"x", "run"}},
		"bunx":          {valueFlags: []string{"-p", "--package"}},
		"uv":            {valueFlags: uvFlags, subcommands: []string{"run"}},
		"uvx":           {valueFlags: uvFlags},
		"watch":         {valueFlags: []string{"-n", "--interval"}},
		"ssh":           {valueFlags: []string{"-p", "-i", "-l", "-o", "-F", "-J", "-L", "-R", "-D"}, positionals: 1},
	}
)

func texts(words []word) []string {
	out := make([]string, 0, len(words))
	for _, w := range words {
		out = append(out, w.text)
	}
	return out
}

func findInvocation(command []word) invocation {
	var env []string
	for i := 0; i < len(command); {
		text := command[i].text
		name := programName(text)
		w, wraps := wrappers[name]
		switch {
		case reAssignment.MatchString(text):
			env = append(env, text)
			i++
		case shellKeywords[text]:
			i++
		case text == "function":
			i += 2
		case name == "command" && i+1 < len(command) && strings.EqualFold(command[i+1].text, "-v"):
			return invocation{}
		case textRunners[name]:
			return invocation{program: name, args: command[w.skip(command, i+1):], env: env}
		case wraps:
			end := w.skip(command, i+1)
			if script, ok := calledScript(command[i+1:end], command[end:]); ok && w.callsScript {
				return invocation{program: "eval", args: []word{script}, env: env}
			}
			i = end
		default:
			return invocation{program: name, args: command[i+1:], env: env}
		}
	}
	return invocation{env: env}
}

func (w wrapper) skip(command []word, i int) int {
	for i < len(command) && len(command[i].text) > 1 && strings.HasPrefix(command[i].text, "-") {
		flag := command[i].text
		i++
		if flag == "--" {
			break
		}
		if slices.Contains(w.valueFlags, flag) {
			i++
		}
	}
	i += w.positionals
	if i < len(command) && slices.Contains(w.subcommands, command[i].text) {
		return wrapper{valueFlags: w.valueFlags}.skip(command, i+1)
	}
	return min(i, len(command))
}

func calledScript(options, rest []word) (word, bool) {
	for i, option := range options {
		if script, ok := strings.CutPrefix(option.text, "--call="); ok {
			return word{text: script}, true
		}
		if (option.text == "-c" || option.text == "--call") && i == len(options)-1 && len(rest) > 0 {
			return rest[0], true
		}
	}
	return word{}, false
}

func posixShellScript(args []string) string {
	i := slices.IndexFunc(args, reShellCommandFlag.MatchString)
	if i < 0 {
		return ""
	}
	for _, arg := range args[i+1:] {
		if !strings.HasPrefix(arg, "-") {
			return arg
		}
	}
	return ""
}

func commandShellScript(args []string) string {
	i := slices.IndexFunc(args, reShellCommandFlag.MatchString)
	return strings.Join(args[i+1:], " ")
}
