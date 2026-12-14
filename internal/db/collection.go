package db

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"schemo/internal/domain"
)

// collectionRecord is what a collection's row holds: the collection, and what its API description
// said at the last update, packed. The latter syncs with the collection, so that every device and
// member updates it from the same history; nothing outside this package sees it.
type collectionRecord struct {
	domain.Collection
	SpecSnapshot []byte `json:"specSnapshot,omitempty"`
}

func collectionRow(workspace string, c domain.Collection, snapshot []byte) (entity, error) {
	c.Items, c.Children = nil, nil
	c.Variables = append([]domain.Variable(nil), c.Variables...)
	for i := range c.Variables {
		c.Variables[i].HasValue = false
	}
	data, err := encodeData(collectionRecord{Collection: c, SpecSnapshot: snapshot})
	if err != nil {
		return entity{}, err
	}
	return entity{Kind: domain.EntityCollection, ID: c.ID, Workspace: workspace, Parent: c.ParentID,
		Position: c.Position, Name: c.Name, Data: data}, nil
}

// putCollection saves a collection. The caller knows nothing of the description's snapshot, so the
// one the row holds stays.
func putCollection(ctx context.Context, tx *writeTx, workspace string, c domain.Collection) error {
	snapshot, err := packedSnapshot(ctx, tx, c.ID)
	if err != nil {
		return err
	}
	row, err := collectionRow(workspace, c, snapshot)
	if err != nil {
		return err
	}
	return putEntity(ctx, tx, row)
}

func collectionFrom(e entity) (domain.Collection, error) {
	c, err := decodeData[domain.Collection](e)
	c.ID, c.ParentID, c.Position, c.Name = e.ID, e.Parent, e.Position, e.Name
	c.CreatedAt, c.UpdatedAt = e.CreatedAt, e.UpdatedAt
	c.Items, c.Children = []domain.CollectionNode{}, []domain.Collection{}
	for i := range c.Variables {
		c.Variables[i].HasValue = c.Variables[i].Value != ""
	}
	return c, err
}

func nodeRow(workspace string, n domain.CollectionNode) (entity, error) {
	n.BodyKind = domain.KindOf(n.BodyKind)
	data, err := encodeData(n)
	if err != nil {
		return entity{}, err
	}
	return entity{Kind: domain.EntityRequest, ID: n.ID, Workspace: workspace, Parent: n.CollectionID,
		Position: n.Position, Name: n.Name, Data: data}, nil
}

func nodeFrom(e entity) (domain.CollectionNode, error) {
	n, err := decodeData[domain.CollectionNode](e)
	n.ID, n.CollectionID, n.Position, n.Name = e.ID, e.Parent, e.Position, e.Name
	n.CreatedAt, n.UpdatedAt = e.CreatedAt, e.UpdatedAt
	n.BodyKind = domain.KindOf(n.BodyKind)
	return n, err
}

// Collections reads the workspace tree with the metadata needed for navigation and inheritance.
func (s *Store) Collections(ctx context.Context, workspaceID string) ([]domain.Collection, error) {
	return s.collections(ctx, workspaceID, false)
}

// CollectionsWithRequestURLs includes saved address templates so the inspector can match requests.
func (s *Store) CollectionsWithRequestURLs(ctx context.Context, workspaceID string) ([]domain.Collection, error) {
	return s.collections(ctx, workspaceID, true)
}

// treeColumns read only what the tree shows of a request: its body, headers and scripts can weigh
// megabytes.
var treeColumns = strings.Replace(entityColumns, "data", `CASE kind WHEN 'request' THEN json_object(
	'method', data->>'$.method', 'protocol', data->>'$.protocol', 'url', data->>'$.url',
	'description', data->>'$.description', 'auth', data->'$.auth') ELSE data END`, 1)

