package githistory

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/Gizzahub/taskchain-task-manager/internal/card"
)

func (s scanner) readBlobs(ctx context.Context, oids []string, declared map[string]bool) ([]string, error) {
	if len(oids) == 0 {
		return []string{}, nil
	}
	raw, err := s.run(ctx, strings.Join(oids, "\n")+"\n", "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	return parseDeclaredBlobs(raw, oids, declared)
}

func parseBlobs(raw []byte, oids []string) ([]string, error) {
	return parseDeclaredBlobs(raw, oids, nil)
}

func parseDeclaredBlobs(raw []byte, oids []string, declared map[string]bool) ([]string, error) {
	set := map[string]bool{}
	index := declarationIndex{ids: declared}
	err := walkBlobs(raw, oids, func(body []byte) error {
		if declared != nil {
			if err := index.add(card.HistoricalID(body)); err != nil {
				return err
			}
		}
		ids, err := CandidateIDs(body)
		if err != nil {
			return err
		}
		for _, id := range ids {
			set[id] = true
		}
		if len(set) > 65536 {
			return errors.New("history exceeds 65536 IDs")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, nil
}

func walkBlobs(raw []byte, oids []string, visit func([]byte) error) error {
	r := bufio.NewReader(bytes.NewReader(raw))
	var total int64
	for _, oid := range oids {
		header, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		fields := strings.Fields(header)
		if len(fields) != 3 || fields[0] != oid || fields[1] != "blob" {
			return errors.New("unexpected Git blob response")
		}
		size, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil || size < 0 || size > 16<<20 || total > maxOutput-size {
			return errors.New("invalid or oversized Git blob")
		}
		total += size
		body := make([]byte, int(size)+1)
		if _, err := io.ReadFull(r, body); err != nil {
			return err
		}
		if body[len(body)-1] != '\n' {
			return errors.New("invalid Git blob delimiter")
		}
		if err := visit(body[:size]); err != nil {
			return err
		}

	}
	if _, err := r.ReadByte(); err != io.EOF {
		return errors.New("trailing Git blob response")
	}
	return nil
}

// Keep the index bounded independently of the caller's blob deduplication.
type declarationIndex struct {
	ids  map[string]bool
	size int
}

func (d *declarationIndex) add(raw string) error {
	if raw == "" {
		return nil
	}
	key := identityKey(raw)
	if d.ids[key] {
		return nil
	}
	if len(d.ids) >= 65536 || len(key) > maxOutput-d.size {
		return errors.New("card declarations exceed 65536 IDs or 64 MiB")
	}
	d.ids[key] = true
	d.size += len(key)
	return nil
}
