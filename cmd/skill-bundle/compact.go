package main

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// The compact layout is a projection of the same committed procedures.
var compactOwners = map[string]string{
	"discovery": "task", "intake": "task", "planning": "task", "workspace": "task",
	"autonomous": "task-execute", "lifecycle": "task-execute",
}

const compactMarker = "<!-- taskchain-task-manager:compact-v1 -->"

func checkLayout(root string, next bundle) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	compact := next["task"] != nil || next["task-execute"] != nil
	for _, entry := range entries {
		name := strings.ToLower(entry.Name())
		if compact && strings.HasPrefix(name, "task-manager-") {
			return fmt.Errorf("refuse mixed skill layouts at %s", filepath.Join(root, entry.Name()))
		}
		if compact || (name != "task" && name != "task-execute") {
			continue
		}
		// A generic reference filename does not identify a product. Do not
		// follow links to inspect an unknown client or install beside an alias.
		dir := filepath.Join(root, entry.Name())
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("cannot identify linked skill %s", dir)
		}
		if !entry.IsDir() {
			continue
		}
		skill := filepath.Join(dir, "SKILL.md")
		info, err := os.Lstat(skill)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("cannot identify non-regular skill %s", skill)
		}
		body, err := os.ReadFile(skill)
		if err != nil {
			return err
		}
		if strings.Contains(string(body), compactMarker) {
			return fmt.Errorf("refuse mixed skill layouts at %s", dir)
		}
	}
	return nil
}

func compact(legacy, profile bundle) (bundle, error) {
	if len(profile) != 2 || len(legacy) != len(compactOwners) {
		return nil, fmt.Errorf("compact layout requires two entry points and six source bundles")
	}
	out := bundle{}
	for _, name := range []string{"task", "task-execute"} {
		entry := profile[name]["SKILL.md"]
		if len(profile[name]) != 1 || strings.TrimSpace(entry) == "" {
			return nil, fmt.Errorf("expected only %s/SKILL.md in compact profile", name)
		}
		out[name] = files{"SKILL.md": entry}
	}
	// Build the complete mapping before rewriting cross-bundle links.
	targets := map[string]string{}
	for short, owner := range compactOwners {
		name := "task-manager-" + short
		source := legacy[name]
		if source["SKILL.md"] == "" {
			return nil, fmt.Errorf("missing %s/SKILL.md", name)
		}
		for rel := range source {
			dest := rel
			switch {
			case rel == "SKILL.md":
				dest = "references/" + short + ".md"
			case short == "workspace" && strings.HasPrefix(rel, "assets/workspace/"):
			case (short == "autonomous" || short == "intake") && strings.HasPrefix(rel, "references/"):
			default:
				return nil, fmt.Errorf("unexpected source file %s/%s", name, rel)
			}
			targets[name+"/"+rel] = owner + "/" + dest
		}
	}
	if targets["task-manager-intake/references/classification.md"] == "" {
		return nil, fmt.Errorf("missing intake classification reference")
	}
	// Entry points link to the real source files so both the checkout and
	// installed profile are navigable.
	profileTargets := map[string]string{}
	for src, dest := range targets {
		profileTargets["skills/"+src] = dest
	}
	for name := range out {
		profileTargets["skill-profiles/compact/"+name+"/SKILL.md"] = name + "/SKILL.md"
	}
	for name, files := range out {
		target := name + "/SKILL.md"
		entry, err := relocateLinks(files["SKILL.md"], "skill-profiles/compact/"+target, target, profileTargets)
		if err != nil {
			return nil, err
		}
		files["SKILL.md"] = entry + "\n" + compactMarker + "\n"
	}
	for src, target := range targets {
		name, rel, _ := strings.Cut(src, "/")
		owner, dest, _ := strings.Cut(target, "/")
		if _, exists := out[owner][dest]; exists {
			return nil, fmt.Errorf("duplicate compact destination %s", target)
		}
		data := legacy[name][rel]
		if rel == "SKILL.md" {
			_, body, ok := strings.Cut(data, "\n---\n")
			if !ok || strings.TrimSpace(body) == "" {
				return nil, fmt.Errorf("missing skill body in %s", src)
			}
			data = strings.TrimPrefix(body, "\n")
		}
		if strings.HasSuffix(rel, ".md") {
			var err error
			data, err = relocateLinks(data, src, target, targets)
			if err != nil {
				return nil, err
			}
		}
		out[owner][dest] = data
	}
	return out, validate(out)
}

func relocateLinks(data, src, target string, targets map[string]string) (string, error) {
	var linkErr error
	result := link.ReplaceAllStringFunc(data, func(match string) string {
		dest, anchor, hasAnchor := strings.Cut(match[2:len(match)-1], "#")
		if dest == "" || strings.Contains(dest, "://") {
			return match
		}
		to, ok := targets[path.Join(path.Dir(src), dest)]
		if !ok || path.IsAbs(dest) {
			linkErr = fmt.Errorf("%s: unresolved reference %s", src, dest)
			return match
		}
		relative, err := filepath.Rel(filepath.FromSlash(path.Dir(target)), filepath.FromSlash(to))
		if err != nil {
			linkErr = err
			return match
		}
		rewritten := filepath.ToSlash(relative)
		if hasAnchor {
			rewritten += "#" + anchor
		}
		return "](" + rewritten + ")"
	})
	return result, linkErr
}
