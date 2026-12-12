package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Gizzahub/taskchain-task-manager/internal/taskstore"
)

const beadsImportManifestLimit = 8 << 20

type beadsImportMapping struct {
	ExternalID     string   `json:"externalId"`
	TaskID         string   `json:"taskId"`
	Path           string   `json:"path"`
	CardSHA256     string   `json:"cardSha256"`
	UnmappedFields []string `json:"unmappedFields"`
}
type beadsImportManifest struct {
	Version      int                  `json:"version"`
	Kind         string               `json:"kind"`
	SourceSHA256 string               `json:"sourceSha256"`
	Cards        []beadsImportMapping `json:"cards"`
}

func runBeadsImport(args []string, out, errOut io.Writer) int {
	flags := flag.NewFlagSet("beads-import", flag.ContinueOnError)
	flags.SetOutput(errOut)
	file := flags.String("file", "", "Beads JSONL export")
	dest := flags.String("out", "", "new absolute private directory")
	jsonOut := flags.Bool("json", false, "emit JSON result")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *file == "" || *file == "-" || !filepath.IsAbs(*dest) || !*jsonOut || flags.NArg() != 0 {
		fmt.Fprintln(errOut, "expected beads-import --file <jsonl> --out <new-absolute-directory> --json")
		return 2
	}
	source, err := readBeadsImportSource(*file)
	if err != nil {
		fmt.Fprintln(errOut, "beads-import:", err)
		return 1
	}
	bundle, err := convertBeads(source)
	if err != nil {
		fmt.Fprintln(errOut, "beads-import:", err)
		return 1
	}
	location, err := writeBeadsImport(*dest, bundle)
	if err != nil {
		fmt.Fprintln(errOut, "beads-import:", err)
		return 1
	}
	result := struct {
		Version      int    `json:"version"`
		Directory    string `json:"directory"`
		Board        string `json:"board"`
		SourceSHA256 string `json:"sourceSha256"`
		Cards        int    `json:"cards"`
	}{1, location, filepath.Join(location, "tasks"), bundle.SourceSHA256, len(bundle.Cards)}
	if err := json.NewEncoder(out).Encode(result); err != nil {
		fmt.Fprintln(errOut, "beads-import: output failed after publication; inspect", location, ":", err)
		return 1
	}
	return 0
}

func readBeadsImportSource(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, beadsInventoryLimit+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > beadsInventoryLimit {
		return nil, errors.New("input exceeds size limit")
	}
	return raw, nil
}

