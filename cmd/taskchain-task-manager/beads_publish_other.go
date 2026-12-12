//go:build !darwin && !linux

package main

import "errors"

func publishBeadsBoard(string) error {
	return errors.New("atomic no-replace board publication is unsupported on this platform")
}
