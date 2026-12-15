package boardruntime

import (
	"fmt"
	"os"
	"path/filepath"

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
	dir  *os.Root
	info os.FileInfo
}

func prepareReceipt(root, board string, data []byte) (*pendingReceipt, error) {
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
	f, err := dir.OpenFile(pendingName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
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
	p := &pendingReceipt{dir: dir, info: fi}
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

func (p *pendingReceipt) check() error {
	fi, err := p.dir.Lstat(pendingName)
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
	if err := p.dir.Remove(pendingName); err != nil {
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
	if err := p.dir.Link(pendingName, externalReceipt); err != nil {
		return err
	}
	if err := p.sync(); err != nil {
		return err
	}
	return p.discard()
}
