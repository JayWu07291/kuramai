package main

import (
	"os"
	"path"
	"regexp"
	"strings"
)

var (
	reGitBashDrive = regexp.MustCompile(`^/([A-Za-z])(/|$)`)
	reDrivePath    = regexp.MustCompile(`^[A-Za-z]:`)
	reHomeOverride = regexp.MustCompile(`(?:^|[^$\w{:])(?:HOME|USERPROFILE)\b|(?i:\$env:(?:HOME|USERPROFILE)\s*=|\benv:\\?(?:HOME|USERPROFILE)\b\s*(?:[;,]|$))`)
)

func userHome() string {
	if home := os.Getenv("HOME"); home != "" {
		return home
	}
	return os.Getenv("USERPROFILE")
}

func normalizedPath(p string, windows bool) string {
	p = strings.ReplaceAll(p, `\`, "/")
	if windows {
		p = strings.ToLower(reGitBashDrive.ReplaceAllString(p, "$1:/"))
	}
	return path.Clean(p)
}

func decideDirectory(args []word, scope guardScope) Decision {
	windows := reDrivePath.MatchString(scope.projectDir)
	for _, arg := range args {
		if strings.HasPrefix(arg.text, "-") {
			continue
		}
		target := arg.text
		if arg.tilde && scope.homeDir != "" && strings.HasPrefix(target, "~/") {
			target = scope.homeDir + target[1:]
		}
		target = normalizedPath(target, windows)
		if !strings.EqualFold(path.Base(target), "kuramai") {
			return DecisionNone
		}
		if scope.projectDir != "" && target == normalizedPath(scope.projectDir, windows) {
			return DecisionNone
		}
		return DecisionAsk
	}
	return DecisionNone
}
