package shape

import (
	"cmp"
	"path"
	"slices"
	"strings"

	"github.com/devenjarvis/docket/internal/model"
)

// view is the base and head graphs read together.
type view struct {
	base, head Graph
	// names are every module's name at base or head, sorted.
	names []string
	// fileMod maps each source file at base or head to its module.
	fileMod map[string]string
}

func newView(base, head Graph) view {
	v := view{base: base, head: head, fileMod: map[string]string{}}
	for _, g := range []Graph{base, head} {
		for name, m := range g.Modules {
			if m == nil {
				continue
			}
			v.names = append(v.names, name)
			for _, f := range m.Files {
				v.fileMod[f] = name
			}
		}
	}
	v.names = sortedSet(v.names)
	return v
}

func (v view) inBase(name string) bool { return v.base.Modules[name] != nil }
func (v view) inHead(name string) bool { return v.head.Modules[name] != nil }

// module is a module as it is at head, or at base when head has none.
func (v view) module(name string) *Module {
	if m := v.head.Modules[name]; m != nil {
		return m
	}
	if m := v.base.Modules[name]; m != nil {
		return m
	}
	return &Module{Name: name}
}

// files are a module's files at base and head.
func (v view) files(name string) []string {
	var out []string
	for _, g := range []Graph{v.base, v.head} {
		if m := g.Modules[name]; m != nil {
			out = append(out, m.Files...)
		}
	}
	return sortedSet(out)
}

// matches says one of a module's files matches one of the globs.
func (v view) matches(name string, globs []string) bool {
	for _, f := range v.files(name) {
		for _, g := range globs {
			if globMatch(g, f) {
				return true
			}
		}
	}
	return false
}

// globMatch matches a slash path against a glob, where "**" matches any
// number of folders and the rest is as path.Match.
func globMatch(pattern, name string) bool {
	pattern = strings.TrimPrefix(pattern, "./")
	return matchParts(strings.Split(pattern, "/"), strings.Split(name, "/"))
}

func matchParts(pat, name []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			for k := 0; k <= len(name); k++ {
				if matchParts(pat[1:], name[k:]) {
					return true
				}
			}
			return false
		}
		if len(name) == 0 {
			return false
		}
		if ok, err := path.Match(pat[0], name[0]); err != nil || !ok {
			return false
		}
		pat, name = pat[1:], name[1:]
	}
	return len(name) == 0
}

// groups splits the agent's groups into those with paths and those
// without, leaving out any with no name or a name already taken.
func groups(s *model.Shape) (withPaths, without []model.Group) {
	if s == nil {
		return nil, nil
	}
	seen := map[string]bool{}
	for _, g := range s.Groups {
		g.Name = strings.TrimSpace(g.Name)
		if g.Name == "" || seen[g.Name] {
			continue
		}
		seen[g.Name] = true
		if len(g.Paths) > 0 {
			withPaths = append(withPaths, g)
		} else {
			without = append(without, g)
		}
	}
	return withPaths, without
}

// A box being drawn: a module, a folded folder or a group.
type box struct {
	name string
	// folder is the folder the box sits in, for folding.
	folder string
	mods   []string
	// group is the agent's group the box is, if any.
	group *model.Group
}

// folderOf is the folder a module sits in: a Go package's own folder,
// else the folder of its file.
func folderOf(m *Module) string {
	if goModule(m) {
		return m.Name
	}
	return path.Dir(m.Name)
}

// parent is a folder's parent, "." at the top.
func parent(dir string) string { return path.Dir(dir) }

// depth is how many folders deep a folder is; the root is 0.
func depth(dir string) int {
	if dir == "." {
		return 0
	}
	return strings.Count(dir, "/") + 1
}

// holds says a folder holds a box: the box sits in it or below it.
func holds(dir string, b box) bool {
	return dir == "." || b.folder == dir || strings.HasPrefix(b.folder, dir+"/")
}

