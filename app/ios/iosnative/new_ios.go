//go:build ios

package iosnative

func New() (Bridge, error) {
	return NewBridge()
}
