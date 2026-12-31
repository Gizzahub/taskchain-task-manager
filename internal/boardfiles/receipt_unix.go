//go:build darwin || linux

package boardfiles

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// BindReceipt returns an identity check, not a pathname to open later. Pin
// every ancestor using the same descriptor walk as physical board capture.
// No descriptors are kept between checks, even for a large inventory.
func BindReceipt(repository, rel string) (func() error, error) {
	if !filepath.IsAbs(repository) || !fs.ValidPath(rel) || path.Dir(rel) == "." || strings.ContainsAny(rel, "\\\x00") {
		return nil, errors.New("invalid repository receipt path")
	}
	ctx := context.Background()
	parent, name := path.Split(rel)
	parent = strings.TrimSuffix(parent, "/")
	dir, verify, err := openCaptureDirectory(ctx, repository, parent)
	if err != nil {
		return nil, err
	}
	expected, err := regularReceipt(dir, name)
	if err = errors.Join(err, dir.Close(), verify()); err != nil {
		return nil, err
	}
	return func() error {
		d, again, err := openCaptureDirectory(ctx, repository, parent)
		if err != nil {
			return err
		}
		got, err := regularReceipt(d, name)
		if err = errors.Join(err, d.Close(), again(), verify()); err != nil {
			return err
		}
		if got != expected {
			return errors.New("review receipt changed")
		}
		return nil
	}, nil
}

func regularReceipt(dir *os.File, name string) (captureIdentity, error) {
	parent := int(dir.Fd())
	before, err := captureEntryIdentity(parent, name)
	if err != nil || before.mode&unix.S_IFMT != unix.S_IFREG {
		return captureIdentity{}, errors.Join(err, errors.New("expected regular review receipt"))
	}
	fd, err := unix.Openat(parent, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return captureIdentity{}, err
	}
	f := os.NewFile(uintptr(fd), name)
	err = errors.Join(verifyCaptureFD(f, before), f.Close())
	if err != nil {
		return captureIdentity{}, err
	}
	after, err := captureEntryIdentity(parent, name)
	if err != nil || after != before {
		return captureIdentity{}, errors.Join(err, errors.New("review receipt changed while opening"))
	}
	return before, nil
}
