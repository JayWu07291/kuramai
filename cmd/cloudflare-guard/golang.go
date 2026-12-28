package main

import (
	"cmp"
	"path"
	"strings"
)

var goValueFlags = map[string]bool{
	"-C": true, "-tags": true, "-ldflags": true, "-gcflags": true, "-mod": true,
	"-modfile": true, "-overlay": true, "-o": true, "-p": true,
}

func skipGoFlags(args []string) (dir string, rest []string) {
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		name, value, attached := strings.Cut("-"+strings.TrimLeft(args[0], "-"), "=")
		args = args[1:]
		if !attached && goValueFlags[name] && len(args) > 0 {
			value, args = args[0], args[1:]
		}
		if name == "-C" {
			dir = value
		}
	}
	return dir, args
}

func decideGo(args []string) Decision {
	globalDir, args := skipGoFlags(args)
	if len(args) == 0 || args[0] != "run" {
		return DecisionNone
	}
	runDir, args := skipGoFlags(args[1:])
	if len(args) == 0 || !isGuardedPackage(cmp.Or(runDir, globalDir), args[0]) {
		return DecisionNone
	}
	return decideKuramai(args[1:])
}

func isGuardedPackage(dir, pkg string) bool {
	target := strings.ReplaceAll(reVersionSuffix.ReplaceAllString(pkg, ""), `\`, "/")
	if strings.HasSuffix(target, ".go") {
		target = path.Dir(target)
	}
	return path.Base(path.Join(strings.ReplaceAll(dir, `\`, "/"), target)) == "kuramai"
}
