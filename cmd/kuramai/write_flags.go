package main

import (
	"errors"
	"flag"
	"strconv"
	"strings"
)

type writeFlags struct {
	cli      *cli
	fs       *flag.FlagSet
	sync     *bool
	expected *expectedVersion
	rates    *rateOptions
	target   string
	fields   []string
}

func (c *cli) newWriteFlags(name string) *writeFlags {
	fs := c.newFlagSet(name)
	return &writeFlags{
		cli: c, fs: fs, rates: &rateOptions{}, expected: addExpectedVersionFlag(fs),
		sync: fs.Bool("sync", false, "寫入前先從 R2 拉取，寫入後上傳（不補算外幣）"),
	}
}

func (w *writeFlags) withRates() *writeFlags {
	w.rates = addRateFlags(w.fs)
	return w
}

func (w *writeFlags) withTarget(label string) *writeFlags {
	w.fs.StringVar(&w.target, "id", "", label+"的 ID（必填）")
	return w
}

func (w *writeFlags) text(dst *string, name, usage string) {
	w.fs.StringVar(dst, name, "", usage)
	w.fields = append(w.fields, name)
}

func (w *writeFlags) number(dst *int, name, usage string) {
	w.fs.IntVar(dst, name, 0, usage)
	w.fields = append(w.fields, name)
}

func (w *writeFlags) optional(dst **string, name, usage string) {
	w.optionalFunc(name, usage, func(raw string) error {
		*dst = &raw
		return nil
	})
}

func (w *writeFlags) optionalNumber(dst **int, name, usage string) {
	w.optionalFunc(name, usage, func(raw string) error {
		n, err := strconv.Atoi(raw)
		*dst = &n
		return integerError(err)
	})
}

func (w *writeFlags) optionalMilli(dst **int64, name, usage string) {
	w.optionalFunc(name, usage, func(raw string) error {
		n, err := strconv.ParseInt(raw, 10, 64)
		*dst = &n
		return integerError(err)
	})
}

func integerError(err error) error {
	if err != nil {
		return errors.New("必須是整數")
	}
	return nil
}

func (w *writeFlags) optionalFunc(name, usage string, set func(string) error) {
	w.fs.Func(name, usage, set)
	w.fields = append(w.fields, name)
}

func (w *writeFlags) parse(args []string, req any) error {
	in := w.cli.addInputFlag(w.fs, w.fields...)
	if err := w.cli.parseWithEnv(w.fs, args); err != nil {
		return err
	}
	if len(w.fields) == 0 && in.path == "" {
		return usageErrorf("%s 必須用 --input <path|-> 提供 JSON 請求物件", strings.TrimPrefix(w.fs.Name(), "kuramai "))
	}
	return in.read(req)
}

func (w *writeFlags) parseTarget(args []string) error {
	if err := w.cli.parseWithEnv(w.fs, args); err != nil {
		return err
	}
	return w.resolveTarget(&w.target)
}

func (w *writeFlags) parseEdit(args []string, req any, id *string) error {
	if err := w.parse(args, req); err != nil {
		return err
	}
	return w.resolveTarget(id)
}

func (w *writeFlags) resolveTarget(id *string) error {
	if w.target != "" && *id != "" && w.target != *id {
		return usageErrorf("--id %q 與請求物件的 id %q 不同", w.target, *id)
	}
	if *id == "" {
		*id = w.target
	}
	if strings.TrimSpace(*id) == "" {
		return usageErrorf("%s 必須指定 --id", strings.TrimPrefix(w.fs.Name(), "kuramai "))
	}
	return nil
}
