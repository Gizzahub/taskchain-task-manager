package boardruntime

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
	"github.com/Gizzahub/taskchain-task-manager/internal/taskstore"
)

const (
	externalReceipt = "board-maintenance-receipt.json"
	pendingName     = "." + externalReceipt + ".pending"
)

type receiptLocation struct {
	path, digest string
	external     bool
}

// Resolve the authority for the actual plan board, not a default tasks directory.
func maintenanceLocation(root, board string) (receiptLocation, error) {
	policy, err := taskstore.ReadActivePolicy(filepath.Join(root, filepath.FromSlash(board)))
	if err != nil {
		return receiptLocation{}, fmt.Errorf("maintenance board policy: %w", err)
	}
	return locationForPolicy(board, policy)
}

func locationForPolicy(board string, policy boardpolicy.Policy) (receiptLocation, error) {
	digest, err := policy.Digest()
	if err != nil {
		return receiptLocation{}, err
	}
	loc := receiptLocation{path: filepath.ToSlash(filepath.Join(board, receiptName)), digest: digest, external: policy.FileRolesEnabled()}
	if loc.external {
		if filepath.Clean(board) == "docs" {
			return receiptLocation{}, fmt.Errorf("receipt directory overlaps board")
		}
		loc.path = "docs/" + externalReceipt
	}
	return loc, nil
}

// A pending receipt survives an interruption between the directory exchange
// and publication. Its presence blocks replay; it is not a success marker.
type pendingReceipt struct {
	name string
	dir  *os.Root
	info os.FileInfo
}

func prepareReceipt(root, board, stage string, data []byte) (*pendingReceipt, error) {
	docs := filepath.Join(root, "docs")
	if err := os.Mkdir(docs, 0755); err != nil && !os.IsExist(err) {
		return nil, err
	}
	info, err := os.Lstat(docs)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("docs must be a real directory")
	}
	boardInfo, err := os.Stat(board)
	if err != nil {
		return nil, err
	}
	if os.SameFile(boardInfo, info) {
		return nil, fmt.Errorf("receipt directory overlaps board")
	}
	dir, err := os.OpenRoot(docs)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			dir.Close()
		}
	}()
	opened, err := dir.Stat(".")
	if err != nil || !os.SameFile(opened, info) {
		return nil, fmt.Errorf("receipt directory changed")
	}
	if _, err := dir.Lstat(externalReceipt); !os.IsNotExist(err) {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("external maintenance receipt already exists")
	}
	existing, err := findPending(dir)
	if err != nil {
		return nil, err
	}
	if existing != "" {
		return nil, fmt.Errorf("pending receipt requires reconciliation")
	}
	before, err := receiptDirID(board)
	if err != nil {
		return nil, err
	}
	after, err := receiptDirID(stage)
	if err != nil {
		return nil, err
	}
	name := pendingFilename(filepath.Base(stage), before, after, data)
	f, err := dir.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if _, err = f.Write(data); err != nil {
		return nil, err
	}
	if err = f.Sync(); err != nil {
		return nil, err
	}
	p := &pendingReceipt{dir: dir, info: fi, name: name}
	if err = p.sync(); err != nil {
		return nil, err
	}
	ok = true
	return p, nil
}

