//go:build !windows

package dpapi

import "errors"

func New(string) (Sealer, error) {
	return nil, errors.ErrUnsupported
}
