package model

// Risk levels. A higher level means a riskier change.
const (
	RiskLow    = "low"
	RiskMedium = "medium"
	RiskHigh   = "high"
	// NotScored is the risk of a brief that gives no risk, or none whose
	// level is low, medium or high.
	NotScored = "not scored"
)

// Risk is the agent's rating of a change: one level, and one sentence on
// what it rests on (how far the change reaches, how bad it is if wrong, how
// hard it is to undo, whether a mistake would fail silently).
type Risk struct {
	// Level is RiskLow, RiskMedium or RiskHigh.
	Level string `json:"level"`
	Why   string `json:"why"`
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

// RiskLevel returns a risk's level, or NotScored when r is nil or its level
// is not low, medium or high.
func RiskLevel(r *Risk) string {
	if r == nil || RiskRank(r.Level) < 0 {
		return NotScored
	}
	return r.Level
}
