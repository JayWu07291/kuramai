package main

import (
	"github.com/JayWu07291/kuramai/internal/dpapi"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

const localSealerEntropy = "kuramai-reconcile-v1"

func defaultCredStore(dir string) (kuramaisync.CredStore, error) {
	return kuramaisync.NewDPAPICredStore(dir)
}

func defaultLocalSealer() (dpapi.Sealer, error) { return dpapi.New(localSealerEntropy) }
