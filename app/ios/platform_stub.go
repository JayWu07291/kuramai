//go:build !ios

package main

import (
	"context"
	"errors"
	"io"

	"github.com/JayWu07291/kuramai/app/ios/iosnative"
	"github.com/egoist/mygo"
)

type stubPlatform struct{ systemPlatform }

func newPlatform() Platform { return stubPlatform{} }

func (stubPlatform) Bridge() (iosnative.Bridge, error) { return nil, errors.ErrUnsupported }

func (stubPlatform) ExcludeFromBackup(string) error       { return errors.ErrUnsupported }
func (stubPlatform) BeginBackgroundTask(string) io.Closer { return noTask }
func (stubPlatform) PickColor(_ context.Context, _ *mygo.Window, initialHex string) (iosnative.ColorPick, error) {
	return iosnative.ColorPick{Hex: initialHex}, errors.ErrUnsupported
}

func (stubPlatform) OpenCameraScanner(*mygo.Window, func(string)) (func(), io.Closer, error) {
	return nil, nil, errors.ErrUnsupported
}
