//go:build !ios

package iosnative

import (
	"errors"
	"testing"
)

func TestNewBridgeIsUnsupportedOutsideIOS(t *testing.T) {
	b, err := NewBridge()
	if !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("NewBridge() = %v, %v; want errors.ErrUnsupported", b, err)
	}
}
