package main

import (
	"regexp"
	"slices"
	"strings"
)

type invocation struct {
	program string
	args    []string
}

type wrapper struct {
	valueFlags  []string
	positionals int
}

var (
	reAssignment       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	reShellCommandFlag = regexp.MustCompile(`(?i)^(?:-[a-z]*c|-command|/{1,2}[ck])$`)
	shellKeywords      = map[string]bool{"if": true, "then": true, "elif": true, "else": true, "while": true, "until": true, "do": true, "!": true, "{": true}
	posixShells        = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true}
	commandShells      = map[string]bool{"pwsh": true, "powershell": true, "cmd": true}
	textRunners        = map[string]bool{"eval": true, "ssh": true, "watch": true}
	launchers          = map[string]bool{"rex": true}
	wrappers           = map[string]wrapper{
		"env":     {valueFlags: []string{"-u", "--unset", "-C", "--chdir"}},
		"sudo":    {valueFlags: []string{"-u", "--user", "-g", "--group", "-h", "--host", "-p", "--prompt", "-D", "--chdir"}},
		"timeout": {valueFlags: []string{"-s", "--signal", "-k", "--kill-after"}, positionals: 1},
		"command": {},
		"exec":    {valueFlags: []string{"-a"}},
		"xargs":   {valueFlags: []string{"-I", "-n", "--max-args", "-P", "--max-procs", "-L", "--max-lines", "-d", "--delimiter", "-s", "-a", "--arg-file", "-E"}},
		"watch":   {valueFlags: []string{"-n", "--interval"}},
		"ssh":     {valueFlags: []string{"-p", "-i", "-l", "-o", "-F", "-J", "-L", "-R", "-D"}, positionals: 1},
	}
)

func findInvocation(command []string) invocation {
	for i := 0; i < len(command); {
		name := programName(command[i])
		w, wraps := wrappers[name]
		switch {
		case reAssignment.MatchString(command[i]), shellKeywords[command[i]]:
			i++
		case command[i] == "function":
			i += 2
		case name == "command" && i+1 < len(command) && strings.EqualFold(command[i+1], "-v"):
			return invocation{}
		case textRunners[name]:
			return invocation{program: name, args: command[w.skip(command, i+1):]}
		case wraps:
			i = w.skip(command, i+1)
		default:
			return invocation{program: name, args: command[i+1:]}
		}
	}
	return invocation{}
}

func (w wrapper) skip(command []string, i int) int {
	for i < len(command) && len(command[i]) > 1 && strings.HasPrefix(command[i], "-") {
		flag := command[i]
		i++
		if flag == "--" {
			break
		}
		if slices.Contains(w.valueFlags, flag) {
			i++
		}
	}
	return min(i+w.positionals, len(command))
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
