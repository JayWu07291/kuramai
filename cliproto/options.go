package cliproto

import (
	"slices"
	"strconv"
)

type RateOverride struct {
	RateQuery
	Rate float64
}

type RateOptions struct {
	Offline bool
	Rates   []RateOverride
}

func (o RateOptions) args() []string {
	var args []string
	if o.Offline {
		args = append(args, "--offline")
	}
	for _, r := range o.Rates {
		args = append(args, "--rate="+r.Currency+":"+r.Date+"="+strconv.FormatFloat(r.Rate, 'g', -1, 64))
	}
	return args
}

type RatedWriteOptions struct {
	WriteOptions
	RateOptions
}

func (o RatedWriteOptions) args() []string {
	return slices.Concat(o.WriteOptions.args(), o.RateOptions.args())
}

func textArg(name, value string) []string {
	if value == "" {
		return nil
	}
	return []string{"--" + name + "=" + value}
}

func countArg(name string, value int) []string {
	if value == 0 {
		return nil
	}
	return []string{"--" + name + "=" + strconv.Itoa(value)}
}

func boolArg(name string, value *bool) []string {
	if value == nil {
		return nil
	}
	return []string{"--" + name + "=" + strconv.FormatBool(*value)}
}