func writeBeadsImport(destination string, bundle beadsConversionBundle) (location string, err error) {
	if !filepath.IsAbs(destination) {
		return "", errors.New("destination must be absolute")
	}
	dest := filepath.Clean(destination)
	if dest == string(filepath.Separator) {
		return "", errors.New("destination must name a new directory")
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(dest))
	if err != nil {
		return "", fmt.Errorf("resolve parent: %w", err)
	}
	// A new child must not be placed inside any initialized TaskChain board.
	for p := parent; ; p = filepath.Dir(p) {
		_, gitErr := os.Lstat(filepath.Join(p, ".git"))
		if gitErr == nil {
			return "", errors.New("destination must be outside Git worktrees")
		}
		if !errors.Is(gitErr, os.ErrNotExist) {
			return "", fmt.Errorf("inspect Git ancestor: %w", gitErr)
		}
		_, statErr := os.Lstat(filepath.Join(p, ".task-manager-ids.json"))
		if statErr == nil {
			return "", errors.New("destination is inside an existing TaskChain board")
		}
		if !errors.Is(statErr, os.ErrNotExist) {
			return "", fmt.Errorf("inspect board ancestor: %w", statErr)
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	parentRoot, err := os.OpenRoot(parent)
	if err != nil {
		return "", err
	}
	defer parentRoot.Close()
	name := filepath.Base(dest)
	if err := parentRoot.Mkdir(name, 0700); err != nil {
		return "", fmt.Errorf("create new directory: %w", err)
	}
	location = filepath.Join(parent, name)
	defer func() {
		if err != nil {
			err = fmt.Errorf("incomplete import retained at %s: %w", location, err)
		}
	}()
	root, err := parentRoot.OpenRoot(name)
	if err != nil {
		return location, err
	}
	defer root.Close()
	if err := writeBeadsPrivate(root, "source.jsonl", bundle.SourceBytes); err != nil {
		return location, err
	}
	stage := filepath.Join(location, ".tasks-incomplete")
	if err := taskstore.Init(stage); err != nil {
		return location, fmt.Errorf("initialize isolated board: %w", err)
	}
	if err := root.Chmod(".tasks-incomplete", 0700); err != nil {
		return location, err
	}
	if err := root.Chmod(".tasks-incomplete/todo", 0700); err != nil {
		return location, err
	}
	if err := root.Chmod(".tasks-incomplete/.task-manager-ids.json", 0600); err != nil {
		return location, err
	}
	if err := root.Mkdir(".tasks-incomplete/done", 0700); err != nil {
		return location, err
	}
	ids := make([]string, 0, len(bundle.Cards))
	manifest := beadsImportManifest{Version: 1, Kind: "beads-isolated-import", SourceSHA256: bundle.SourceSHA256, Cards: []beadsImportMapping{}}
	for _, c := range bundle.Cards {
		ids = append(ids, c.TaskID)
	}
	if len(ids) > 0 {
		if _, err := taskstore.ReserveIDs(stage, ids, false); err != nil {
			return location, fmt.Errorf("reserve IDs: %w", err)
		}
	}
	// The native ID writer may replace the initial ledger.
	if err := root.Chmod(".tasks-incomplete/.task-manager-ids.json", 0600); err != nil {
		return location, err
	}
	for _, c := range bundle.Cards {
		if !strings.HasPrefix(c.TaskID, "TASK-") || strings.ContainsAny(c.TaskID, "/\\") ||
			(c.Path != "todo/"+c.TaskID+".md" && c.Path != "done/"+c.TaskID+".md") {
			return location, errors.New("invalid converted card path")
		}
		if err := writeBeadsPrivate(root, ".tasks-incomplete/"+c.Path, []byte(c.Content)); err != nil {
			return location, err
		}
		sum := sha256.Sum256([]byte(c.Content))
		manifest.Cards = append(manifest.Cards, beadsImportMapping{c.ExternalID, c.TaskID, c.Path, hex.EncodeToString(sum[:]), c.UnmappedFields})
	}
	entries, err := taskstore.ListReadOnly(stage)
	if err != nil {
		return location, fmt.Errorf("validate isolated board: %w", err)
	}
	if len(entries) != len(bundle.Cards) {
		return location, errors.New("isolated board card count mismatch")
	}
	if _, err := taskstore.Ready(stage); err != nil {
		return location, fmt.Errorf("validate isolated dependency graph: %w", err)
	}
	metadata, err := json.Marshal(manifest)
	if err != nil {
		return location, err
	}
	if len(metadata) > beadsImportManifestLimit {
		return location, errors.New("manifest exceeds size limit")
	}
	if err := writeBeadsPrivate(root, "manifest.json", metadata); err != nil {
		return location, err
	}
	recovered, err := recoverBeadsBytes(root, false)
	if err != nil || !bytes.Equal(recovered, bundle.SourceBytes) {
		return location, errors.New("source backup verification failed")
	}
	// A single no-replace rename exposes the validated board only after backups exist.
	if err := publishBeadsBoard(location); err != nil {
		return location, fmt.Errorf("publish isolated board: %w", err)
	}
	return location, nil
}

func writeBeadsPrivate(root *os.Root, path string, data []byte) error {
	file, err := root.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	if err := file.Chmod(0600); err != nil {
		_ = file.Close()
		return err
	}
	_, writeErr := file.Write(data)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

func runBeadsRecoverSource(args []string, out, errOut io.Writer) int {
	flags := flag.NewFlagSet("beads-recover-source", flag.ContinueOnError)
	flags.SetOutput(errOut)
	dir := flags.String("dir", "", "completed isolated import directory")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if !filepath.IsAbs(*dir) || flags.NArg() != 0 {
		fmt.Fprintln(errOut, "expected beads-recover-source --dir <absolute-import-directory>")
		return 2
	}
	root, err := os.OpenRoot(*dir)
	if err != nil {
		fmt.Fprintln(errOut, "beads-recover-source:", err)
		return 1
	}
	defer root.Close()
	raw, err := recoverBeadsBytes(root, true)
	if err != nil {
		fmt.Fprintln(errOut, "beads-recover-source:", err)
		return 1
	}
	n, err := out.Write(raw)
	if err == nil && n != len(raw) {
		err = io.ErrShortWrite
	}
	if err != nil {
		fmt.Fprintln(errOut, "beads-recover-source: output failed:", err)
		return 1
	}
	return 0
}
func recoverBeadsBytes(root *os.Root, requireBoard bool) ([]byte, error) {
	if requireBoard {
		info, err := root.Lstat("tasks")
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("completed board missing")
		}
	}
	info, err := root.Lstat("manifest.json")
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("manifest missing or not regular")
	}
	f, err := root.Open("manifest.json")
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(f, beadsImportManifestLimit+1))
	closeErr := f.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return nil, err
	}
	if len(data) > beadsImportManifestLimit || validateBeadsJSON(data) != nil {
		return nil, errors.New("invalid manifest")
	}
	var manifest beadsImportManifest
	if err := json.Unmarshal(data, &manifest); err != nil || manifest.Version != 1 || manifest.Kind != "beads-isolated-import" || len(manifest.SourceSHA256) != 64 {
		return nil, errors.New("invalid manifest")
	}
	info, err = root.Lstat("source.jsonl")
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("source missing or not regular")
	}
	f, err = root.Open("source.jsonl")
	if err != nil {
		return nil, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(f, beadsInventoryLimit+1))
	closeErr = f.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	if len(raw) > beadsInventoryLimit || hex.EncodeToString(sum[:]) != manifest.SourceSHA256 {
		return nil, errors.New("source SHA-256 mismatch")
	}
	return raw, nil
}
