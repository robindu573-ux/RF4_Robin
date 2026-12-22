//go:build !windows

package main

import (
	"errors"
	"sync/atomic"
)

func showHUD(*atomic.Pointer[hudData], map[string]string, playSettings, bool) error {
	return errors.New("l'affichage de pêche ne fonctionne que sous Windows")
}
