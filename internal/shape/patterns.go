package shape

import "github.com/devenjarvis/docket/internal/model"

// CheckPatterns returns every problem with a brief's pattern flags, each
// starting with "patterns", in the order of the flags. changed are the
// paths the diff changes, adds or deletes; a precedent must be a file in
// the base checkout (base.Dir). A brief with no flags has none.
func CheckPatterns(b *model.Brief, changed []string, base Graph) []string {
	return nil
}
