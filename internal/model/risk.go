package model

// Risk axes. For every axis, a higher level means a riskier change.
const (
	// Reach is how many users or systems the change could affect.
	Reach = "reach"
	// Severity is how bad it is if the change is wrong, including security,
	// privacy and money.
	Severity = "severity"
	// Reversibility is how hard the change is to undo.
	Reversibility = "reversibility"
	// Detectability is whether a problem would fail silently, rather than be
	// caught by tests or monitoring.
	Detectability = "detectability"
)

// Axes lists the risk axes in the order they are shown.
var Axes = []string{Reach, Severity, Reversibility, Detectability}

// Risk levels.
const (
	RiskLow    = "low"
	RiskMedium = "medium"
	RiskHigh   = "high"
	// NotScored is the overall risk of a brief that gives no risk.
	NotScored = "not scored"
)

// Risk is the agent's rating of a change on the four axes, and the ways the
// author could lower it.
type Risk struct {
	// Each axis is nil when the brief does not rate it.
	Reach         *Axis `json:"reach,omitempty"`
	Severity      *Axis `json:"severity,omitempty"`
	Reversibility *Axis `json:"reversibility,omitempty"`
	Detectability *Axis `json:"detectability,omitempty"`
	// Ways are changes the author could make to lower the risk.
	Ways []Way `json:"ways,omitempty"`
	// Overall is the highest level of the four axes. Docket sets it when it
	// checks the risk; what the agent wrote is not kept.
	Overall string `json:"overall,omitempty"`
}

// Axis is one axis's rating.
type Axis struct {
	// Level is low, medium or high.
	Level string `json:"level"`
	// Word names the rating in a word or two ("One-way").
	Word string `json:"word"`
	// Why is one sentence.
	Why string `json:"why"`
	// Below says why the level is lower than the axis's floor, when it is.
	Below    string     `json:"below,omitempty"`
	Evidence []Evidence `json:"evidence,omitempty"`
	// Files are paths in the diff the rating rests on.
	Files []string `json:"files,omitempty"`
	// Floor is the floor rule that set this axis's floor, filled in by
	// Docket when one applies.
	Floor *FloorRule `json:"floor,omitempty"`
}

// Way is one change the author could make to lower the risk.
type Way struct {
	// Change says what to change.
	Change string `json:"change"`
	// Axis is the axis it lowers, and Level the level it brings that axis to.
	Axis  string `json:"axis"`
	Level string `json:"level"`
	// After is the overall risk once this way is made, computed by Docket.
	After string `json:"after,omitempty"`
}

// FloorRule sets the lowest level an axis can have when a changed file's
// path matches Glob. In a glob, "*" matches within one path segment and "**"
// matches any number of segments, none included; the glob is matched
// against the whole path.
type FloorRule struct {
	Axis string `json:"axis"`
	// Level is medium or high.
	Level string `json:"level"`
	Glob  string `json:"glob"`
	Why   string `json:"why"`
}

// AxisOf returns the rating of one axis by name, or nil.
func (r *Risk) AxisOf(axis string) *Axis {
	if r == nil {
		return nil
	}
	switch axis {
	case Reach:
		return r.Reach
	case Severity:
		return r.Severity
	case Reversibility:
		return r.Reversibility
	case Detectability:
		return r.Detectability
	}
	return nil
}

// RiskRank orders the risk levels: 0 for low, 1 for medium, 2 for high, and
// -1 for anything else.
func RiskRank(level string) int {
	switch level {
	case RiskLow:
		return 0
	case RiskMedium:
		return 1
	case RiskHigh:
		return 2
	}
	return -1
}

// HighestRisk returns the highest of the given levels, ignoring any that is
// not low, medium or high; low when none is.
func HighestRisk(levels ...string) string {
	top := RiskLow
	for _, l := range levels {
		if RiskRank(l) > RiskRank(top) {
			top = l
		}
	}
	return top
}

// Overall returns a risk's overall level: r.Overall when set, else the
// highest level of the four axes, or NotScored when r is nil.
func Overall(r *Risk) string {
	if r == nil {
		return NotScored
	}
	if r.Overall != "" {
		return r.Overall
	}
	var levels []string
	for _, a := range Axes {
		if x := r.AxisOf(a); x != nil {
			levels = append(levels, x.Level)
		}
	}
	return HighestRisk(levels...)
}
