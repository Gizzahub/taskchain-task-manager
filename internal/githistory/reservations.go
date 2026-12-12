package githistory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/Gizzahub/taskchain-task-manager/internal/cardid"
)

// CE reservations are private to a Git common directory. Never serialize
// issuance rows (they may include checkout paths) or create a missing ledger.
func (s scanner) reservationFloor(ctx context.Context) (uint64, error) {
	common, _, err := s.commonDirectory(ctx)
	if err != nil {
		return 0, err
	}
	root, err := os.OpenRoot(common)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	dir := filepath.Join("ce", "card-id-reservations")
	for _, path := range []string{"ce", dir} {
		info, err := root.Lstat(path)
		if err != nil || !info.IsDir() {
			return 0, fmt.Errorf("expected real directory %s", path)
		}
	}
	read := func(name string) ([]byte, error) {
		path := filepath.Join(dir, name)
		info, err := root.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("expected regular file %s", path)
		}
		file, err := root.Open(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		opened, err := file.Stat()
		if err != nil || !os.SameFile(info, opened) {
			return nil, errors.New("reservation file changed")
		}
		raw, err := io.ReadAll(io.LimitReader(file, maxOutput+1))
		if err != nil {
			return nil, err
		}
		if len(raw) > maxOutput {
			return nil, errors.New("reservation file exceeds 64 MiB")
		}
		return raw, nil
	}
	highest, err := read("highest.json")
	if err != nil {
		return 0, err
	}
	log, err := read("issuance.log")
	if err != nil {
		return 0, err
	}
	return parseReservationFloor(highest, log)
}

func reservationObject(raw []byte) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, e := d.Token(); e != nil || t != json.Delim('{') {
		return nil, errors.New("expected reservation object")
	}
	obj := map[string]json.RawMessage{}
	for d.More() {
		t, e := d.Token()
		key, ok := t.(string)
		if e != nil || !ok || obj[key] != nil {
			return nil, errors.New("invalid or duplicate reservation field")
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return nil, err
		}
		obj[key] = value
	}
	if _, err := d.Token(); err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errors.New("trailing reservation data")
	}
	return obj, nil
}

func parseReservationFloor(highest, log []byte) (uint64, error) {
	var floor uint64
	observe := func(prefix string, raw json.RawMessage) error {
		n, err := strconv.ParseUint(string(raw), 10, 64)
		if err != nil || n > cardid.MaxCardNumber {
			return errors.New("invalid reservation number")
		}
		if _, err := cardid.Parse(prefix + "-1"); err != nil {
			return err
		}
		floor = max(floor, n)
		return nil
	}
	obj, err := reservationObject(highest)
	if err != nil {
		return 0, fmt.Errorf("highest.json: %w", err)
	}
	for prefix, raw := range obj {
		if err := observe(prefix, raw); err != nil {
			return 0, fmt.Errorf("highest.json: %w", err)
		}
	}
	for line := 1; len(log) > 0; line++ {
		var row []byte
		row, log, _ = bytes.Cut(log, []byte("\n"))
		fields, err := reservationObject(row)
		var prefix string
		if err != nil || json.Unmarshal(fields["prefix"], &prefix) != nil || observe(prefix, fields["number"]) != nil {
			return 0, fmt.Errorf("invalid issuance.log row %d", line)
		}
	}
	return floor, nil
}
