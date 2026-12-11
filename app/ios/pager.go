package main

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type pager struct {
	c                *ui.Context
	current, leaving *ui.Signal[string]
	dir, progress    *ui.Signal[float32]
	cancel           func()
}

func newPager(start string) *pager {
	pg := &pager{
		c:       ui.Current(),
		current: ui.NewSignal(start), leaving: ui.NewSignal(""),
		dir: ui.NewSignal(float32(1)), progress: ui.NewSignal(float32(1)),
	}
	ui.OnCleanup(pg.stop)
	return pg
}

func (pg *pager) stop() {
	if pg.cancel != nil {
		pg.cancel()
		pg.cancel = nil
	}
}

func (pg *pager) push(key string, dir float32) {
	if key == pg.current.Peek() {
		return
	}
	pg.stop()
	pg.leaving.Set(pg.current.Peek())
	pg.current.Set(key)
	pg.dir.Set(dir)
	pg.progress.Set(0)
	pg.cancel = pg.c.After(time.Millisecond, func() {
		pg.progress.Set(1)
		pg.cancel = pg.c.After(motion("indicator").duration, func() {
			pg.leaving.Set("")
			pg.cancel = nil
		})
	})
}

func (pg *pager) jump(key string) {
	pg.stop()
	pg.leaving.Set("")
	pg.current.Set(key)
	pg.progress.Set(1)
}

func (pg *pager) page(key string, attrs []s.Attr, body func()) {
	ui.Show(func() bool { return pg.current.Get() == key || pg.leaving.Get() == key }, func() {
		style := []s.Attr{
			s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
			s.Dynamic(func() s.Attr {
				if key == pg.leaving.Get() {
					return s.TranslatePercent(-100*pg.dir.Get()*pg.progress.Get(), 0)
				}
				return s.TranslatePercent(0, 0)
			}),
			ui.Animate(&ui.Transition{Animation: motion("indicator").animation(), Pose: true}),
		}
		if pg.leaving.Peek() != "" && pg.current.Peek() == key {
			style = append(style, s.Enter(s.TranslatePercent(100*pg.dir.Peek(), 0)))
		}
		ui.Column().Key("page-" + key).Style(append(style, attrs...)...).Children(body)
	})
}

func (pg *pager) whileCurrent(key string, rev func() int, body func()) {
	last := 0
	ui.DynamicOn(func() int {
		if pg.current.Get() == key {
			last = rev()
		}
		return last
	}, func(int) { body() })
}
