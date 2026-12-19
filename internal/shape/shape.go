// Package shape draws the map of a change from the code: it reads the
// imports of the source files in the base and head checkouts, compares the
// two graphs, keeps what the change touches plus one import away, folds it
// into at most 12 boxes and puts each box in a lane by rule. The agent's
// Shape only names groups and adds what imports cannot see, and Check holds
// it to the code.
package shape

import "github.com/devenjarvis/docket/internal/model"

// MaxBoxes is the most boxes a map has.
const MaxBoxes = 12

// Graph is the modules of one checkout and the imports between them.
type Graph struct {
	// Dir is the checkout the graph was read from.
	Dir string
	// Modules maps each module's name to it.
	Modules map[string]*Module
}

// Module is one source file, or in Go one package's folder.
type Module struct {
	// Name is the path without its extension; a Go package's folder.
	Name string
	// Files are its source files, relative to the checkout.
	Files []string
	// Imports are the names of the modules it imports.
	Imports []string
	// Outside are the outside packages it uses, as written in the import.
	Outside []string
	// Main says it is a Go main package.
	Main bool
}

// Input is what a map is drawn from.
type Input struct {
	Base, Head Graph
	// Changed are the paths the diff changes, adds or deletes (both paths
	// of a rename).
	Changed []string
	// Shape is the agent's part; nil for none.
	Shape *model.Shape
}
