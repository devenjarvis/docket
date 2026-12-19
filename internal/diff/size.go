package diff

// The kinds of changed file, for the size of a change. Docket sorts every
// changed file into one by rule (specs/size.feature); the agent has no say.
const (
	KindLogic     = "logic"
	KindTests     = "tests"
	KindConfig    = "config and docs"
	KindGenerated = "generated" // generated files and lockfiles
)

// Kinds lists the kinds in the order the size bar shows them.
var Kinds = []string{KindLogic, KindTests, KindConfig, KindGenerated}

// Size is how much of a change is of each kind: its changed lines (added
// plus removed; a binary file counts 0) and the paths of its files.
type Size struct {
	Logic     int `json:"logic"`
	Tests     int `json:"tests"`
	Config    int `json:"config"`
	Generated int `json:"generated"`
	// Total is every changed line.
	Total int `json:"total"`
	// Files lists the paths of each kind, by kind, in diff order.
	Files map[string][]string `json:"files"`
}

// KindOf is the kind of one changed file: generated (by path, or a
// generated-code header in its first five lines), else tests, else config
// and docs, else logic. A renamed file goes by its new path.
func KindOf(f File) string {
	return ""
}

// SizeOf is the size of a diff.
func SizeOf(files []File) Size {
	return Size{}
}
