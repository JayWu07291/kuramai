package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

type motionToken struct {
	duration, delay time.Duration
	curve           [4]float32
}

func (m motionToken) ease() ui.Easing {
	return ui.CubicBezier(m.curve[0], m.curve[1], m.curve[2], m.curve[3])
}

func (m motionToken) animation() ui.Animation {
	return ui.Animation{Duration: m.duration, Ease: m.ease(), Delay: m.delay}
}

var (
	easeOut       = [4]float32{0, 0, .58, 1}
	easeOutStrong = [4]float32{.22, 1, .36, 1}
	easeIn        = [4]float32{.42, 0, 1, 1}
	easeInOut     = [4]float32{.42, 0, .58, 1}
	overshoot     = [4]float32{.34, 1.56, .64, 1}
	continuity    = [4]float32{.32, .72, 0, 1}
)

func ms(n int) time.Duration { return time.Duration(n) * time.Millisecond }

var motions = map[string]motionToken{
	"press":               {duration: ms(150), curve: easeOut},
	"selection":           {duration: ms(150), curve: easeOutStrong},
	"toast-enter":         {duration: ms(200), curve: easeOut},
	"toast-exit":          {duration: ms(150), delay: ms(1400), curve: easeIn},
	"empty-enter":         {duration: ms(300), curve: easeOut},
	"empty-exit":          {duration: ms(180), curve: easeIn},
	"slide-in":            {duration: ms(400), curve: easeOut},
	"slide-out":           {duration: ms(300), curve: easeIn},
	"grow-from-control":   {duration: ms(400), curve: continuity},
	"dialog-into-control": {duration: ms(300), curve: continuity},
	"menu-into-control":   {duration: ms(250), curve: continuity},
	"row-into-page":       {duration: ms(550), curve: continuity},
	"page-into-row":       {duration: ms(450), curve: continuity},
	"indicator":           {duration: ms(420), curve: easeInOut},
	"capsule-shrink":      {duration: ms(350), curve: easeInOut},
	"confirm":             {duration: ms(300), curve: overshoot},
	"loading":             {duration: ms(1200), curve: easeInOut},
	"page-content-in":     {duration: ms(250), delay: ms(275), curve: easeOut},
	"page-content-out":    {duration: ms(150), curve: easeIn},
	"row-fade-out":        {duration: ms(150), curve: easeIn},
	"card-in":             {duration: ms(400), curve: easeOut},
	"card-out":            {duration: ms(150), curve: easeIn},
	"row-collapse":        {duration: ms(250), delay: ms(100), curve: easeInOut},
	"view-unroll":         {duration: ms(450), curve: easeInOut},
	"view-fade":           {duration: ms(200), curve: easeOut},
	"view-rest-in":        {duration: ms(250), delay: ms(225), curve: easeOut},
	"day-slide":           {duration: ms(400), curve: continuity},
	"compact-summary":     {duration: ms(200), curve: easeOut},
	"pad-out":             {duration: ms(250), curve: easeIn},
	"refuse":              {duration: ms(300), curve: easeOut},
}

func refuse(x *ui.Animated) {
	if x == nil {
		return
	}
	ease := motion("refuse").ease()
	step := motion("refuse").duration / 4
	x.Play([]ui.Keyframe{{At: 0, Value: 0}, {At: step, Value: -8, Ease: ease}, {At: 2 * step, Value: 6, Ease: ease}, {At: 3 * step, Value: -3, Ease: ease}, {At: 4 * step, Value: 0, Ease: ease}})
}

func motion(name string) motionToken {
	m, ok := motions[name]
	if !ok {
		panic("DESIGN.md 沒有動效 " + name)
	}
	return m
}

func enterExit(in, out string, t ui.Transition) *ui.Transition {
	i, o := motion(in), motion(out)
	t.Animation = i.animation()
	t.ExitDuration, t.ExitEase = o.duration, o.ease()
	return &t
}

var toastShown = motion("toast-enter").duration + motion("toast-exit").delay
