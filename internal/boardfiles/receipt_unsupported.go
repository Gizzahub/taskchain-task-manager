//go:build !darwin && !linux

package boardfiles

import "errors"

func BindReceipt(string, string) (func() error, error) {
	return nil, errors.New("no descriptor-relative receipt support")
}
