// Command skill-bundle deploys committed Task Manager skills from a trusted checkout.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type files map[string]string
type bundle map[string]files

func git(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Stderr = os.Stderr
	b, err := cmd.Output()
	return string(b), err
}

var skillName = regexp.MustCompile(`^task-manager-[a-z0-9-]+$`)
var link = regexp.MustCompile(`\]\(([^)]+)\)`)

func load(ref, layout string) (string, bundle, error) {
	rev, err := git("rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return "", nil, err
	}
	rev = strings.TrimSpace(rev)
	legacy, err := readTree(rev, "skills/")
	if err != nil {
		return "", nil, err
	}
	if err := validate(legacy); err != nil {
		return "", nil, err
	}
	if layout == "legacy" {
		return rev, legacy, nil
	}
	if layout != "compact" {
		return "", nil, fmt.Errorf("unknown layout %q", layout)
	}
	profile, err := readTree(rev, "skill-profiles/compact/")
	if err != nil {
		return "", nil, err
	}
	projected, err := compact(legacy, profile)
	return rev, projected, err
}

func readTree(rev, prefix string) (bundle, error) {
	raw, err := git("ls-tree", "-rz", rev, "--", prefix)
	if err != nil {
		return nil, err
	}
	b := bundle{}
	for _, row := range strings.Split(strings.TrimSuffix(raw, "\x00"), "\x00") {
		if row == "" {
			continue
		}
		meta, file, _ := strings.Cut(row, "\t")
		name, rel, ok := strings.Cut(strings.TrimPrefix(file, prefix), "/")
		if prefix == "skills/" && !strings.HasPrefix(name, "task-manager-") {
			continue
		}
		if !ok || (prefix == "skills/" && !skillName.MatchString(name)) || !fs.ValidPath(rel) || !filepath.IsLocal(filepath.FromSlash(rel)) || strings.Contains(rel, "\\") || !strings.HasPrefix(meta, "100644 blob ") {
			return nil, fmt.Errorf("unsupported bundle entry %q", file)
		}
		content, err := git("cat-file", "blob", strings.TrimPrefix(meta, "100644 blob "))
		if err != nil {
			return nil, err
		}
		if b[name] == nil {
			b[name] = files{}
		}
		b[name][rel] = content
	}
	return b, nil
}

func validate(b bundle) error {
	if len(b) == 0 {
		return errors.New("no skill bundles found; run from the product repository root")
	}
	for name, f := range b {
		if !strings.HasPrefix(f["SKILL.md"], "---\nname: "+name+"\n") {
			return fmt.Errorf("missing or mismatched SKILL.md: %s", name)
		}
		for rel, data := range f {
			if !strings.HasSuffix(rel, ".md") {
				continue
			}
			for _, m := range link.FindAllStringSubmatch(data, -1) {
				dest, _, _ := strings.Cut(m[1], "#")
				if dest == "" || strings.Contains(dest, "://") {
					continue
				}
				key := path.Join(name, path.Dir(rel), dest)
				target, sub, _ := strings.Cut(key, "/")
				if _, ok := b[target][sub]; !ok {
					return fmt.Errorf("%s/%s: unresolved reference %s", name, rel, dest)
				}
			}
		}
	}
	return nil
}

// Include dotfiles and reject unexpected directories, special files and links.
func inspect(dir string) (files, error) {
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("not a real directory: %s", dir)
	}
	out := files{}
	err = fs.WalkDir(os.DirFS(dir), ".", func(rel string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			entries, err := os.ReadDir(filepath.Join(dir, rel))
			if err != nil {
				return err
			}
			if len(entries) == 0 {
				return fmt.Errorf("unexpected empty directory %s/%s", dir, rel)
			}
			return nil
		}
		if !e.Type().IsRegular() {
			return fmt.Errorf("unexpected file type: %s/%s", dir, rel)
		}
		data, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			return err
		}
		out[rel] = string(data)
		return nil
	})
	return out, err
}

func stage(dir string, f files) error {
	for rel, data := range f {
		file := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(file, []byte(data), 0644); err != nil {
			return err
		}
	}
	return check(dir, f)
}

func check(dir string, want files) error {
	got, err := inspect(dir)
	if err != nil {
		return err
	}
	if !maps.Equal(got, want) {
		return fmt.Errorf("unexpected installed contents: %s", dir)
	}
	return nil
}