func (s *Store) collections(ctx context.Context, workspaceID string, includeURLs bool) ([]domain.Collection, error) {
	rows, err := selectEntities(ctx, s.conn(ctx), treeColumns, workspaceID,
		kinds(domain.EntityCollection, domain.EntityRequest), "")
	if err != nil {
		return nil, err
	}
	flat := []domain.Collection{}
	items := map[string][]domain.CollectionNode{}
	for _, row := range rows {
		if row.Kind == domain.EntityRequest {
			n, err := nodeFrom(row)
			if err != nil {
				return nil, err
			}
			item := domain.CollectionNode{
				ID: n.ID, CollectionID: n.CollectionID, Name: n.Name, Position: n.Position,
				Method: n.Method, Protocol: n.Protocol, Description: n.Description, Auth: n.Auth,
			}
			if includeURLs {
				item.URL = n.URL
			}
			items[n.CollectionID] = append(items[n.CollectionID], item)
			continue
		}
		c, err := collectionFrom(row)
		if err != nil {
			return nil, err
		}
		flat = append(flat, c)
	}
	for i := range flat {
		if held := items[flat[i].ID]; len(held) > 0 {
			flat[i].Items = held
		}
	}
	return nestCollections(flat), nil
}

// nestCollections draws the tree. Every live collection is drawn somewhere: one whose parent is gone
// (deleted on another device while this one was moved under it) is drawn at the top, and a parent
// cycle in a damaged database is broken at its first collection. Either would otherwise still be
// stored and synced, yet missing from the sidebar.
func nestCollections(flat []domain.Collection) []domain.Collection {
	live := make(map[string]bool, len(flat))
	for _, c := range flat {
		live[c.ID] = true
	}
	byParent := map[string][]domain.Collection{}
	for _, c := range flat {
		parent := c.ParentID
		if !live[parent] {
			parent = ""
		}
		byParent[parent] = append(byParent[parent], c)
	}
	placed := make(map[string]bool, len(flat))
	var build func(parent string) []domain.Collection
	build = func(parent string) []domain.Collection {
		children := make([]domain.Collection, 0, len(byParent[parent]))
		for _, child := range byParent[parent] {
			if placed[child.ID] {
				continue
			}
			placed[child.ID] = true
			child.Children = build(child.ID)
			children = append(children, child)
		}
		return children
	}
	roots := build("")
	for _, c := range flat {
		if !placed[c.ID] {
			placed[c.ID] = true
			c.Children = build(c.ID)
			roots = append(roots, c)
		}
	}
	return roots
}

// WorkspaceOf is the workspace a collection belongs to.
func (s *Store) WorkspaceOf(ctx context.Context, collectionID string) (string, error) {
	e, err := getEntity(ctx, s.conn(ctx), domain.EntityCollection, collectionID)
	if err != nil {
		return "", err
	}
	return e.Workspace, nil
}

// Collection reads one collection of a workspace, without what is inside it.
func (s *Store) Collection(ctx context.Context, workspaceID, id string) (domain.Collection, error) {
	e, err := getEntity(ctx, s.conn(ctx), domain.EntityCollection, id)
	if err != nil {
		return domain.Collection{}, err
	}
	if e.Workspace != workspaceID {
		return domain.Collection{}, fmt.Errorf("collection %s: %w", id, domain.ErrNotFound)
	}
	return collectionFrom(e)
}

func (s *Store) Node(ctx context.Context, id string) (domain.CollectionNode, error) {
	e, err := getEntity(ctx, s.conn(ctx), domain.EntityRequest, id)
	if err != nil {
		return domain.CollectionNode{}, err
	}
	return nodeFrom(e)
}

// subtree returns a collection and everything under it, depth first, each level in its own order.
func subtree(ctx context.Context, q querier, workspaceID, id string) ([]entity, error) {
	root, err := getEntity(ctx, q, domain.EntityCollection, id)
	if err != nil {
		return nil, err
	}
	all, err := listEntities(ctx, q, workspaceID, kinds(domain.EntityCollection, domain.EntityRequest), "")
	if err != nil {
		return nil, err
	}
	byParent := map[string][]entity{}
	for _, e := range all {
		byParent[e.Parent] = append(byParent[e.Parent], e)
	}
	out := []entity{}
	var walk func(e entity, depth int)
	walk = func(e entity, depth int) {
		out = append(out, e)
		if e.Kind != domain.EntityCollection || depth > len(all) {
			return
		}
		for _, child := range byParent[e.ID] {
			walk(child, depth+1)
		}
	}
	walk(root, 0)
	return out, nil
}

