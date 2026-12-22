package merge

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"schemo/internal/domain"
)

// side is a collection walked flat, in display order. folders[0] is the collection itself.
type side struct {
	requests []placed
	folders  []placedFolder
}

type placed struct {
	node   domain.CollectionNode
	folder []string
}

type placedFolder struct {
	collection domain.Collection
	path       []string
}

func flatten(collection domain.Collection) side {
	var out side
	for at := range domain.Walk(collection) {
		var path []string
		for _, folder := range at.Levels()[1:] {
			path = append(path, folder.Name)
		}
		if at.Node != nil {
			out.requests = append(out.requests, placed{node: *at.Node, folder: path})
			continue
		}
		out.folders = append(out.folders, placedFolder{collection: *at.Collection, path: path})
	}
	return out
}

func pathKey(path []string) string { return strings.Join(path, "\x00") }

// pair is an operation, the saved request it is and what the last update recorded of it.
type pair struct {
	theirs placed
	mine   *placed
	was    *Request
}

func (p pair) base() *domain.CollectionNode {
	if p.was == nil {
		return nil
	}
	return p.was.Node
}

// match pairs operations with saved requests: by what the last update recorded, then by method and
// path. gone are recorded requests whose operation the description no longer names.
func (r *run) match() ([]pair, []Request) {
	m := matcher{saved: map[string]*placed{}, taken: map[string]bool{}}
	for index := range r.mine.requests {
		m.saved[r.mine.requests[index].node.ID] = &r.mine.requests[index]
	}
	m.byKey, m.byID = recordedRequests(r.in.Base)
	r.recorded = m.byKey

	pairs, named := m.pairByRecord(r.theirs.requests)
	address := variableValue(r.in.Theirs.Variables, domain.BaseURLVariable)
	m.pairByShape(pairs, r.mine.requests, address)
	return pairs, m.gone(r.in.Base, named)
}

// matcher is one matching: the saved requests by id, the ones already paired, and the requests the
// last update recorded, by operation and by id.
type matcher struct {
	saved map[string]*placed
	taken map[string]bool
	byKey map[string]*Request
	byID  map[string]*Request
}

// recordedRequests indexes what the last update recorded; the first record of an operation wins.
func recordedRequests(base *Snapshot) (byKey, byID map[string]*Request) {
	byKey, byID = map[string]*Request{}, map[string]*Request{}
	if base == nil {
		return byKey, byID
	}
	for index := range base.Requests {
		was := &base.Requests[index]
		if byKey[was.Key] == nil {
			byKey[was.Key] = was
		}
		if was.ID != "" {
			byID[was.ID] = was
		}
	}
	return byKey, byID
}

// pairByRecord pairs each operation with the saved request the last update recorded for it, and
// answers the operations the description names.
func (m *matcher) pairByRecord(theirs []placed) ([]pair, map[string]bool) {
	pairs := make([]pair, len(theirs))
	named := map[string]bool{}
	for index, one := range theirs {
		pairs[index].theirs = one
		key := one.node.Operation
		named[key] = true
		if was := m.byKey[key]; was != nil && m.saved[was.ID] != nil && !m.taken[was.ID] {
			pairs[index].mine, pairs[index].was = m.saved[was.ID], was
			m.taken[was.ID] = true
		}
	}
	return pairs, named
}

// pairByShape pairs a request without a record with the operation when method and path say so:
// first the ones whose name agrees, then the ones that leave no choice.
func (m *matcher) pairByShape(pairs []pair, mine []placed, address string) {
	for _, byName := range []bool{true, false} {
		for index := range pairs {
			one := &pairs[index]
			if one.mine != nil {
				continue
			}
			chosen := choose(m.candidates(mine, shapesOf(one.theirs.node, address)), one.theirs, byName)
			if chosen == nil {
				continue
			}
			m.taken[chosen.node.ID] = true
			one.mine = chosen
			if one.was = m.byKey[one.theirs.node.Operation]; one.was == nil {
				one.was = m.byID[chosen.node.ID]
			}
		}
	}
}

// candidates are the saved requests not yet paired whose method and path have one of the shapes.
func (m *matcher) candidates(mine []placed, shapes map[string]bool) []*placed {
	var candidates []*placed
	for at := range mine {
		request := &mine[at]
		if !m.taken[request.node.ID] &&
			shapes[domain.OperationKey(request.node.Method, domain.AddressPath(request.node.URL))] {
			candidates = append(candidates, request)
		}
	}
	return candidates
}

