package brief

import (
	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/model"
)

// Floors returns the floor rules that apply to a change: those whose glob
// matches a changed file's new or old path, in the order given.
func Floors(files []diff.File, rules []model.FloorRule) []model.FloorRule {
	panic("not implemented")
}

// FloorOf returns an axis's floor among the rules that apply: the highest
// level, with the first rule that set it. With no rule for the axis, the
// level is low and ok is false.
func FloorOf(floors []model.FloorRule, axis string) (level string, rule model.FloorRule, ok bool) {
	panic("not implemented")
}

// CheckRisk returns every problem with a brief's risk, each starting with
// "risk: ", checked against the diff and the floor rules that apply. It
// fills in what Docket works out itself: the overall risk, each way's risk
// after, and each axis's floor. A brief with no risk has no problems.
func CheckRisk(b *model.Brief, files []diff.File, floors []model.FloorRule) []string {
	panic("not implemented")
}
