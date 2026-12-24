package main

import (
	"context"
	"io"

	"github.com/JayWu07291/kuramai/app/ios/iosnative"
	"github.com/egoist/mygo"
)

type HapticKind int

const (
	HapticSelection HapticKind = iota
	HapticLight
	HapticSuccess
	HapticWarning
	HapticError
)

type Platform interface {
	ClipboardRead() string
	ClipboardWrite(text string)
	ClipboardClear()
	Online() bool
	OnNetworkChanged(fn func(online bool)) (off func())
	Haptic(kind HapticKind)
	ExcludeFromBackup(path string) error
	BeginBackgroundTask(name string) io.Closer
	PickColor(ctx context.Context, win *mygo.Window, initialHex string) (iosnative.ColorPick, error)
	OpenCameraScanner(win *mygo.Window, onCode func(string)) (render func(), closer io.Closer, err error)
	OpenExternal(rawURL string) error
}

type systemPlatform struct{}

func (systemPlatform) ClipboardRead() string            { return mygo.Clipboard.ReadText() }
func (systemPlatform) ClipboardWrite(text string)       { mygo.Clipboard.WriteText(text) }
func (systemPlatform) ClipboardClear()                  { mygo.Clipboard.Clear() }
func (systemPlatform) Online() bool                     { return mygo.Network.Status().Online }
func (systemPlatform) OpenExternal(rawURL string) error { return mygo.Shell.OpenExternal(rawURL) }
func (systemPlatform) OnNetworkChanged(fn func(online bool)) (off func()) {
	return mygo.Network.OnChanged(func(st mygo.NetworkStatus) { fn(st.Online) })
}

func (systemPlatform) Haptic(kind HapticKind) {
	switch kind {
	case HapticSelection:
		mygo.Haptics.Selection()
	case HapticLight:
		mygo.Haptics.Light()
	case HapticSuccess:
		mygo.Haptics.Success()
	case HapticWarning:
		mygo.Haptics.Warning()
	case HapticError:
		mygo.Haptics.Error()
	}
}

type closerFunc func() error

func (f closerFunc) Close() error { return f() }

var noTask io.Closer = closerFunc(func() error { return nil })
