package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"

	"github.com/Gizzahub/taskchain-task-manager/internal/taskstore"
)

type beadsVerifyResult struct {
	Version           int    `json:"version"`
	Kind              string `json:"kind"`
	SourceSHA256      string `json:"sourceSha256"`
	Cards             int    `json:"cards"`
	Authenticated     bool   `json:"authenticated"`
	CutoverAuthorized bool   `json:"cutoverAuthorized"`
}

func runBeadsVerifyImport(args []string, out, errOut io.Writer) int {
	flags := flag.NewFlagSet("beads-verify-import", flag.ContinueOnError)
	flags.SetOutput(errOut)
	dir := flags.String("dir", "", "completed isolated import directory")
	jsonOut := flags.Bool("json", false, "emit JSON verification report")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if !filepath.IsAbs(*dir) || !*jsonOut || flags.NArg() != 0 {
		fmt.Fprintln(errOut, "expected beads-verify-import --dir <import-directory> --json")
		return 2
	}
	result, err := verifyBeadsImport(*dir)
	if err != nil {
		fmt.Fprintln(errOut, "beads-verify-import:", err)
		return 1
	}
	if err := json.NewEncoder(out).Encode(result); err != nil {
		fmt.Fprintln(errOut, "beads-verify-import:", err)
		return 1
	}
	return 0
}

func verifyBeadsImport(dir string) (beadsVerifyResult, error) {
	result := beadsVerifyResult{}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return result, errors.New("import root is missing, not a directory, or a symlink")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return result, err
	}
	defer root.Close()
	rootInfo, err := root.Stat(".")
	if err != nil || !os.SameFile(info, rootInfo) {
		return result, errors.New("import root identity changed")
	}
	source, err := readBeadsVerifyFile(root, "source.jsonl", beadsInventoryLimit)
	if err != nil {
		return result, err
	}
	bundle, err := convertBeads(source)
	if err != nil {
		return result, fmt.Errorf("reconvert source: %w", err)
	}
	before, err := checkBeadsImportFiles(root, bundle)
	if err != nil {
		return result, err
	}
	ids := make([]string, 0, len(bundle.Cards))
	for _, c := range bundle.Cards {
		ids = append(ids, c.TaskID)
	}
	if err := taskstore.VerifyIsolatedImportReadOnly(filepath.Join(dir, "tasks"), ids); err != nil {
		return result, fmt.Errorf("native board: %w", err)
	}
	after, err := checkBeadsImportFiles(root, bundle)
	if err != nil {
		return result, err
	}
	if before != after {
		return result, errors.New("import changed during verification")
	}
	endInfo, err := os.Lstat(dir)
	if err != nil || !os.SameFile(info, endInfo) || !endInfo.IsDir() || endInfo.Mode()&os.ModeSymlink != 0 {
		return result, errors.New("import root identity changed")
	}
	return beadsVerifyResult{Version: 1, Kind: "beads-isolated-import-verification", SourceSHA256: bundle.SourceSHA256, Cards: len(bundle.Cards)}, nil
}

func checkBeadsImportFiles(root *os.Root, bundle beadsConversionBundle) ([32]byte, error) {
	var zero [32]byte
	h := sha256.New()
	if err := verifyBeadsNames(root, ".", []string{"source.jsonl", "manifest.json", "tasks"}); err != nil {
		return zero, err
	}
	if err := verifyBeadsNames(root, "tasks", []string{".task-manager-ids.json", "todo", "done"}); err != nil {
		return zero, err
	}
	expectedByZone := map[string][]string{"todo": {}, "done": {}}
	for _, c := range bundle.Cards {
		zone := filepath.Dir(c.Path)
		if zone != "todo" && zone != "done" {
			return zero, errors.New("invalid generated path")
		}
		expectedByZone[zone] = append(expectedByZone[zone], filepath.Base(c.Path))
	}
	for _, zone := range []string{"todo", "done"} {
		if err := verifyBeadsNames(root, "tasks/"+zone, expectedByZone[zone]); err != nil {
			return zero, err
		}
	}
	raw, err := readBeadsVerifyFile(root, "source.jsonl", beadsInventoryLimit)
	if err != nil {
		return zero, err
	}
	if !bytes.Equal(raw, bundle.SourceBytes) {
		return zero, errors.New("source changed")
	}
	hashBeadsFile(h, "source.jsonl", raw)
	data, err := readBeadsVerifyFile(root, "manifest.json", beadsImportManifestLimit)
	if err != nil {
		return zero, err
	}
	if err := validateBeadsJSON(data); err != nil {
		return zero, fmt.Errorf("manifest: %w", err)
	}
	var actual beadsImportManifest
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&actual); err != nil {
		return zero, fmt.Errorf("manifest: %w", err)
	}
	want := beadsImportManifest{Version: 1, Kind: "beads-isolated-import", SourceSHA256: bundle.SourceSHA256, Cards: []beadsImportMapping{}}
	for _, c := range bundle.Cards {
		sum := sha256.Sum256([]byte(c.Content))
		want.Cards = append(want.Cards, beadsImportMapping{ExternalID: c.ExternalID, TaskID: c.TaskID, Path: c.Path, CardSHA256: hex.EncodeToString(sum[:]), UnmappedFields: c.UnmappedFields})
	}
	if !reflect.DeepEqual(actual, want) {
		return zero, errors.New("manifest differs from regenerated mapping")
	}
	hashBeadsFile(h, "manifest.json", data)
	ledger, err := readBeadsVerifyFile(root, "tasks/.task-manager-ids.json", 1<<20)
	if err != nil {
		return zero, err
	}
	hashBeadsFile(h, "tasks/.task-manager-ids.json", ledger)
	for _, c := range bundle.Cards {
		path := "tasks/" + c.Path
		data, err := readBeadsVerifyFile(root, path, len(c.Content))
		if err != nil {
			return zero, err
		}
		if !bytes.Equal(data, []byte(c.Content)) {
			return zero, fmt.Errorf("card %s differs from regenerated content", c.Path)
		}
		hashBeadsFile(h, path, data)
	}
	copy(zero[:], h.Sum(nil))
	return zero, nil
}

func verifyBeadsNames(root *os.Root, dir string, expected []string) error {
	info, err := root.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is missing, not a directory, or a symlink", dir)
	}
	f, err := root.Open(dir)
	if err != nil {
		return err
	}
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		f.Close()
		return fmt.Errorf("%s identity changed", dir)
	}
	entries, readErr := f.ReadDir(-1)
	closeErr := f.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	want := append([]string{}, expected...)
	sort.Strings(names)
	sort.Strings(want)
	if !reflect.DeepEqual(names, want) {
		return fmt.Errorf("%s contains missing or unexpected entries", dir)
	}
	return nil
}
func readBeadsVerifyFile(root *os.Root, name string, maxBytes int) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > int64(maxBytes) {
		return nil, fmt.Errorf("%s is missing, not regular, or too large", name)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		f.Close()
		return nil, fmt.Errorf("%s identity changed", name)
	}
	raw, readErr := io.ReadAll(io.LimitReader(f, int64(maxBytes)+1))
	closeErr := f.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return nil, err
	}
	if len(raw) > maxBytes {
		return nil, fmt.Errorf("%s too large", name)
	}
	return raw, nil
}
func hashBeadsFile(h hash.Hash, name string, data []byte) {
	sum := sha256.Sum256(data)
	fmt.Fprintf(h, "%d:%s:%x\n", len(name), name, sum)
}