// gone are the recorded requests still saved and unpaired whose operation is no longer named.
func (m *matcher) gone(base *Snapshot, named map[string]bool) []Request {
	if base == nil {
		return nil
	}
	var gone []Request
	for _, was := range base.Requests {
		if m.saved[was.ID] != nil && !m.taken[was.ID] && !named[was.Key] {
			gone = append(gone, was)
		}
	}
	return gone
}

// shapesOf are the keys a saved request may carry for an operation: the address as the reader
// writes it, and with the base address spelled out.
func shapesOf(node domain.CollectionNode, address string) map[string]bool {
	out := map[string]bool{domain.OperationKey(node.Method, domain.AddressPath(node.URL)): true}
	if address != "" {
		full := strings.ReplaceAll(node.URL, "{{"+domain.BaseURLVariable+"}}", address)
		out[domain.OperationKey(node.Method, domain.AddressPath(full))] = true
	}
	return out
}

func choose(candidates []*placed, theirs placed, byName bool) *placed {
	if !byName {
		if len(candidates) == 1 {
			return candidates[0]
		}
		return nil
	}
	var first *placed
	for _, candidate := range candidates {
		if candidate.node.Name != theirs.node.Name {
			continue
		}
		if slices.Equal(candidate.folder, theirs.folder) {
			return candidate
		}
		if first == nil {
			first = candidate
		}
	}
	return first
}

func variableValue(variables []domain.Variable, name string) string {
	for _, one := range variables {
		if one.Name == name {
			return one.Value
		}
	}
	return ""
}

// folderMap maps a description's folder path to a saved folder id ("" is the collection).
type folderMap struct {
	ids     map[string]string
	saved   map[string]*placedFolder
	renamed map[string]Folder
	next    map[string]int64
}

// mapFolders finds each folder of the description among the saved ones: the recorded one, the one
// whose requests moved with a renamed tag, or one of the same name.
func (r *run) mapFolders(pairs []pair) folderMap {
	out := folderMap{
		ids: map[string]string{"": r.in.Mine.ID}, saved: map[string]*placedFolder{},
		renamed: map[string]Folder{}, next: map[string]int64{},
	}
	for index := range r.mine.folders {
		out.saved[r.mine.folders[index].collection.ID] = &r.mine.folders[index]
	}
	recorded := r.recordedFolders()
	named := map[string]bool{}
	for _, theirs := range r.theirs.folders {
		named[pathKey(theirs.path)] = true
	}

	used := map[string]bool{r.in.Mine.ID: true}
	free := func(id string) bool { return out.saved[id] != nil && !used[id] }
	for _, theirs := range r.theirs.folders[1:] {
		key, id := pathKey(theirs.path), ""
		if was, ok := recorded[key]; ok && free(was.ID) {
			id = was.ID
		}
		if id == "" {
			if was, ok := renamedFrom(pairs, key, recorded, named); ok && free(was.ID) {
				id, out.renamed[key] = was.ID, was
			}
		}
		if id == "" {
			if parent, ok := out.ids[pathKey(theirs.path[:len(theirs.path)-1])]; ok {
				for _, child := range out.saved[parent].collection.Children {
					if child.Name == theirs.collection.Name && !used[child.ID] {
						id = child.ID
						break
					}
				}
			}
		}
		if id != "" {
			out.ids[key], used[id] = id, true
		}
	}
	return out
}

func (r *run) recordedFolders() map[string]Folder {
	out := map[string]Folder{}
	if r.in.Base != nil {
		for _, folder := range r.in.Base.Folders {
			out[pathKey(folder.Path)] = folder
		}
	}
	return out
}

// renamedFrom is the recorded folder that every earlier request of a new folder came from, when the
// description no longer names it.
func renamedFrom(pairs []pair, key string, recorded map[string]Folder, named map[string]bool) (Folder, bool) {
	from, count := "", 0
	for _, one := range pairs {
		if one.was == nil || pathKey(one.theirs.folder) != key {
			continue
		}
		before := pathKey(one.was.Folder)
		if count > 0 && before != from {
			return Folder{}, false
		}
		from = before
		count++
	}
	was, ok := recorded[from]
	return was, ok && count > 0 && from != "" && !named[from]
}

