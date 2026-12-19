package model

// Shape is the agent's part of the map of a change: names for groups of
// files, boxes imports cannot see (tables, queues, caches, outside
// services) and lines imports cannot see, each citing its code. Docket
// draws everything else from the imports.
type Shape struct {
	Groups   []Group    `json:"groups,omitempty"`
	Inferred []Inferred `json:"inferred,omitempty"`
	// Patterns are the agent's flags on whether the change does things the
	// way the repo already does.
	Patterns []Pattern `json:"patterns,omitempty"`
}

// Pattern verdicts.
const (
	Follows  = "follows"
	Diverges = "diverges"
	NewWay   = "new"
)

// Pattern is one flag: the change does something the way the repo already
// does it (Follows), differently (Diverges), or the repo has no way yet
// (NewWay). Where are the changed files it is about. A follows or diverges
// flag names its Precedent, files at base; a new flag says where it Looked.
// Decision links the call a flag became, when it touches the risk.
type Pattern struct {
	Verdict   string   `json:"verdict"`
	Title     string   `json:"title"`
	Detail    string   `json:"detail,omitempty"`
	Where     []string `json:"where"`
	Precedent []string `json:"precedent,omitempty"`
	Looked    []string `json:"looked,omitempty"`
	Decision  string   `json:"decision,omitempty"`
}

// Box kinds.
const (
	KindEntry   = "entry point"
	KindModule  = "module"
	KindWorker  = "worker process"
	KindTable   = "table"
	KindQueue   = "queue"
	KindCache   = "cache"
	KindOutside = "outside"
)

// Lanes.
const (
	LaneIn     = "in"
	LaneLogic  = "logic"
	LaneStores = "stores"
)

// Statuses of a box or a line.
const (
	StatusSame    = "same"
	StatusNew     = "new"
	StatusChanged = "changed"
	StatusRemoved = "removed"
)

// Group is one box the agent names. With Paths (globs, "**" for any
// number of folders) it gathers those source files into one box, whose
// kind is KindEntry, KindModule or KindWorker; Docket sets its lane and
// status. Without Paths it is a box imports cannot see, of kind
// KindTable, KindQueue, KindCache or KindOutside, with the lane (LaneStores
// when empty), status (StatusSame when empty) and note the agent gives.
type Group struct {
	Name   string   `json:"name"`
	Kind   string   `json:"kind,omitempty"`
	Lane   string   `json:"lane,omitempty"`
	Paths  []string `json:"paths,omitempty"`
	Status string   `json:"status,omitempty"`
	Note   string   `json:"note,omitempty"`
}

// Inferred is a line imports cannot see. From and To each name a group, a
// module or a source file. Kind is calls, reads, writes or publishes. At
// cites the code that makes it, as "path:line": at base for a removed line,
// at head otherwise. Status is StatusSame when empty.
type Inferred struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Kind   string `json:"kind"`
	At     string `json:"at"`
	Status string `json:"status,omitempty"`
}

// Map is the drawn shape of a change: at most 12 boxes, in lane order (in,
// logic, stores) and by path within a lane, and the lines between them.
type Map struct {
	Boxes []Box  `json:"boxes"`
	Lines []Line `json:"lines"`
}

// Box is one part of the map: a module, a folder of folded modules, or a
// group the agent names. Name is a module's name (its path without the
// extension; a Go package's folder), a folded folder's path, or the
// group's name.
type Box struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Lane   string `json:"lane"`
	Status string `json:"status"`
	Note   string `json:"note,omitempty"`
	// Files are the source files in the box; none for a group with no
	// paths.
	Files []string `json:"files,omitempty"`
	// Group says the agent named the box.
	Group bool `json:"group,omitempty"`
}

// Line is an arrow between two boxes, by name: an import, or a line the
// agent inferred, with its kind and citation.
type Line struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Status   string `json:"status"`
	Inferred bool   `json:"inferred,omitempty"`
	Kind     string `json:"kind,omitempty"`
	At       string `json:"at,omitempty"`
}
