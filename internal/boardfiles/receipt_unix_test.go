//go:build darwin || linux

package boardfiles

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReceiptIdentityRejectsReplacedAncestor(t *testing.T) {
	for _, kind := range []string{"link", "directory", "leaf"} {
		t.Run(kind, func(t *testing.T) {
			repo, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			rel := "docs/task-reviews/TASK-1/receipt.json"
			file := filepath.Join(repo, rel)
			parent := filepath.Dir(file)
			if err := os.MkdirAll(parent, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("{}"), 0600); err != nil {
				t.Fatal(err)
			}
			// Prepare a different parent with exactly the same leaf inode.
			other := filepath.Join(repo, "other")
			if err := os.Mkdir(other, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Link(file, filepath.Join(other, "receipt.json")); err != nil {
				t.Fatal(err)
			}
			verify, err := BindReceipt(repo, rel)
			if err != nil {
				t.Fatal(err)
			}
			if err := verify(); err != nil {
				t.Fatal(err)
			}
			if kind == "leaf" {
				if err := os.Rename(file, file+".saved"); err != nil {
					t.Fatal(err)
				}
				err = os.Symlink(file+".saved", file)
			} else {
				if err := os.Rename(parent, parent+".saved"); err != nil {
					t.Fatal(err)
				}
				if kind == "link" {
					err = os.Symlink(parent+".saved", parent)
				} else {
					err = os.Rename(other, parent)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if verify() == nil {
				t.Fatal("replacement accepted")
			}
			if kind != "directory" {
				if _, err := BindReceipt(repo, rel); err == nil {
					t.Fatal("link followed during first observation")
				}
			}
		})
	}
}
