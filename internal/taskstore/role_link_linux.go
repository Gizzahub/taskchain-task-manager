package taskstore

import (
	"errors"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"syscall"
)

// Use directory descriptors on both sides. Cross-device publication fails
// without a copy or a partially written destination.
func linkExternalCard(state, cards *os.Root, name, target string) error {
	if filepath.Base(name) != name || !filepath.IsLocal(target) {
		return errors.New("unsafe external link")
	}
	source, err := state.Open(".")
	if err != nil {
		return err
	}
	defer source.Close()
	parent := filepath.Dir(target)
	st, err := cards.Lstat(parent)
	if err != nil || !st.IsDir() {
		return errors.New("invalid card directory")
	}
	dest, err := cards.Open(parent)
	if err != nil {
		return err
	}
	defer dest.Close()
	opened, err := dest.Stat()
	if err != nil || !os.SameFile(st, opened) {
		return errors.New("card directory changed")
	}
	return unix.Linkat(int(source.Fd()), name, int(dest.Fd()), filepath.Base(target), 0)
}

func sameRoleDevice(state, cards *os.Root) error {
	a, err := state.Stat(".")
	if err != nil {
		return err
	}
	b, err := cards.Stat(".")
	if err != nil {
		return err
	}
	x, ok := a.Sys().(*syscall.Stat_t)
	y, valid := b.Sys().(*syscall.Stat_t)
	if !ok || !valid || x.Dev != y.Dev {
		return errors.New("external state and cards require one filesystem")
	}
	return nil
}