// ContentRows lists every request inside a collection, folders included, in the order a run walks
// them: a level's requests and folders share one position sequence.
func (s *Store) ContentRows(ctx context.Context, collectionID string) ([]domain.LevelRow, error) {
	root, err := getEntity(ctx, s.conn(ctx), domain.EntityCollection, collectionID)
	if errors.Is(err, domain.ErrNotFound) {
		return []domain.LevelRow{}, nil
	}
	if err != nil {
		return nil, err
	}
	all, err := listEntities(ctx, s.conn(ctx), root.Workspace,
		kinds(domain.EntityCollection, domain.EntityRequest), "")
	if err != nil {
		return nil, err
	}
	byParent := map[string][]entity{}
	for _, e := range all {
		byParent[e.Parent] = append(byParent[e.Parent], e)
	}
	out := []domain.LevelRow{}
	var walk func(parent string, depth int) error
	walk = func(parent string, depth int) error {
		if depth > len(all) {
			return nil
		}
		for _, e := range byParent[parent] {
			if e.Kind == domain.EntityCollection {
				if err := walk(e.ID, depth+1); err != nil {
					return err
				}
				continue
			}
			n, err := nodeFrom(e)
			if err != nil {
				return err
			}
			out = append(out, domain.LevelRow{ID: n.ID, Name: n.Name, Method: n.Method, Protocol: n.Protocol, URL: n.URL})
		}
		return nil
	}
	return out, walk(collectionID, 0)
}

func (s *Store) SaveCollection(ctx context.Context, workspaceID string, c domain.Collection) error {
	return s.inTx(ctx, "saving collection "+c.ID, func(tx *writeTx) error {
		return putCollection(ctx, tx, workspaceID, c)
	})
}

func (s *Store) SaveNode(ctx context.Context, node domain.CollectionNode) error {
	return s.inTx(ctx, "saving node "+node.ID, func(tx *writeTx) error {
		parent, err := getEntity(ctx, tx, domain.EntityCollection, node.CollectionID)
		if err != nil {
			return err
		}
		row, err := nodeRow(parent.Workspace, node)
		if err != nil {
			return err
		}
		return putEntity(ctx, tx, row)
	})
}