func plan(root string, old, next bundle) ([]string, error) {
	var changes []string
	if err := checkLayout(root, next); err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(old)) {
		if next[name] == nil {
			return nil, fmt.Errorf("refuse implicit removal of %s", name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(next)) {
		got, err := inspect(filepath.Join(root, name))
		if err != nil {
			return nil, err
		}
		if maps.Equal(got, next[name]) {
			continue
		}
		if !maps.Equal(got, old[name]) {
			return nil, fmt.Errorf("%s differs from both revisions; preserve local changes and reconcile first", name)
		}
		changes = append(changes, name)
		for _, file := range slices.Sorted(maps.Keys(next[name])) {
			if v, ok := got[file]; !ok || v != next[name][file] {
				fmt.Println("write", name+"/"+file)
			}
		}
		for _, file := range slices.Sorted(maps.Keys(got)) {
			if _, ok := next[name][file]; !ok {
				fmt.Println("retire", name+"/"+file)
			}
		}
	}
	return changes, nil
}

func deploy(root string, old, next bundle, apply bool) error {
	return deployWithRename(root, old, next, apply, os.Rename)
}

func deployWithRename(root string, old, next bundle, apply bool, moveDir func(string, string) error) (err error) {
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("destination must be an existing directory, not a link")
	}
	changes, err := plan(root, old, next)
	if err != nil {
		return err
	}
	fmt.Printf("%d bundles to change\n", len(changes))
	if !apply || len(changes) == 0 {
		return nil
	}
	parent := filepath.Dir(root)
	lock := filepath.Join(parent, ".task-manager-skills.lock")
	if err = os.Mkdir(lock, 0700); err != nil {
		return fmt.Errorf("check for another or interrupted deployment: %w", err)
	}
	defer func() { err = errors.Join(err, os.Remove(lock)) }()
	if err = checkLayout(root, next); err != nil {
		return err
	}
	work, err := os.MkdirTemp(parent, ".task-manager-skills-")
	if err != nil {
		return err
	}
	fmt.Println("backup and staging:", work)
	for _, name := range changes {
		if err = stage(filepath.Join(work, "new", name), next[name]); err != nil {
			return err
		}
	}
	if err = os.Mkdir(filepath.Join(work, "old"), 0700); err != nil {
		return err
	}
	type move struct {
		src, dst string
		expected files
	}
	var moves []move
	// Reverse only completed renames whose contents are still ours.
	defer func() {
		if err == nil {
			return
		}
		for i := len(moves) - 1; i >= 0; i-- {
			m := moves[i]
			if e := check(m.dst, m.expected); e != nil {
				err = errors.Join(err, e)
				continue
			}
			if e := check(m.src, nil); e != nil {
				err = errors.Join(err, e)
				continue
			}
			err = errors.Join(err, os.Rename(m.dst, m.src))
		}
	}()
	rename := func(src, dst string, f files) error {
		if e := check(src, f); e != nil {
			return e
		}
		if e := check(dst, nil); e != nil {
			return e
		}
		if e := moveDir(src, dst); e != nil {
			return e
		}
		moves = append(moves, move{src, dst, f})
		return nil
	}
	for _, name := range changes {
		live := filepath.Join(root, name)
		if old[name] != nil {
			if err = rename(live, filepath.Join(work, "old", name), old[name]); err != nil {
				return err
			}
		}
		if err = rename(filepath.Join(work, "new", name), live, next[name]); err != nil {
			return err
		}
	}
	for name, f := range next {
		if err = check(filepath.Join(root, name), f); err != nil {
			return err
		}
	}
	return nil
}

func run() error {
	layout := flag.String("layout", "legacy", "skill layout: legacy or compact")
	root := flag.String("dir", "", "existing client skills directory")
	from := flag.String("from", "", "trusted installed Git revision (omit for new installation)")
	to := flag.String("to", "HEAD", "trusted target Git revision")
	apply := flag.Bool("apply", false, "apply the displayed changes; default is read-only")
	flag.Parse()
	if *root == "" || flag.NArg() != 0 {
		return errors.New("provide -dir and explicit flags only")
	}
	abs, err := filepath.Abs(*root)
	if err != nil {
		return err
	}
	rev, next, err := load(*to, *layout)
	if err != nil {
		return err
	}
	old := bundle{}
	if *from != "" {
		base, b, e := load(*from, *layout)
		if e != nil {
			return e
		}
		old = b
		fmt.Println("baseline", base)
	}
	fmt.Println("target", rev)
	return deploy(abs, old, next, *apply)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
