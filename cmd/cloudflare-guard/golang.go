package main

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strings"
)

var (
	reGoFlagsField          = regexp.MustCompile(`"[^"]*"|'[^']*'|\S+`)
	rePowerShellGoFlags     = regexp.MustCompile(`(?i)^\$\{?env:GOFLAGS\}?\s*(\+?)=\s*(.*)$`)
	rePowerShellGoFlagsItem = regexp.MustCompile(`(?i)^env:\\?GOFLAGS$`)
	goToolCommands          = map[string]bool{"test": true, "build": true, "vet": true, "list": true, "fmt": true}
	goExecFlags             = map[string]bool{"-exec": true, "-vettool": true, "-toolexec": true}
	goValueFlags            = map[string]bool{
		"-C": true, "-p": true, "-o": true, "-f": true, "-tags": true, "-mod": true,
		"-modfile": true, "-overlay": true, "-pkgdir": true, "-pgo": true, "-asmflags": true, "-gcflags": true, "-ldflags": true,
		"-gccgoflags": true, "-buildmode": true, "-compiler": true, "-installsuffix": true, "-covermode": true, "-coverpkg": true,
		"-coverprofile": true, "-run": true, "-skip": true, "-bench": true, "-benchtime": true, "-count": true, "-cpu": true,
		"-fuzz": true, "-fuzztime": true, "-fuzzminimizetime": true, "-list": true, "-parallel": true, "-shuffle": true, "-timeout": true,
		"-vet": true, "-outputdir": true, "-trace": true, "-blockprofile": true, "-blockprofilerate": true, "-cpuprofile": true,
		"-memprofile": true, "-memprofilerate": true, "-mutexprofile": true, "-mutexprofilefraction": true,
	}
)

type goFlags struct {
	dir   string
	execs bool
	rest  []string
}

func scanGoFlags(args []string, stopAtPackage bool) goFlags {
	var flags goFlags
	for len(args) > 0 && args[0] != "-args" && args[0] != "--args" {
		if !strings.HasPrefix(args[0], "-") {
			if stopAtPackage {
				break
			}
			args = args[1:]
			continue
		}
		name, value, attached := strings.Cut("-"+strings.TrimLeft(args[0], "-"), "=")
		args = args[1:]
		if !attached && (goValueFlags[name] || goExecFlags[name]) && len(args) > 0 {
			value, args = args[0], args[1:]
		}
		if name == "-C" {
			flags.dir = value
		}
		flags.execs = flags.execs || goExecFlags[name]
	}
	flags.rest = args
	return flags
}

func splitGoFlags(value string) []string {
	fields := reGoFlagsField.FindAllString(value, -1)
	for i, field := range fields {
		fields[i] = strings.Trim(field, `"'`)
	}
	return fields
}

func decideGo(args []string, goFlagsEnv string) Decision {
	global := scanGoFlags(args, true)
	if len(global.rest) == 0 {
		return DecisionNone
	}
	command, args := global.rest[0], global.rest[1:]
	inherited := scanGoFlags(splitGoFlags(goFlagsEnv), false).execs
	if command == "run" {
		run := scanGoFlags(args, true)
		if inherited || run.execs {
			return DecisionAsk
		}
		if len(run.rest) > 0 && isGuardedPackage(cmp.Or(run.dir, global.dir), run.rest[0]) {
			return decideKuramai(run.rest[1:])
		}
		return DecisionNone
	}
	if goToolCommands[command] && (inherited || scanGoFlags(args, false).execs) {
		return DecisionAsk
	}
	return DecisionNone
}

func assignedGoFlags(assignments []string, current string) string {
	for _, assignment := range assignments {
		if value, ok := strings.CutPrefix(assignment, "GOFLAGS="); ok {
			current = value
		}
	}
	return current
}

func goFlagsAfter(command []word, inv invocation, current string) string {
	if set := rePowerShellGoFlags.FindStringSubmatch(strings.Join(texts(command), " ")); set != nil {
		if set[1] == "+" {
			return current + " " + set[2]
		}
		return set[2]
	}
	args := texts(inv.args)
	switch inv.program {
	case "":
		return assignedGoFlags(inv.env, current)
	case "export", "declare", "typeset", "set":
		return assignedGoFlags(args, current)
	case "unset":
		if slices.Contains(args, "GOFLAGS") {
			return ""
		}
	case "remove-item", "clear-item", "ri", "rm", "del":
		if slices.ContainsFunc(args, rePowerShellGoFlagsItem.MatchString) {
			return ""
		}
	case "set-item", "new-item":
		if slices.ContainsFunc(args, rePowerShellGoFlagsItem.MatchString) {
			return args[len(args)-1]
		}
	case "go":
		if len(args) > 1 && args[0] == "env" && args[1] == "-w" {
			return assignedGoFlags(args, current)
		}
	}
	return current
}

func isGuardedPackage(dir, pkg string) bool {
	target := strings.ReplaceAll(reVersionSuffix.ReplaceAllString(pkg, ""), `\`, "/")
	if strings.HasSuffix(target, ".go") {
		target = path.Dir(target)
	}
	return path.Base(path.Join(strings.ReplaceAll(dir, `\`, "/"), target)) == "kuramai"
}
