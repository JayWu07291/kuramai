package main

import kuramaisync "github.com/JayWu07291/kuramai/sync"

func defaultCredStore(dir string) (kuramaisync.CredStore, error) {
	return kuramaisync.NewDPAPICredStore(dir)
}
