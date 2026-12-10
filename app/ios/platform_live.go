//go:build ios

package main

import (
	"context"
	"io"

	"github.com/JayWu07291/kuramai/app/ios/iosnative"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/camera"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type livePlatform struct {
	systemPlatform
	bridge    iosnative.Bridge
	bridgeErr error
}

func newPlatform() Platform {
	b, err := iosnative.New()
	return &livePlatform{bridge: b, bridgeErr: err}
}

func (p *livePlatform) Bridge() (iosnative.Bridge, error) { return p.bridge, p.bridgeErr }

func (p *livePlatform) ExcludeFromBackup(path string) error {
	if p.bridge == nil {
		return p.bridgeErr
	}
	return p.bridge.ExcludeFromBackup(path)
}

func (p *livePlatform) BeginBackgroundTask(name string) io.Closer {
	if p.bridge == nil {
		return noTask
	}
	return p.bridge.BeginBackgroundTask(name)
}

func (p *livePlatform) PickColor(ctx context.Context, win *mygo.Window, initialHex string) (iosnative.ColorPick, error) {
	if p.bridge == nil {
		return iosnative.ColorPick{Hex: initialHex}, p.bridgeErr
	}
	return p.bridge.PickColor(ctx, win, initialHex)
}

func (p *livePlatform) OpenCameraScanner(win *mygo.Window, onCode func(string)) (func(), io.Closer, error) {
	cam, err := camera.New(win, camera.Options{OnCode: func(c camera.Code) { onCode(c.Text) }})
	if err != nil {
		return nil, nil, err
	}
	render := func() { ui.WebView(cam).Style(s.Width(s.Fill), s.Height(s.Fill)) }
	return render, closerFunc(func() error { cam.Destroy(); return nil }), nil
}
