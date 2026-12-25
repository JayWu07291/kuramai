package sync

import (
	"errors"

	"github.com/JayWu07291/kuramai/ledger/view"
)

var (
	ErrPreconditionFailed     = errors.New("r2 precondition failed (412/409)")
	ErrNotPaired              = errors.New("sync not paired")
	ErrAuthFailed             = errors.New("r2 authentication failed (403)")
	ErrStateUnknown           = errors.New("sync state unknown")
	ErrDiverged               = errors.New("ledger version diverged")
	ErrEnvMismatch            = errors.New("pairing env does not match app channel")
	ErrCorruptRecoveryKey     = errors.New("corrupt recovery key")
	ErrCorruptSnapshot        = errors.New("corrupt snapshot")
	ErrInvalidPairing         = errors.New("invalid pairing string")
	ErrObjectNotFound         = errors.New("r2 object not found (404)")
	ErrUnsupportedUserVersion = view.ErrUnsupportedUserVersion
	ErrVersionConflict        = view.ErrVersionConflict
)

type ErrRecoveryKeyRequired struct{ KeyID string }

func (e ErrRecoveryKeyRequired) Error() string {
	return "快照用 key_id " + e.KeyID + " 加密，需要這把金鑰的復原金鑰"
}
