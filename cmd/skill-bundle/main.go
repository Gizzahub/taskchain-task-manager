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

// A layout change retires only an exact, complete installation. Require every
// new name to be absent and reject extra product names, including case aliases.
func checkConversion(root string, source, destination bundle) error {
	for _, name := range slices.Sorted(maps.Keys(source)) {
		expected := source[name]
		if expected == nil || destination[name] != nil {
			return fmt.Errorf("invalid layout change for %s", name)
		}
		if err := check(filepath.Join(root, name), expected); err != nil {
			return err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(destination)) {
		if err := check(filepath.Join(root, name), nil); err != nil {
			return err
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := strings.ToLower(entry.Name())
		if (name == "task" || name == "task-execute" || strings.HasPrefix(name, "task-manager-")) && source[entry.Name()] == nil {
			return fmt.Errorf("unexpected skill during layout change: %s", entry.Name())
		}
	}
	return nil
}

func conversionPlan(root string, old, next bundle) ([]string, error) {
	if len(old) == 0 || len(next) == 0 {
		return nil, errors.New("layout change requires both installations")
	}
	if err := checkConversion(root, old, next); err != nil {
		return nil, err
	}
	var changes []string
	for _, name := range slices.Sorted(maps.Keys(old)) {
		changes = append(changes, name)
		for _, file := range slices.Sorted(maps.Keys(old[name])) {
			fmt.Println("retire", name+"/"+file)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(next)) {
		changes = append(changes, name)
		for _, file := range slices.Sorted(maps.Keys(next[name])) {
			fmt.Println("write", name+"/"+file)
		}
	}
	return changes, nil
}

func deploy(root string, old, next bundle, apply bool) error {
	return deployWithRename(root, old, next, apply, os.Rename)
}

func deployWithRename(root string, old, next bundle, apply bool, moveDir func(string, string) error) error {
	return install(root, old, next, apply, false, moveDir)
}

func install(root string, old, next bundle, apply, convert bool, moveDir func(string, string) error) (err error) {
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("destination must be an existing directory, not a link")
	}
	makePlan := plan
	if convert {
		makePlan = conversionPlan
	}
	changes, err := makePlan(root, old, next)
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
	keepLock := false
	defer func() {
		if !keepLock {
			err = errors.Join(err, os.Remove(lock))
		}
	}()
	lockedRoot, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if !os.SameFile(info, lockedRoot) || !lockedRoot.IsDir() {
		return errors.New("installation directory changed before deployment")
	}
	if convert {
		err = checkConversion(root, old, next)
	} else {
		err = checkLayout(root, next)
	}
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp(parent, ".task-manager-skills-")
	if err != nil {
		return err
	}
	fmt.Println("backup and staging:", work)
	for _, name := range changes {
		if next[name] == nil {
			continue
		}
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
		var recovery error
		for i := len(moves) - 1; i >= 0; i-- {
			m := moves[i]
			if e := check(m.dst, m.expected); e != nil {
				recovery = errors.Join(recovery, e)
				continue
			}
			if e := check(m.src, nil); e != nil {
				recovery = errors.Join(recovery, e)
				continue
			}
			recovery = errors.Join(recovery, os.Rename(m.dst, m.src))
		}
		if recovery != nil {
			keepLock = true
			err = errors.Join(err, fmt.Errorf("incomplete rollback, retained %s: %w", lock, recovery))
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
		if next[name] != nil {
			err = rename(filepath.Join(work, "new", name), live, next[name])
		}
		if err != nil {
			return err
		}
	}
	if convert {
		return checkConversion(root, next, old)
	}
	for name, f := range next {
		if err = check(filepath.Join(root, name), f); err != nil {
			return err
		}
	}
	return nil
}

type flagError struct{ error }

func run(args []string) error {
	flags := flag.NewFlagSet("skill-bundle", flag.ContinueOnError)
	fromLayout := flags.String("from-layout", "", "explicit previous layout for a layout change")
	layout := flags.String("layout", "legacy", "skill layout: legacy or compact")
	root := flags.String("dir", "", "existing client skills directory")
	from := flags.String("from", "", "trusted installed Git revision (omit for new installation)")
	to := flags.String("to", "HEAD", "trusted target Git revision")
	apply := flags.Bool("apply", false, "apply the displayed changes; default is read-only")
	if err := flags.Parse(args); err != nil {
		return flagError{err}
	}
	if *root == "" || flags.NArg() != 0 {
		return errors.New("provide -dir and explicit flags only")
	}
	explicit := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	convert := explicit["from-layout"]
	if convert && (!explicit["layout"] || *from == "" || *fromLayout == "" || *fromLayout == *layout) {
		return errors.New("layout change requires -from, -from-layout and a different explicit -layout")
	}
	if !convert {
		*fromLayout = *layout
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
		base, b, e := load(*from, *fromLayout)
		if e != nil {
			return e
		}
		if convert && base != *from {
			return errors.New("layout change requires the full installed commit ID in -from")
		}
		old = b
		fmt.Println("baseline", base)
	}
	fmt.Println("target", rev)
	return install(abs, old, next, *apply, convert, os.Rename)
}

func exitCode(args []string) int {
	err := run(args)
	if parse, ok := err.(flagError); ok {
		// Parse has already printed usage or the syntax diagnostic.
		if parse.error == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func main() {
	os.Exit(exitCode(os.Args[1:]))
}
