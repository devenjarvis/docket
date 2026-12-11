// Package style holds Docket's rules for writing anything a person reads:
// briefs, answers to follow-up questions, and what the agent says it did on
// a pull request the user handed it.
// The reading and hand-off prompts include it as the "style" template;
// other prompts append Text.
package style

import (
	_ "embed"
	"text/template"
)

// Text is the writing guide, as Markdown.
//
//go:embed style.md
var Text string

// Define adds the guide to t's template set as "style", so a prompt can
// include it with {{template "style"}}.
func Define(t *template.Template) *template.Template {
	template.Must(t.New("style").Parse(Text))
	return t
}
