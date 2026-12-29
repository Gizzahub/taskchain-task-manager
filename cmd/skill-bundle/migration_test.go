package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func conversionFixture(t *testing.T) (string, bundle, bundle) {
	t.Helper()
	legacy, profile := compactFixture()
	compact, err := compact(legacy, profile)
	if err != nil {
		t.Fatal(err)
	}
	delete(legacy, "task-manager-intake")
	root := filepath.Join(t.TempDir(), "skills")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := deploy(root, nil, legacy, true); err != nil {
		t.Fatal(err)
	}
	return root, legacy, compact
}

func assertConversion(t *testing.T, root string, present, absent bundle) {
	t.Helper()
	assertInstalled(t, root, present)
	for name := range absent {
		if err := check(filepath.Join(root, name), nil); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCompactConvertFiveBundles(t *testing.T) {
	root, old, next := conversionFixture(t)
	other := files{"SKILL.md": "unrelated"}
	if err := stage(filepath.Join(root, "other"), other); err != nil {
		t.Fatal(err)
	}
	if err := install(root, old, next, false, true, os.Rename); err != nil {
		t.Fatal(err)
	}
	assertConversion(t, root, old, next)
	for _, pair := range [][2]bundle{{old, next}, {next, old}} {
		if err := install(root, pair[0], pair[1], true, true, os.Rename); err != nil {
			t.Fatal(err)
		}
		assertConversion(t, root, pair[1], pair[0])
		if err := check(filepath.Join(root, "other"), other); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCompactConvertRejectsUnverifiedSourceOrDestination(t *testing.T) {
	for _, name := range []string{"changed", "missing", "unknown", "conflict", "linked", "lock"} {
		t.Run(name, func(t *testing.T) {
			root, old, next := conversionFixture(t)
			file := filepath.Join(root, "task-manager-planning", "SKILL.md")
			var err error
			switch name {
			case "changed":
				err = os.WriteFile(file, []byte("local"), 0600)
			case "missing":
				err = os.Remove(file)
			case "unknown":
				err = stage(filepath.Join(root, "task-manager-extra"), files{"SKILL.md": "extra"})
			case "conflict":
				err = stage(filepath.Join(root, "task"), files{"SKILL.md": "other"})
			case "linked":
				err = os.Symlink("absent", filepath.Join(root, "task-execute"))
			case "lock":
				err = os.Mkdir(filepath.Join(filepath.Dir(root), ".task-manager-skills.lock"), 0700)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := install(root, old, next, true, true, func(string, string) error {
				t.Fatal("moved at least one directory before validation")
				return nil
			}); err == nil {
				t.Fatal("accepted invalid source or destination")
			}
			if err := check(filepath.Join(root, "task-manager-workspace"), old["task-manager-workspace"]); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCompactConvertRollback(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		root, old, next := conversionFixture(t)
		stop := errors.New("second new bundle refused")
		err := install(root, old, next, true, true, func(src, dst string) error {
			if dst == filepath.Join(root, "task-execute") {
				if conflict {
					if err := os.WriteFile(filepath.Join(root, "task", "SKILL.md"), []byte("new work"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				return stop
			}
			return os.Rename(src, dst)
		})
		if !errors.Is(err, stop) {
			t.Fatal(err)
		}
		lock := filepath.Join(filepath.Dir(root), ".task-manager-skills.lock")
		if !conflict {
			assertConversion(t, root, old, next)
			if _, err := os.Lstat(lock); !os.IsNotExist(err) {
				t.Fatal("lock held after successful rollback")
			}
			continue
		}
		if !strings.Contains(err.Error(), "incomplete rollback") {
			t.Fatal(err)
		}
		if _, err := os.Stat(lock); err != nil {
			t.Fatal("lost recovery lock")
		}
		if data, err := os.ReadFile(filepath.Join(root, "task", "SKILL.md")); err != nil || string(data) != "new work" {
			t.Fatal("overwrote a concurrent edit")
		}
		assertInstalled(t, root, old)
	}
}

func TestCompactConversionRequiresExplicitFlags(t *testing.T) {
	root, old, next := conversionFixture(t)
	for _, options := range [][]string{
		{"-from-layout", "legacy", "-layout", "compact"},
		{"-from-layout", "legacy", "-from", "HEAD"},
		{"-from-layout", "legacy", "-from", "HEAD", "-layout", "legacy"},
		{"-from-layout", "", "-from", "HEAD", "-layout", "compact"},
	} {
		if err := run(append([]string{"-dir", root, "-apply"}, options...)); err == nil {
			t.Fatalf("accepted %v", options)
		}
		assertConversion(t, root, old, next)
	}
}

// Exercise the public flags against independent commits, including an older
// source without a compact profile. The current checkout need not have history.
func TestCompactConversionFromCommittedLayout(t *testing.T) {
	root, old, next := conversionFixture(t)
	repo := t.TempDir()
	t.Chdir(repo)
	t.Setenv("GIT_DIR", filepath.Join(repo, ".git"))
	t.Setenv("GIT_WORK_TREE", repo)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(repo, ".git", "index"))
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	command := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s: %v", args, out, err)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func() string {
		command("add", ".")
		command("-c", "user.name=fixture", "-c", "user.email=test@example.invalid", "commit", "-qm", "fixture")
		return command("rev-parse", "HEAD")
	}
	write := func(dir string, b bundle) {
		t.Helper()
		for name, f := range b {
			if err := stage(filepath.Join(dir, name), f); err != nil {
				t.Fatal(err)
			}
		}
	}
	command("init", "-q")
	write("skills", old)
	base := commit()
	full, profile := compactFixture()
	write("skills", full)
	write("skill-profiles/compact", profile)
	target := commit()
	args := []string{"-dir", root, "-from-layout", "legacy", "-from", base, "-layout", "compact", "-to", target}
	if err := run(args); err != nil {
		t.Fatal(err)
	}
	assertConversion(t, root, old, next)
	if err := run(append(args, "-apply")); err != nil {
		t.Fatal(err)
	}
	assertConversion(t, root, next, old)
	if err := run([]string{"-dir", root, "-from-layout", "compact", "-from", target, "-layout", "legacy", "-to", base, "-apply"}); err != nil {
		t.Fatal(err)
	}
	assertConversion(t, root, old, next)
}

func TestCompactFlagExitCodes(t *testing.T) {
	for arg, want := range map[string]int{"-h": 0, "--help": 0, "--invalid": 2, "-dir": 2, "-apply=maybe": 2, "-apply=false": 1} {
		if got := exitCode([]string{arg}); got != want {
			t.Errorf("%s: got %d, want %d", arg, got, want)
		}
	}
}
