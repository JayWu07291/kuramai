//go:build !ios

package iosnative

import (
	"errors"
	"testing"
)

func TestNewIsUnsupportedOutsideIOS(t *testing.T) {
	b, err := New()
	if b != nil || !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("New() = %v, %v; want nil, errors.ErrUnsupported", b, err)
	}
}
