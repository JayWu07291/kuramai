package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/rules"
)

var (
	metaTxKinds    = []rules.Kind{rules.KindExpense, rules.KindIncome, rules.KindTransfer, rules.KindCashCount, rules.KindOpeningBalance}
	metaNameLimits = cliproto.NameLimits{Account: 30, Category: 12, Subcategory: 12, Merchant: 30, Tag: 30}
)

func (c *cli) runMeta(args []string) error {
	if err := c.parseFlags(c.newEnvFreeFlagSet("kuramai meta"), args); err != nil {
		return err
	}
	data := protoMeta()
	c.emit(result{data: data, text: func(w io.Writer) { printMeta(w, data) }})
	return nil
}

func protoMeta() cliproto.MetaResult {
	data := cliproto.MetaResult{
		HomeCurrency: rules.HomeCurrency,
		AmountScale:  rules.AmountScale,
		SwatchCount:  rules.SwatchCount,
		Icons:        rules.Icons,
		NameLimits:   metaNameLimits,
	}
	for _, code := range rules.Currencies {
		data.Currencies = append(data.Currencies, cliproto.CurrencyMeta{Code: code})
	}
	for _, kind := range rules.AccountKinds {
		item := cliproto.AccountKindMeta{
			LabeledCode:    cliproto.LabeledCode{Code: string(kind), Label: kind.Label()},
			PaymentMethods: []string{},
			Countable:      kind != rules.AccountInvestment,
		}
		for _, method := range rules.AllowedMethods(kind) {
			item.PaymentMethods = append(item.PaymentMethods, string(method))
		}
		data.AccountKinds = append(data.AccountKinds, item)
	}
	for _, method := range rules.PaymentMethods {
		data.PaymentMethods = append(data.PaymentMethods, cliproto.LabeledCode{Code: string(method), Label: method.Label()})
	}
	for _, kind := range metaTxKinds {
		data.TxKinds = append(data.TxKinds, cliproto.LabeledCode{Code: string(kind), Label: kindLabel(kind)})
	}
	for _, sub := range rules.DefaultSettings().Subcategories {
		if sub.IsSystem {
			data.SystemSubcategories = append(data.SystemSubcategories, cliproto.SystemSubcategory{ID: sub.ID, Kind: string(sub.Kind), Name: sub.Name})
		}
	}
	return data
}

func printMeta(w io.Writer, data cliproto.MetaResult) {
	labels := func(items []cliproto.LabeledCode) string {
		out := make([]string, len(items))
		for i, it := range items {
			out[i] = it.Label + "（" + it.Code + "）"
		}
		return strings.Join(out, "、")
	}
	kinds := make([]cliproto.LabeledCode, len(data.AccountKinds))
	for i, k := range data.AccountKinds {
		kinds[i] = k.LabeledCode
	}
	_, _ = fmt.Fprintf(w, "幣別：%s\n付款帳戶種類：%s\n付款方式：%s\n交易種類：%s\n色票數：%d\n圖示：%s\n",
		strings.Join(rules.Currencies, "、"), labels(kinds), labels(data.PaymentMethods), labels(data.TxKinds), data.SwatchCount, strings.Join(data.Icons, "、"))
}
