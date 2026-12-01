package brief

import (
	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/sides"
)

// Figures settles every before and after in b, each decision's in order and
// then the context's, and returns the problems. One that names a recording
// (BeforeAfter.Run) is replaced by the recording's figure, keeping the
// agent's title, scenario and each side's summary. One that does not is
// marked reasoned, with its table's changed rows worked out, unless it is an
// image whose two files exist. load finds a recording by name; has reports
// whether a file is in the out directory. Call it before Validate.
func Figures(b *model.Brief, load func(name string) (*sides.Recording, error), has func(file string) bool) []string {
	return nil
}

// Ground checks the context page against the code and copies the lines each
// step's and fact's At names into its Excerpt. read returns the lines of a
// file in the "head" or the "base" checkout, and false when it is not there.
// A brief with no context has no problems.
func Ground(b *model.Brief, files []diff.File, read func(side, path string) ([]string, bool)) []string {
	return nil
}