// Draw draws the map of a change.
func Draw(in Input) model.Map {
	v := newView(in.Base, in.Head)
	withPaths, without := groups(in.Shape)

	// Units are what R2 keeps or drops: each group with paths, as one, and
	// every module no group gathers.
	type unit struct {
		name  string
		mods  []string
		group *model.Group
	}
	var units []unit
	unitOf := map[string]int{}
	for i := range withPaths {
		g := &withPaths[i]
		var mods []string
		for _, n := range v.names {
			if _, taken := unitOf[n]; !taken && v.matches(n, g.Paths) {
				mods = append(mods, n)
			}
		}
		if len(mods) == 0 {
			continue
		}
		for _, n := range mods {
			unitOf[n] = len(units)
		}
		units = append(units, unit{name: g.Name, mods: mods, group: g})
	}
	for _, n := range v.names {
		if _, ok := unitOf[n]; !ok {
			unitOf[n] = len(units)
			units = append(units, unit{name: n, mods: []string{n}})
		}
	}

	touched := map[string]bool{}
	for _, p := range in.Changed {
		if m, ok := v.fileMod[p]; ok {
			touched[m] = true
		}
	}

	// One import away, either way, at base or at head.
	near := map[int]map[int]bool{}
	link := func(a, b int) {
		if near[a] == nil {
			near[a] = map[int]bool{}
		}
		near[a][b] = true
	}
	for _, g := range []Graph{in.Base, in.Head} {
		for name, m := range g.Modules {
			if m == nil {
				continue
			}
			for _, to := range m.Imports {
				a, b := unitOf[name], -1
				if u, ok := unitOf[to]; ok {
					b = u
				}
				if b >= 0 && a != b {
					link(a, b)
					link(b, a)
				}
			}
		}
	}
	keep := map[int]bool{}
	for n := range touched {
		u := unitOf[n]
		keep[u] = true
		for w := range near[u] {
			keep[w] = true
		}
	}

	var boxes []box
	for i, u := range units {
		if !keep[i] {
			continue
		}
		b := box{name: u.name, mods: u.mods, group: u.group}
		if u.group == nil {
			b.folder = folderOf(v.module(u.name))
		}
		boxes = append(boxes, b)
	}
	boxes = fold(boxes, len(without), touched)

	out := model.Map{Boxes: []model.Box{}, Lines: []model.Line{}}
	for _, b := range boxes {
		var lanes []string
		var files []string
		for _, n := range b.mods {
			lanes = append(lanes, laneOf(v.module(n)))
			files = append(files, v.files(n)...)
		}
		mb := model.Box{
			Name:   b.name,
			Lane:   majorityLane(lanes),
			Status: v.status(b.mods, touched),
			Files:  sortedSet(files),
		}
		switch {
		case b.group != nil:
			mb.Kind, mb.Group, mb.Note = cmp.Or(b.group.Kind, model.KindModule), true, b.group.Note
		case mb.Lane == model.LaneIn:
			mb.Kind = model.KindEntry
		default:
			mb.Kind = model.KindModule
		}
		out.Boxes = append(out.Boxes, mb)
	}
	for _, g := range without {
		out.Boxes = append(out.Boxes, model.Box{
			Name:   g.Name,
			Kind:   g.Kind,
			Lane:   cmp.Or(g.Lane, model.LaneStores),
			Status: cmp.Or(g.Status, model.StatusSame),
			Note:   g.Note,
			Group:  true,
		})
	}

	// sortKey orders boxes by lane, then by path, with the groups that
	// have no paths after the modules of their lane.
	firstPath := map[string]string{}
	for _, b := range boxes {
		if b.group != nil {
			firstPath[b.name] = b.group.Paths[0]
		}
	}
	pathless := map[string]bool{}
	for _, g := range without {
		pathless[g.Name] = true
	}
	slices.SortStableFunc(out.Boxes, func(a, b model.Box) int {
		key := func(x model.Box) (int, int, string) {
			switch {
			case x.Group && pathless[x.Name]:
				return laneRank(x.Lane), 1, x.Name
			case x.Group:
				return laneRank(x.Lane), 0, firstPath[x.Name]
			}
			return laneRank(x.Lane), 0, x.Name
		}
		la, ca, ka := key(a)
		lb, cb, kb := key(b)
		return cmp.Or(cmp.Compare(la, lb), cmp.Compare(ca, cb), cmp.Compare(ka, kb), cmp.Compare(a.Name, b.Name))
	})
	out.Boxes = trim(out.Boxes)

	// Lines between the boxes on the map.
	at := map[string]int{}
	for i, b := range out.Boxes {
		at[b.Name] = i
	}
	modBox := map[string]int{}
	for _, b := range boxes {
		if i, ok := at[b.name]; ok {
			for _, n := range b.mods {
				modBox[n] = i
			}
		}
	}
	type pair struct{ from, to int }
	edges := func(g Graph) map[pair]bool {
		set := map[pair]bool{}
		for name, m := range g.Modules {
			if m == nil {
				continue
			}
			a, ok := modBox[name]
			if !ok {
				continue
			}
			for _, to := range m.Imports {
				if b, ok := modBox[to]; ok && a != b {
					set[pair{a, b}] = true
				}
			}
		}
		return set
	}
	before, after := edges(in.Base), edges(in.Head)
	type drawn struct {
		pair
		line model.Line
	}
	var lines []drawn
	union := map[pair]bool{}
	for p := range before {
		union[p] = true
	}
	for p := range after {
		union[p] = true
	}
	for p := range union {
		status := model.StatusSame
		switch {
		case !before[p]:
			status = model.StatusNew
		case !after[p]:
			status = model.StatusRemoved
		}
		lines = append(lines, drawn{p, model.Line{From: out.Boxes[p.from].Name, To: out.Boxes[p.to].Name, Status: status}})
	}
	end := func(name string) (int, bool) {
		if i, ok := at[name]; ok && out.Boxes[i].Group {
			return i, true
		}
		if i, ok := modBox[name]; ok {
			return i, true
		}
		if m, ok := v.fileMod[name]; ok {
			i, ok := modBox[m]
			return i, ok
		}
		return 0, false
	}
	if in.Shape != nil {
		for _, l := range in.Shape.Inferred {
			a, ok := end(l.From)
			b, ok2 := end(l.To)
			if !ok || !ok2 || a == b {
				continue
			}
			lines = append(lines, drawn{pair{a, b}, model.Line{
				From: out.Boxes[a].Name, To: out.Boxes[b].Name,
				Status:   cmp.Or(l.Status, model.StatusSame),
				Inferred: true, Kind: l.Kind, At: l.At,
			}})
		}
	}
	slices.SortStableFunc(lines, func(a, b drawn) int {
		inf := func(d drawn) int {
			if d.line.Inferred {
				return 1
			}
			return 0
		}
		return cmp.Or(cmp.Compare(a.from, b.from), cmp.Compare(a.to, b.to), cmp.Compare(inf(a), inf(b)),
			cmp.Compare(a.line.Kind, b.line.Kind), cmp.Compare(a.line.At, b.line.At))
	})
	for _, d := range lines {
		out.Lines = append(out.Lines, d.line)
	}
	return out
}