func (p *pendingReceipt) sync() error {
	d, err := p.dir.Open(".")
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// An open Root survives rename. Its contents alone cannot establish that the
// receipt is still reachable at the repository path returned to the caller.
func checkReceiptDir(dir *os.Root) error {
	held, err := dir.Stat(".")
	if err != nil {
		return err
	}
	live, err := os.Lstat(dir.Name())
	if err != nil {
		return fmt.Errorf("receipt directory unavailable: %w", err)
	}
	if !live.IsDir() || !os.SameFile(held, live) {
		return fmt.Errorf("receipt directory changed")
	}
	return nil
}

func (p *pendingReceipt) checkPublished() error {
	if err := checkReceiptDir(p.dir); err != nil {
		return err
	}
	final, err := os.Lstat(filepath.Join(p.dir.Name(), externalReceipt))
	if err != nil {
		return err
	}
	if !os.SameFile(final, p.info) {
		return fmt.Errorf("published receipt changed")
	}
	return checkReceiptDir(p.dir)
}

func (p *pendingReceipt) check() error {
	if err := checkReceiptDir(p.dir); err != nil {
		return err
	}
	fi, err := p.dir.Lstat(p.name)
	if err != nil {
		return err
	}
	if !os.SameFile(fi, p.info) {
		return fmt.Errorf("pending receipt changed")
	}
	return nil
}

func (p *pendingReceipt) discard() error {
	if err := p.check(); err != nil {
		return err
	}
	if err := p.dir.Remove(p.name); err != nil {
		return err
	}
	return p.sync()
}

func (p *pendingReceipt) publish() error {
	if err := p.check(); err != nil {
		return err
	}
	// Link never overwrites another receipt. Keep the pending name until the
	// final entry is durable, including when publication fails after commit.
	if err := p.dir.Link(p.name, externalReceipt); err != nil {
		final, statErr := p.dir.Lstat(externalReceipt)
		if !os.IsExist(err) || statErr != nil || !os.SameFile(final, p.info) {
			return err
		}
	}
	if err := p.sync(); err != nil {
		return err
	}
	if err := p.checkPublished(); err != nil {
		return err
	}
	if err := p.discard(); err != nil {
		return err
	}
	return p.checkPublished()
}

// Binding both directory identities distinguishes an interrupted exchange from
// an identical-looking board, even when the operation changed no file bytes.
func pendingFilename(stage, before, after string, data []byte) string {
	sum := sha256.Sum256([]byte(before + "\x00" + after + "\x00" + string(data)))
	return fmt.Sprintf("%s-%s-%x", pendingName, stage, sum)
}

func findPending(dir *os.Root) (string, error) {
	d, err := dir.Open(".")
	if err != nil {
		return "", err
	}
	defer d.Close()
	names, err := d.Readdirnames(-1)
	if err != nil {
		return "", err
	}
	var found string
	for _, name := range names {
		if !strings.HasPrefix(name, pendingName) {
			continue
		}
		if found != "" {
			return "", fmt.Errorf("ambiguous pending maintenance receipts")
		}
		found = name
	}
	return found, nil
}

// recoverReceipt runs under the original mutation lock after plan, policy and
// HEAD validation. Only the exact directory pair may finish a prior operation.
func recoverReceipt(root, boardRel, digest string) (string, bool, error) {
	docs := filepath.Join(root, "docs")
	info, err := os.Lstat(docs)
	if os.IsNotExist(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if !info.IsDir() {
		return "", false, fmt.Errorf("invalid receipt directory")
	}
	dir, err := os.OpenRoot(docs)
	if err != nil {
		return "", false, err
	}
	defer dir.Close()
	if err := checkReceiptDir(dir); err != nil {
		return "", false, err
	}
	name, err := findPending(dir)
	if err != nil || name == "" {
		return "", false, err
	}
	suffix, ok := strings.CutPrefix(name, pendingName+"-.ce-board-stage-")
	number, _, sep := strings.Cut(suffix, "-")
	if !ok || !sep || number == "" || strings.Trim(number, "0123456789") != "" {
		return "", false, fmt.Errorf("invalid pending receipt name")
	}
	fi, err := dir.Lstat(name)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
		return "", false, fmt.Errorf("invalid pending receipt file")
	}
	data, err := dir.ReadFile(name)
	if err != nil {
		return "", false, err
	}
	var receipt struct{ Plan string }
	if json.Unmarshal(data, &receipt) != nil || receipt.Plan != digest {
		return "", false, fmt.Errorf("pending receipt belongs to another plan or is incomplete")
	}
	board := filepath.Join(root, filepath.FromSlash(boardRel))
	stage := filepath.Join(filepath.Dir(board), ".ce-board-stage-"+number)
	current, err := receiptDirID(board)
	if err != nil {
		return "", false, err
	}
	other, err := receiptDirID(stage)
	if err != nil {
		return "", false, err
	}
	p := pendingReceipt{dir: dir, info: fi, name: name}
	if name == pendingFilename(filepath.Base(stage), other, current, data) {
		parent, err := os.Open(filepath.Dir(board))
		if err != nil {
			return stage, true, err
		}
		defer parent.Close()
		if err = parent.Sync(); err != nil {
			return stage, true, err
		}
		return stage, true, p.publish()
	}
	if name == pendingFilename(filepath.Base(stage), current, other, data) {
		if _, err := dir.Lstat(externalReceipt); !os.IsNotExist(err) {
			return "", false, fmt.Errorf("conflicting final receipt")
		}
		return "", false, p.discard()
	}
	return "", false, fmt.Errorf("pending receipt does not match live exchange directories")
}
