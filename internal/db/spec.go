package db

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"schemo/internal/domain"
)

// kindSpec is where this device reads a collection's API description. Like a draft it never travels:
// a file path means nothing on another device.
const kindSpec domain.EntityType = "spec"

// maxSnapshot bounds what a snapshot unpacks to: it arrives from other devices.
const maxSnapshot = 64 << 20

func specID(workspaceID, collectionID string) string {
	return "spec/" + workspaceID + "/" + collectionID
}

// SpecLink is where this device reads a collection's description; false when it keeps no such place.
func (s *Store) SpecLink(ctx context.Context, workspaceID, collectionID string) (domain.SpecLink, bool, error) {
	row, err := getEntity(ctx, s.conn(ctx), kindSpec, specID(workspaceID, collectionID))
	if errors.Is(err, domain.ErrNotFound) {
		return domain.SpecLink{}, false, nil
	}
	if err != nil {
		return domain.SpecLink{}, false, err
	}
	link, err := decodeData[domain.SpecLink](row)
	if err != nil {
		return domain.SpecLink{}, false, err
	}
	return link, true, nil
}

// SaveSpecLink remembers where this device reads a collection's description.
func (s *Store) SaveSpecLink(ctx context.Context, workspaceID string, link domain.SpecLink) error {
	return s.inTx(ctx, "linking collection "+link.CollectionID, func(tx *writeTx) error {
		data, err := encodeData(link)
		if err != nil {
			return err
		}
		return putEntity(ctx, tx, entity{Kind: kindSpec, ID: specID(workspaceID, link.CollectionID),
			Workspace: workspaceID, Parent: link.CollectionID, Data: data})
	})
}

func dropSpecLinks(ctx context.Context, tx *writeTx, workspaceID string, collections []string) error {
	for _, id := range collections {
		if _, err := tx.ExecContext(ctx, `DELETE FROM entities WHERE id = ?`, specID(workspaceID, id)); err != nil {
			return fmt.Errorf("unlinking collection %s: %w", id, err)
		}
	}
	return nil
}

// SpecSnapshot is what a collection's description said at the last update; nil when none is kept.
func (s *Store) SpecSnapshot(ctx context.Context, collectionID string) (json.RawMessage, error) {
	packed, err := packedSnapshot(ctx, s.conn(ctx), collectionID)
	if err != nil || len(packed) == 0 {
		return nil, err
	}
	return unpack(packed)
}

// packedSnapshot is the snapshot as a collection's row holds it; nil for none or a new collection.
func packedSnapshot(ctx context.Context, q querier, collectionID string) ([]byte, error) {
	row, err := getEntity(ctx, q, domain.EntityCollection, collectionID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	record, err := decodeData[collectionRecord](row)
	return record.SpecSnapshot, err
}

// SaveSpecSnapshot writes what a collection's description said into its row. An unchanged one owes the
// server nothing.
func (s *Store) SaveSpecSnapshot(ctx context.Context, collectionID string, snapshot json.RawMessage) error {
	return s.inTx(ctx, "keeping what the description of "+collectionID+" said", func(tx *writeTx) error {
		row, err := getEntity(ctx, tx, domain.EntityCollection, collectionID)
		if err != nil {
			return err
		}
		record, err := decodeData[collectionRecord](row)
		if err != nil {
			return err
		}
		packed, err := pack(snapshot)
		if err != nil {
			return err
		}
		if bytes.Equal(record.SpecSnapshot, packed) {
			return nil
		}
		record.SpecSnapshot = packed
		if row.Data, err = encodeData(record); err != nil {
			return err
		}
		row.UpdatedAt = 0
		return putEntity(ctx, tx, row)
	})
}

// pack gzips a snapshot, which mirrors the collection's requests and travels in its record. The same
// text packs to the same bytes.
func pack(data []byte) ([]byte, error) {
	var out bytes.Buffer
	zipped := gzip.NewWriter(&out)
	if _, err := zipped.Write(data); err != nil {
		return nil, fmt.Errorf("packing a snapshot: %w", err)
	}
	if err := zipped.Close(); err != nil {
		return nil, fmt.Errorf("packing a snapshot: %w", err)
	}
	return out.Bytes(), nil
}

func unpack(packed []byte) ([]byte, error) {
	zipped, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, fmt.Errorf("unpacking a snapshot: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(zipped, maxSnapshot+1))
	if err != nil {
		return nil, fmt.Errorf("unpacking a snapshot: %w", err)
	}
	if len(data) > maxSnapshot {
		return nil, fmt.Errorf("unpacking a snapshot: more than %d bytes", maxSnapshot)
	}
	return data, nil
}
