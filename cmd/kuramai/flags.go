package main

import (
	"errors"
	"flag"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

func isJSONFlag(arg string) bool {
	name, _, _ := strings.Cut(arg, "=")
	return name == "--json" || name == "-json"
}

func jsonFlagValue(arg string) (bool, error) {
	_, raw, hasValue := strings.Cut(arg, "=")
	if !hasValue {
		return true, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return true, fmt.Errorf("--json 必須是布林值，收到 %q", raw)
	}
	return v, nil
}

type unparsedArgs struct {
	args      []string
	flags     *flag.FlagSet
	ambiguous bool
}

func (u unparsedArgs) takesValue(name, next string) bool {
	if name == "env" {
		return !isJSONFlag(next)
	}
	if u.flags == nil {
		return false
	}
	f := u.flags.Lookup(name)
	if f == nil {
		return false
	}
	boolean, ok := f.Value.(interface{ IsBoolFlag() bool })
	return !ok || !boolean.IsBoolFlag()
}

func (u unparsedArgs) jsonMode(parsed bool) bool {
	mode, ambiguous := parsed, u.ambiguous
	for i := 0; i < len(u.args) && u.args[i] != "--"; i++ {
		arg := u.args[i]
		if isJSONFlag(arg) {
			if v, _ := jsonFlagValue(arg); v || !ambiguous {
				mode = v
			}
			ambiguous = false
			continue
		}
		ambiguous = false
		if !strings.HasPrefix(arg, "-") || strings.Contains(arg, "=") || i+1 == len(u.args) {
			continue
		}
		name := strings.TrimLeft(arg, "-")
		if u.takesValue(name, u.args[i+1]) {
			i++
			continue
		}
		ambiguous = u.flags == nil || u.flags.Lookup(name) == nil
	}
	return mode
}

func unparsedAfter(fs *flag.FlagSet, args []string, err error) unparsedArgs {
	rest := unparsedArgs{args: fs.Args(), flags: fs}
	last := len(args) - fs.NArg() - 1
	switch {
	case last < 0:
	case err == nil && args[last] == "--":
		rest.args = nil
	case err != nil && isJSONFlag(args[last]):
		rest.args, rest.ambiguous = args[last:], true
	case err != nil:
		rest.ambiguous = strings.HasPrefix(args[last], "-") && fs.Lookup(strings.TrimLeft(args[last], "-")) == nil
	}
	return rest
}

func rejectInlineSecrets(args []string) error {
	for _, arg := range args {
		name, _, inline := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if inline && strings.HasPrefix(arg, "-") && (name == "password-stdin" || name == "passphrase-stdin") {
			return usageErrorf("--%s 不接受等號附值，請從標準輸入提供密碼", name)
		}
	}
	return nil
}

func (c *cli) parseFlags(fs *flag.FlagSet, args []string) error {
	fs.SetOutput(c.d.stderr)
	err := fs.Parse(args)
	c.unparsed = unparsedAfter(fs, args, err)
	if errors.Is(err, flag.ErrHelp) {
		return flag.ErrHelp
	}
	if err != nil {
		return usageErrorf("%s", flagErrorMessage(err))
	}
	if fs.NArg() > 0 {
		var names []string
		fs.VisitAll(func(f *flag.Flag) { names = append(names, "--"+f.Name) })
		return usageErrorf("不接受多餘參數，%s 只接受這些旗標：%s", fs.Name(), strings.Join(names, "、"))
	}
	return nil
}

var flagErrors = []struct {
	pattern *regexp.Regexp
	message string
}{
	{regexp.MustCompile(`(?s)^flag provided but not defined: -(.*)$`), "不認得的旗標：--$1"},
	{regexp.MustCompile(`(?s)^bad flag syntax: (.*)$`), "旗標格式錯誤：$1"},
	{regexp.MustCompile(`(?s)^flag needs an argument: -(.*)$`), "旗標 --$1 缺少值"},
	{regexp.MustCompile(`(?s)^invalid boolean value (".*") for -(\S+): .*$`), "旗標 --$2 必須是布林值，收到 $1"},
	{regexp.MustCompile(`(?s)^invalid value (".*") for flag -(\S+): parse error$`), "旗標 --$2 的值 $1 無效：格式不正確"},
	{regexp.MustCompile(`(?s)^invalid value (".*") for flag -(\S+): value out of range$`), "旗標 --$2 的值 $1 無效：超出範圍"},
	{regexp.MustCompile(`(?s)^invalid value (".*") for flag -(\S+): (.*)$`), "旗標 --$2 的值 $1 無效：$3"},
}

func flagErrorMessage(err error) string {
	raw := err.Error()
	for _, e := range flagErrors {
		if e.pattern.MatchString(raw) {
			return e.pattern.ReplaceAllString(raw, e.message)
		}
	}
	return "旗標解析失敗：" + raw
}
