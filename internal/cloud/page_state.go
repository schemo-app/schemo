package cloud

import (
	"context"
	"schemo/internal/domain"

	snapshotv1 "github.com/schemo-app/proto/snapshot/v1"
)

// List is the workspace's pages as last stored, so it works offline.
func (s *Publications) List(ctx context.Context, workspace string) ([]domain.Publication, error) {
	return s.store.OfWorkspace(ctx, workspace)
}

// Refresh asks the server for every page of the workspace and keeps the answer, pages published on
// another device included. There is nobody to ask on a device with no session, and what such a device
// holds is still the list a window draws.
func (s *Publications) Refresh(ctx context.Context, workspace string) ([]domain.Publication, error) {
	known, err := s.store.OfWorkspace(ctx, workspace)
	if err != nil {
		return nil, err
	}
	caller, err := s.caller.Caller(ctx)
	if err != nil {
		return known, nil
	}
	row, err := s.store.Workspace(ctx, workspace)
	if err != nil {
		return nil, err
	}
	if row.RemoteID == "" {
		return known, nil
	}
	answered, err := s.server.Published(ctx, caller, row.RemoteID)
	if err != nil {
		return nil, err
	}

	held := make(map[string]domain.Publication, len(known))
	for _, page := range known {
		held[page.CollectionID] = page
	}
	for _, page := range answered {
		before := held[page.CollectionID]
		// A takedown that has not reached the server yet is this device's word, and stands over the
		// server's until Replay sends it.
		if before.PendingUnpublish {
			continue
		}
		// The answer names the workspace by the account's id, and the row is this device's: kept as it
		// came, it would be a page under a workspace the window never asks about.
		page.WorkspaceID = workspace
		if err := s.store.SavePublication(ctx, page); err != nil {
			return nil, err
		}
		if page.Runnable() && page.ContentHash != before.NotedHash {
			// The changes since are counted against the document the page shows, so they are read from
			// it. One that cannot be read now is read on the next refresh.
			if err := s.readShown(ctx, caller, page); ctx.Err() != nil {
				return nil, err
			}
		}
	}
	return s.store.OfWorkspace(ctx, workspace)
}

// readShown takes a page's outline, changelog and options from the document it shows, so that a page
// published on another device is compared, and published again, from where it stands.
func (s *Publications) readShown(ctx context.Context, caller domain.Caller, page domain.Publication) error {
	shown, document, err := s.server.Document(ctx, caller, page.ID)
	if err != nil {
		return err
	}
	snapshot, err := readDocument(document, shown.ContentHash)
	if err != nil {
		return err
	}
	shown.WorkspaceID = page.WorkspaceID
	if err := s.store.SavePublication(ctx, shown); err != nil {
		return err
	}
	return s.notePublished(ctx, shown.CollectionID, shown.ContentHash, snapshot)
}

// readDocument opens a page's document and refuses one whose content is not the hash it came with.
func readDocument(document []byte, hash string) (snapshotv1.Snapshot, error) {
	raw, err := expand(document)
	if err != nil {
		return snapshotv1.Snapshot{}, err
	}
	digest, err := Digest(raw)
	if err != nil {
		return snapshotv1.Snapshot{}, err
	}
	if digest != hash {
		return snapshotv1.Snapshot{}, notAPage()
	}
	snapshot, err := snapshotv1.UnmarshalSnapshot(raw)
	if err != nil {
		return snapshotv1.Snapshot{}, notAPage()
	}
	return snapshot, nil
}

type Choice struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	BaseURL string `json:"baseUrl"`
}

type PublishPreview struct {
	EnvironmentIDs []string                  `json:"environmentIds"`
	Options        domain.PublicationOptions `json:"options"`
	Collection     string                    `json:"collectionId"`
	Publication    *domain.Publication       `json:"publication,omitempty"`
	Behind         bool                      `json:"behind"`
	Changes        []domain.PageItem         `json:"changes,omitempty"`
	Environments   []Choice                  `json:"environments"`
	Report         Report                    `json:"report"`
	// InheritedFrom names the folder whose page contains this collection, and is empty for a
	// collection that holds a page of its own.
	InheritedFrom string `json:"inheritedFrom,omitempty"`
}

// Change is what this device knows about a collection's page offline: the row that answers for it
// (its own or a folder's above, named by InheritedFrom), and whether it and its requests are behind.
type Change struct {
	Behind        bool                `json:"behind"`
	Changes       []domain.PageItem   `json:"changes,omitempty"`
	Page          *domain.Publication `json:"page,omitempty"`
	InheritedFrom string              `json:"inheritedFrom,omitempty"`
}

