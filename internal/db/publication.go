package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"schemo/internal/domain"
)

// This device's record of the workspace's pages, not synced, so a window shows the state offline.

const selectPublications = `
	SELECT collection_id, workspace_id, publication_id, slug, public_url, visibility, status,
	       revision, content_hash, environment_name, can_manage, pending_unpublish, updated_at,
	       outline, changes, options, noted_hash
	FROM publications`

// Publication is what is known about a collection's page, and whether anything is known at all. A
// collection nobody published answers nothing rather than an error.
func (s *Store) Publication(
	ctx context.Context,
	collectionID string,
) (domain.Publication, bool, error) {
	held, err := scanPublication(s.db.QueryRowContext(ctx,
		selectPublications+` WHERE collection_id = ?`, collectionID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Publication{}, false, nil
	}
	if err != nil {
		return domain.Publication{}, false, fmt.Errorf("reading a publication: %w", err)
	}
	return held, true, nil
}

// OfWorkspace is every page this device knows of in a workspace, newest first.
func (s *Store) OfWorkspace(ctx context.Context, workspace string) ([]domain.Publication, error) {
	held, err := queryAll(ctx, s.db, scanPublication, selectPublications+`
	WHERE workspace_id = ?
	ORDER BY updated_at DESC, collection_id`, workspace)
	if err != nil {
		return nil, fmt.Errorf("listing publications: %w", err)
	}
	return held, nil
}

// AwaitingUnpublish is what a takedown never reached the server about, oldest first: a page taken
// down off the network is one this device owes the server an answer for.
func (s *Store) AwaitingUnpublish(ctx context.Context) ([]domain.Publication, error) {
	held, err := queryAll(ctx, s.db, scanPublication, selectPublications+`
	WHERE pending_unpublish = 1 AND publication_id <> ''
	ORDER BY updated_at`)
	if err != nil {
		return nil, fmt.Errorf("listing the takedowns owed: %w", err)
	}
	return held, nil
}

// SavePublication stores the server's answer, keyed by collection, so republishing replaces the old row.
func (s *Store) SavePublication(ctx context.Context, held domain.Publication) error {
	if held.UpdatedAt == 0 {
		held.UpdatedAt = now()
	}
	err := upsert(ctx, s.db, "publications", []column{
		{"collection_id", held.CollectionID},
		{"workspace_id", held.WorkspaceID},
		{"publication_id", held.ID},
		{"slug", held.Slug},
		{"public_url", held.URL},
		{"visibility", held.Visibility},
		{"status", held.Status},
		{"revision", held.Revision},
		{"content_hash", held.ContentHash},
		{"environment_name", held.EnvironmentName},
		{"can_manage", held.CanManage},
		{"pending_unpublish", held.PendingUnpublish},
		{"updated_at", held.UpdatedAt},
	}, "collection_id")
	if err != nil {
		return fmt.Errorf("saving a publication: %w", err)
	}
	return nil
}

// SavePublished stores what a page's document says, kept here so a window reads it offline: its
// outline, changelog and options, and the content hash of the document they were read from.
func (s *Store) SavePublished(
	ctx context.Context,
	collectionID, hash string,
	outline []domain.OutlineItem,
	changes []domain.PageRelease,
	options domain.PublicationOptions,
	environmentNames []string,
) error {
	encodedOutline, err := json.Marshal(outline)
	if err != nil {
		return fmt.Errorf("saving publication %s: %w", collectionID, err)
	}
	encodedChanges, err := json.Marshal(changes)
	if err != nil {
		return fmt.Errorf("saving publication %s: %w", collectionID, err)
	}
	encodedOptions, err := json.Marshal(publicationSettings{PublicationOptions: options, EnvironmentNames: environmentNames})
	if err != nil {
		return fmt.Errorf("saving publication %s: %w", collectionID, err)
	}
	_, err = s.db.ExecContext(ctx, `
	UPDATE publications
	SET outline = :outline, changes = :changes, options = :options, noted_hash = :hash
	WHERE collection_id = :collection`,
		sql.Named("outline", string(encodedOutline)),
		sql.Named("changes", string(encodedChanges)),
		sql.Named("options", string(encodedOptions)),
		sql.Named("hash", hash),
		sql.Named("collection", collectionID))
	if err != nil {
		return fmt.Errorf("saving publication %s: %w", collectionID, err)
	}
	return nil
}

// ForgetPublication drops the local record without taking the page down; not offered to users, as a
// forgotten page would be republished at a new address.
func (s *Store) ForgetPublication(ctx context.Context, collectionID string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM publications WHERE collection_id = ?`, collectionID); err != nil {
		return fmt.Errorf("forgetting a publication: %w", err)
	}
	return nil
}

type publicationSettings struct {
	domain.PublicationOptions
	EnvironmentNames []string `json:"environmentNames"`
}

// scanPublication reads one row of selectPublications. The workspace is read back with the rest
// because a row read here is written again: a takedown is the same row with two fields changed.
func scanPublication(row rowScanner) (domain.Publication, error) {
	var (
		held                      domain.Publication
		outline, changes, options string
		settings                  publicationSettings
	)
	err := row.Scan(&held.CollectionID, &held.WorkspaceID, &held.ID, &held.Slug, &held.URL,
		&held.Visibility, &held.Status, &held.Revision, &held.ContentHash, &held.EnvironmentName,
		&held.CanManage, &held.PendingUnpublish, &held.UpdatedAt, &outline, &changes, &options,
		&held.NotedHash)
	if err != nil {
		return domain.Publication{}, err
	}

	// A row from a device that has not published through this build holds nothing here.
	for _, part := range []struct {
		raw  string
		into any
	}{
		{outline, &held.Outline},
		{changes, &held.Changes},
		{options, &settings},
	} {
		if part.raw == "" {
			continue
		}
		if err := json.Unmarshal([]byte(part.raw), part.into); err != nil {
			return domain.Publication{}, fmt.Errorf("reading publication %s: %w", held.CollectionID, err)
		}
	}
	if options != "" {
		held.Options = &settings.PublicationOptions
		held.EnvironmentNames = settings.EnvironmentNames
	}
	return held, nil
}
