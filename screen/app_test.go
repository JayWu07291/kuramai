package screen_test

import (
	"errors"
	"testing"

	"github.com/JayWu07291/kuramai/screen"
)

func TestFailedAccountsReadWaitsForTheUserToRetry(t *testing.T) {
	a := screen.New(true)
	if !a.Accounts.NeedsRead() {
		t.Fatal("新的帳戶頁不需要讀取")
	}
	a.AccountsLoading()
	a.AccountsRead(screen.Accounts{}, errors.New("連不上"))
	if a.Accounts.NeedsRead() {
		t.Error("讀取失敗後又需要讀取：版面每次畫帳戶頁都會再讀")
	}
}