func (s *Publications) Preview(
	ctx context.Context,
	workspace, collectionID string,
	environmentIDs []string,
	options *domain.PublicationOptions,
) (PublishPreview, error) {
	owner, err := s.owningPageOf(ctx, workspace, collectionID)
	if err != nil {
		return PublishPreview{}, err
	}
	state, err := s.environments.State(ctx)
	if err != nil {
		return PublishPreview{}, err
	}
	snapshot, report, err := s.build(ctx, workspace, owner.Collection, environmentIDs, "", options)
	if err != nil {
		return PublishPreview{}, err
	}
	_, digest, err := Encode(snapshot)
	if err != nil {
		return PublishPreview{}, err
	}

	selected := selectedEnvironments(state, owner.Page, environmentIDs)
	ids := make([]string, 0, len(selected))
	for _, environment := range selected {
		ids = append(ids, environment.ID)
	}
	out := PublishPreview{
		EnvironmentIDs: ids,
		Options:        optionsOf(snapshot),
		Collection:     owner.Collection,
		Environments:   environmentChoices(state, owner.Collection),
		Report:         report,
	}
	if owner.Held {
		out.Publication = &owner.Page
		out.Behind = behind(owner.Page, digest)
		items, err := s.changesInsideFolder(ctx, workspace, collectionID, owner, snapshot)
		if err != nil {
			return PublishPreview{}, err
		}
		out.Changes = items
		out.InheritedFrom = owner.inheritedFrom()
	}
	return out, nil
}

// Changes compares offline, against the environment the page was published with rather than the
// current one.
func (s *Publications) Changes(
	ctx context.Context,
	workspace, collectionID string,
) (Change, error) {
	owner, err := s.owningPageOf(ctx, workspace, collectionID)
	if err != nil {
		return Change{}, err
	}
	if !owner.Held {
		return Change{}, nil
	}

	snapshot, _, err := s.build(ctx, workspace, owner.Collection, nil, "", nil)
	if err != nil {
		return Change{}, err
	}
	_, digest, err := Encode(snapshot)
	if err != nil {
		return Change{}, err
	}
	items, err := s.changesInsideFolder(ctx, workspace, collectionID, owner, snapshot)
	if err != nil {
		return Change{}, err
	}
	return Change{
		Behind:        behind(owner.Page, digest),
		Changes:       items,
		Page:          &owner.Page,
		InheritedFrom: owner.inheritedFrom(),
	}, nil
}

// behind is whether a page differs from the document built now. A page that never recorded its hash
// is not behind: there is nothing to differ from.
func behind(page domain.Publication, digest string) bool {
	return page.ContentHash != "" && page.ContentHash != digest
}

// optionsOf is what a document was built with, as the popover draws it.
func optionsOf(snapshot snapshotv1.Snapshot) domain.PublicationOptions {
	return domain.PublicationOptions{
		Docs:     snapshot.Options.Docs,
		Examples: snapshot.Options.Examples,
		Scripts:  snapshot.Options.Scripts != nil && *snapshot.Options.Scripts,
	}
}

// changesInsideFolder compares the published outline with the current document, limited to a folder's
// requests; the page's own folder is not limited.
func (s *Publications) changesInsideFolder(
	ctx context.Context,
	workspace, collectionID string,
	owner owningPage,
	snapshot snapshotv1.Snapshot,
) ([]domain.PageItem, error) {
	inside, err := s.pageIDsInside(ctx, workspace, collectionID, owner.Collection)
	if err != nil {
		return nil, err
	}
	now, err := outlineOf(snapshot)
	if err != nil {
		return nil, err
	}
	items, _ := moved(within(owner.Page.Outline, inside), within(now, inside))
	return items, nil
}

// pageIDsInside is the page ids of a folder's requests, nested ones included; nil for the page's own folder.
func (s *Publications) pageIDsInside(
	ctx context.Context,
	workspace, collectionID, pageID string,
) (map[string]bool, error) {
	if collectionID == pageID {
		return nil, nil
	}
	tree, err := s.collections.FullOf(ctx, workspace, collectionID)
	if err != nil {
		return nil, err
	}
	held := map[string]bool{}
	// Folders count as well as their requests, so a changed description is a change too.
	for at := range domain.Walk(tree) {
		held[PageID(pageID, at.ID())] = true
	}
	return held, nil
}

// environmentChoices is the environments a page's addresses may be read against.
func environmentChoices(state domain.EnvState, collection string) []Choice {
	out := make([]Choice, 0, len(state.Environments))
	for _, environment := range state.Environments {
		out = append(out, Choice{
			ID:      environment.ID,
			Name:    environment.Name,
			BaseURL: baseOf(environment, collection),
		})
	}
	return out
}
