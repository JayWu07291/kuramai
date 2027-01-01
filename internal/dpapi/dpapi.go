package dpapi

import "errors"

var ErrUnsealFailed = errors.New("DPAPI 無法解開資料")

type Sealer interface {
	Seal(plain []byte) ([]byte, error)
	Open(sealed []byte) ([]byte, error)
}
