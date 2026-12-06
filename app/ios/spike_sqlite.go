package main

// #397 的丟棄用驗證：按鈕執行 sqlitecheck.Run，在畫面顯示結果。

import (
	"context"
	"time"

	"github.com/JayWu07291/kuramai/spike/sqlitecheck"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var spikeResult string

func (a *app) spikeView(c *ui.Context) {
	t := c.Theme()
	if ui.Button(c, "SQLite 測試").Height(44).Clicked() {
		spikeResult = "執行中…"
		go func() {
			start := time.Now()
			dir, err := mygo.App.Path(mygo.PathUserData)
			out := ""
			if err == nil {
				out, err = sqlitecheck.Run(context.Background(), dir)
			}
			res := out + "耗時 " + time.Since(start).String() + "\n"
			if err != nil {
				res += "FAIL: " + err.Error()
			} else {
				res += "PASS"
			}
			a.win.Update(func() { spikeResult = res })
		}()
	}
	if spikeResult != "" {
		ui.Text(c, spikeResult).FontSize(13).TextColor(t.TextMuted)
	}
}