func laneRank(lane string) int {
	if r, ok := laneOrder[lane]; ok {
		return r
	}
	return len(laneOrder)
}

// status is a box's status from its modules: "new" when all are only at
// head, "removed" when all are only at base, "changed" when one is
// touched, "same" otherwise.
func (v view) status(mods []string, touched map[string]bool) string {
	onlyHead, onlyBase, anyTouched := len(mods) > 0, len(mods) > 0, false
	for _, n := range mods {
		b, h := v.inBase(n), v.inHead(n)
		onlyHead = onlyHead && h && !b
		onlyBase = onlyBase && b && !h
		anyTouched = anyTouched || touched[n]
	}
	switch {
	case onlyHead:
		return model.StatusNew
	case onlyBase:
		return model.StatusRemoved
	case anyTouched:
		return model.StatusChanged
	}
	return model.StatusSame
}

// fold folds modules that share a folder into one box for the folder, one
// folder at a time, until the boxes and the extra boxes fit in MaxBoxes.
// It folds a folder holding two or more boxes, picking one with no touched
// module first, then the deepest, then the one holding the most boxes,
// then the first by path. Groups are never folded.
func fold(boxes []box, extra int, touched map[string]bool) []box {
	for len(boxes)+extra > MaxBoxes {
		count := map[string]int{}
		hot := map[string]bool{}
		for _, b := range boxes {
			if b.group != nil {
				continue
			}
			t := slices.ContainsFunc(b.mods, func(n string) bool { return touched[n] })
			for dir := b.folder; ; dir = parent(dir) {
				count[dir]++
				hot[dir] = hot[dir] || t
				if dir == "." {
					break
				}
			}
		}
		var dirs []string
		for d, n := range count {
			if n >= 2 {
				dirs = append(dirs, d)
			}
		}
		if len(dirs) == 0 {
			break
		}
		slices.SortFunc(dirs, func(a, b string) int {
			hotness := func(d string) int {
				if hot[d] {
					return 1
				}
				return 0
			}
			return cmp.Or(cmp.Compare(hotness(a), hotness(b)), cmp.Compare(depth(b), depth(a)),
				cmp.Compare(count[b], count[a]), cmp.Compare(a, b))
		})
		dir := dirs[0]
		merged := box{name: dir, folder: dir}
		var rest []box
		for _, b := range boxes {
			if b.group == nil && holds(dir, b) {
				merged.mods = append(merged.mods, b.mods...)
				continue
			}
			rest = append(rest, b)
		}
		merged.mods = sortedSet(merged.mods)
		for _, b := range rest {
			if b.name == merged.name {
				merged.name += "/"
				break
			}
		}
		boxes = append(rest, merged)
	}
	return boxes
}

// trim drops boxes past MaxBoxes, when folding could not make them fit:
// from the end of the map, boxes the change leaves the same first.
func trim(boxes []model.Box) []model.Box {
	for len(boxes) > MaxBoxes {
		drop := len(boxes) - 1
		for i := len(boxes) - 1; i >= 0; i-- {
			if boxes[i].Status == model.StatusSame {
				drop = i
				break
			}
		}
		boxes = slices.Delete(boxes, drop, drop+1)
	}
	return boxes
}