// DeleteCollection marks a collection and its whole subtree gone, folders first, and drops the runs
// of every collection in it.
func (s *Store) DeleteCollection(ctx context.Context, workspaceID, id string) error {
	return s.inTx(ctx, "deleting collection "+id, func(tx *writeTx) error {
		rows, err := subtree(ctx, tx, workspaceID, id)
		if err != nil {
			return err
		}
		var folders, requests []entity
		var ids []any
		for _, row := range rows {
			if row.Kind == domain.EntityCollection {
				folders = append(folders, row)
				ids = append(ids, row.ID)
			} else {
				requests = append(requests, row)
			}
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM collection_runs WHERE collection_id IN (`+placeholders(len(ids))+`)`,
			ids...)
		if err != nil {
			return err
		}
		gone := map[string]bool{}
		for _, folder := range folders {
			gone[folder.ID] = true
		}
		blocks, err := blockRows(ctx, tx, workspaceID, gone)
		if err != nil {
			return err
		}
		if err := dropSpecLinks(ctx, tx, workspaceID, slices.Collect(maps.Keys(gone))); err != nil {
			return err
		}
		return deleteEntities(ctx, tx, workspaceID, append(append(folders, requests...), blocks...))
	})
}

func (s *Store) DeleteNode(ctx context.Context, id string) error {
	return s.inTx(ctx, "deleting node "+id, func(tx *writeTx) error {
		row, err := getEntity(ctx, tx, domain.EntityRequest, id)
		if err != nil {
			return ignoreNotFound(err)
		}
		return deleteEntities(ctx, tx, row.Workspace, []entity{row})
	})
}

func (s *Store) NextPosition(ctx context.Context, workspaceID, collectionID string) (int64, error) {
	var next int64
	err := s.conn(ctx).QueryRowContext(ctx, `
	SELECT ifnull(max(position), -1) + 1
	FROM entities
	WHERE workspace_id = ? AND parent_id = ? AND kind IN (?, ?) AND deleted_at IS NULL`,
		workspaceID, collectionID, domain.EntityCollection, domain.EntityRequest).Scan(&next)
	if err != nil {
		return 0, fmt.Errorf("reading the next position in %s: %w", collectionID, err)
	}
	return next, nil
}

// Move puts a folder or a request under a parent (empty for the top) at a position, and renumbers both
// levels.
func (s *Store) Move(
	ctx context.Context,
	workspaceID string,
	kind domain.EntityType,
	id, parent string,
	position int64,
) error {
	return s.inTx(ctx, fmt.Sprintf("moving %s %s", kind, id), func(tx *writeTx) error {
		row, err := getEntity(ctx, tx, kind, id)
		if err != nil {
			return err
		}
		// A drop back where the row already was writes nothing: it would still reach every member.
		if row.Parent == parent {
			unchanged, err := movesNowhere(ctx, tx, workspaceID, id, parent, position)
			if err != nil || unchanged {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE entities SET parent_id = ?, updated_at = ? WHERE id = ?`,
			parent, now(), id); err != nil {
			return err
		}
		if err := enqueue(ctx, tx, workspaceID, kind, id, actionUpdate); err != nil {
			return err
		}
		if row.Parent != parent {
			if err := renumber(ctx, tx, workspaceID, row.Parent, "", 0); err != nil {
				return err
			}
		}
		return renumber(ctx, tx, workspaceID, parent, id, position)
	})
}

// movesNowhere reports whether placing id at position within its own level leaves the level as it is.
func movesNowhere(ctx context.Context, tx *writeTx, workspaceID, id, parent string, position int64) (bool, error) {
	level, err := listEntities(ctx, tx, workspaceID, kinds(domain.EntityCollection, domain.EntityRequest),
		`parent_id = ?`, parent)
	if err != nil {
		return false, err
	}
	for _, row := range level {
		if row.ID != id {
			continue
		}
		placed := placeAt(level, row, position)
		for i := range placed {
			if placed[i].ID != level[i].ID || placed[i].Position != int64(i) {
				return false, nil
			}
		}
		return true, nil
	}
	return false, nil
}

// renumber gives a level's folders and requests positions 0..n-1, with moved (if any) placed at at.
func renumber(ctx context.Context, tx *writeTx, workspaceID, parent, moved string, at int64) error {
	level, err := listEntities(ctx, tx, workspaceID, kinds(domain.EntityCollection, domain.EntityRequest),
		`parent_id = ?`, parent)
	if err != nil {
		return err
	}
	if moved != "" {
		for _, row := range level {
			if row.ID == moved {
				level = placeAt(level, row, at)
				break
			}
		}
	}
	for i, row := range level {
		if row.Position == int64(i) {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE entities SET position = ?, updated_at = ? WHERE id = ?`,
			i, now(), row.ID); err != nil {
			return err
		}
		if err := enqueue(ctx, tx, workspaceID, row.Kind, row.ID, actionUpdate); err != nil {
			return err
		}
	}
	return nil
}

// placeAt moves one row of a level to index at, clamped to the level.
func placeAt(level []entity, moved entity, at int64) []entity {
	others := make([]entity, 0, len(level))
	insert := 0
	for i, row := range level {
		if row.ID == moved.ID {
			continue
		}
		if int64(i) < at {
			insert++
		}
		others = append(others, row)
	}
	insert = min(max(insert, 0), len(others))
	out := append([]entity{}, others[:insert]...)
	out = append(out, moved)
	return append(out, others[insert:]...)
}
