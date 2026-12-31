//go:build !linux

package taskstore

import (
	"errors"
	"os"
)

func linkExternalCard(_, _ *os.Root, _, _ string) error {
	return errors.New("external role publication unavailable")
}

func sameRoleDevice(_, _ *os.Root) error { return errors.New("external role publication unavailable") }
