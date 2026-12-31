//go:build !linux && (!darwin || !cgo)

package taskruntime

import (
	"fmt"
	"os"
)

func retireOwnedMutationLock(string, os.FileInfo, []byte, func(string) error, func() error, canonicalReadHook) error {
	return fmt.Errorf("%w: atomic no-replace lock retirement requires Darwin with cgo; lock retained", errCanonicalUnavailable)
}
