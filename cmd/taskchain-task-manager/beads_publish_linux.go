//go:build linux

package main

import "golang.org/x/sys/unix"

func publishBeadsBoard(dir string) error {
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	return unix.Renameat2(fd, ".tasks-incomplete", fd, "tasks", unix.RENAME_NOREPLACE)
}
