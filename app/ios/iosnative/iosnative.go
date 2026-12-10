package iosnative

import (
	"context"
	"io"

	"github.com/egoist/mygo"
)

type ColorPick struct {
	Hex    string
	Picked bool
}

//mygo:native
type Bridge interface {
	ExcludeFromBackup(path string) error
	IsExcludedFromBackup(path string) (bool, error)
	BeginBackgroundTask(name string) io.Closer
	//mygo:mainthread
	PickColor(ctx context.Context, win *mygo.Window, initialHex string) (ColorPick, error)
}
