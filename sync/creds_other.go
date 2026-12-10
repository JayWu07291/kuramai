//go:build !windows

package sync

import "errors"

func NewDPAPICredStore(dir string) (CredStore, error) {
	return nil, errors.ErrUnsupported
}
