//go:build e2e

package main

import (
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"
)

func init() {
	apptest.Install()
	if dir := os.Getenv("KURAMAI_E2E_DATA_DIR"); dir != "" {
		mygo.App.SetPath(mygo.PathUserData, dir)
	}
}
