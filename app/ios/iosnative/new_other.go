//go:build !ios

package iosnative

import "errors"

func New() (Bridge, error) {
	return nil, errors.ErrUnsupported
}