// moved offers the folder the description now files an operation under, and answers whether its
// request goes there. With no record of the folder before, where a request lies is the person's own.
func (r *run) moved(item *Item, one pair) bool {
	if one.was == nil || slices.Equal(one.was.Folder, one.theirs.folder) {
		return false
	}
	before := r.in.Mine.ID
	if len(one.was.Folder) > 0 {
		before = r.recordedFolders()[pathKey(one.was.Folder)].ID
	}
	if before == "" {
		return false
	}
	key := pathKey(one.theirs.folder)
	// A folder still to be made has no id, and its path is no other folder's.
	after := cmp.Or(r.folders.ids[key], key)
	change := Change{
		Field: FieldFolder, Name: r.label(one.theirs.folder),
		Mine: r.label(one.mine.folder), Theirs: r.label(one.theirs.folder),
	}
	return r.weigh(item, change, "", &before, one.mine.node.CollectionID, after)
}

// move takes a saved request to a folder of the description.
func (r *run) move(node domain.CollectionNode, path []string) {
	r.result.Update.Moves = append(r.result.Update.Moves, domain.RequestMove{ID: node.ID, ParentID: r.ensure(path)})
	r.left[node.CollectionID]++
}

// label is a folder as the review draws it; the top level goes by the collection's name.
func (r *run) label(path []string) string {
	return cmp.Or(strings.Join(path, " / "), r.in.Mine.Name)
}

// emptied removes the folders the description made, names no more and this update leaves nothing in,
// inner ones first. A folder that holds anything of the person's own stays.
func (r *run) emptied() {
	if r.in.Base == nil {
		return
	}
	named := slices.Collect(maps.Values(r.folders.ids))
	for _, was := range slices.Backward(r.in.Base.Folders) {
		held := r.folders.saved[was.ID]
		if held == nil || slices.Contains(named, was.ID) || !asDescribed(held.collection, was) {
			continue
		}
		folder := held.collection
		if r.left[folder.ID] == 0 || r.left[folder.ID] < len(folder.Items)+len(folder.Children) {
			continue
		}
		r.result.Update.Emptied = append(r.result.Update.Emptied, folder.ID)
		r.left[folder.ParentID]++
	}
}

// asDescribed is whether a saved folder has only what the description gave it.
func asDescribed(folder domain.Collection, was Folder) bool {
	return folder.Name == was.Path[len(was.Path)-1] &&
		strings.TrimSpace(folder.Description) == strings.TrimSpace(was.Description) &&
		authForm(folder.Auth) == string(domain.AuthInherit) &&
		len(folder.Variables) == 0 && folder.Scripts.Empty()
}

// ensure is the saved folder for a folder of the description, made when there is none.
func (r *run) ensure(path []string) string {
	key := pathKey(path)
	if id, ok := r.folders.ids[key]; ok {
		return id
	}
	parent := r.ensure(path[:len(path)-1])
	made := domain.Collection{
		ID: r.ids(), Name: path[len(path)-1], ParentID: parent, Position: r.folders.position(parent),
		Items: []domain.CollectionNode{}, Children: []domain.Collection{},
	}
	for _, theirs := range r.theirs.folders {
		if pathKey(theirs.path) == key {
			made.Description = theirs.collection.Description
		}
	}
	r.result.Update.Levels = append(r.result.Update.Levels, made)
	r.folders.ids[key] = made.ID
	return made.ID
}

// position is the next free place at the end of a saved level.
func (f *folderMap) position(level string) int64 {
	next, ok := f.next[level]
	if !ok {
		if held := f.saved[level]; held != nil {
			for _, node := range held.collection.Items {
				next = max(next, node.Position+1)
			}
			for _, child := range held.collection.Children {
				next = max(next, child.Position+1)
			}
		}
	}
	f.next[level] = next + 1
	return next
}

// rememberFolders records the description's folders. A description the person did not take stays as
// recorded, so it is offered again, and so does a folder no longer named that is still there: a
// request the person kept in it is offered its move again.
func (r *run) rememberFolders(applied bool) {
	recorded := r.recordedFolders()
	for _, theirs := range r.theirs.folders[1:] {
		key := pathKey(theirs.path)
		folder := Folder{Path: theirs.path, ID: r.folders.ids[key], Description: theirs.collection.Description}
		if was, ok := recorded[key]; ok && !applied {
			folder.Description = was.Description
		}
		r.result.Snapshot.Folders = append(r.result.Snapshot.Folders, folder)
	}
	if r.in.Base == nil {
		return
	}
	named := slices.Collect(maps.Values(r.folders.ids))
	for _, was := range r.in.Base.Folders {
		if r.folders.saved[was.ID] != nil && !slices.Contains(named, was.ID) &&
			!slices.Contains(r.result.Update.Emptied, was.ID) {
			r.result.Snapshot.Folders = append(r.result.Snapshot.Folders, was)
		}
	}
}
