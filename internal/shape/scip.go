package shape

import (
	"os"
	"path"
	"slices"
	"strings"

	"github.com/scip-code/scip/bindings/go/scip"
	"google.golang.org/protobuf/proto"
)

// scipFile is where a checkout keeps its SCIP index, and maxIndexSize the
// largest index Read loads; a bigger one is left out and every file parsed.
const (
	scipFile     = "index.scip"
	maxIndexSize = 256 << 20
)

// indexed are a file's imports as a SCIP index gives them.
type indexed struct {
	mods, outside []string
}

// readIndexes reads SCIP indexes together, each that is readable, into the
// imports of each source file they cover, by slash path. A file imports
// the module of every other source file that defines a symbol it
// references, in any of the indexes; a referenced symbol no document
// defines names an outside package. Read adds these to the imports of the
// file's own import statements.
func readIndexes(paths []string, fileMod map[string]string) map[string]indexed {
	var all []*scip.Document
	for _, p := range paths {
		all = append(all, readIndex(p)...)
	}
	if len(all) == 0 {
		return nil
	}

	// The documents, by slash path, and every file defining each symbol.
	// A file in two indexes takes the occurrences of both.
	docs := map[string][]*scip.Occurrence{}
	defs := map[string][]string{}
	for _, d := range all {
		rel, ok := cleanRel(d.RelativePath)
		if !ok {
			continue
		}
		docs[rel] = append(docs[rel], d.Occurrences...)
		for _, o := range d.Occurrences {
			if o.SymbolRoles&int32(scip.SymbolRole_Definition) != 0 && !isLocal(o.Symbol) {
				if list := defs[o.Symbol]; !slices.Contains(list, rel) {
					defs[o.Symbol] = append(list, rel)
				}
			}
		}
	}

	out := map[string]indexed{}
	for rel, occs := range docs {
		if _, ok := fileMod[rel]; !ok {
			continue // not a source file of the checkout
		}
		own := map[string]bool{}
		for _, o := range occs {
			if o.SymbolRoles&int32(scip.SymbolRole_Definition) != 0 {
				own[o.Symbol] = true
			}
		}
		var im indexed
		seen := map[string]bool{}
		for _, o := range occs {
			sym := o.Symbol
			if own[sym] || seen[sym] || isLocal(sym) {
				continue
			}
			seen[sym] = true
			where := defs[sym]
			if len(where) == 0 {
				if pkg := symbolPackage(sym); pkg != "" {
					im.outside = append(im.outside, pkg)
				}
				continue
			}
			for _, f := range where {
				if mod := fileMod[f]; mod != "" && f != rel {
					im.mods = append(im.mods, mod)
				}
			}
		}
		out[rel] = im
	}
	return out
}

// readIndex reads one SCIP index's documents; none when it is missing,
// too big or not an index.
func readIndex(p string) []*scip.Document {
	info, err := os.Stat(p)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxIndexSize {
		return nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var idx scip.Index
	if err := proto.Unmarshal(b, &idx); err != nil {
		return nil
	}
	return idx.Documents
}

// cleanRel is a document's path as a clean slash path inside the
// checkout.
func cleanRel(p string) (string, bool) {
	if p == "" {
		return "", false
	}
	p = path.Clean(strings.ReplaceAll(p, "\\", "/"))
	if path.IsAbs(p) || p == "." || p == ".." || strings.HasPrefix(p, "../") {
		return "", false
	}
	return p, true
}

func isLocal(sym string) bool {
	return sym == "" || scip.IsLocalSymbol(sym)
}

// symbolPackage is the name of the package a global symbol belongs to, or
// "" when it names none.
func symbolPackage(sym string) string {
	s, err := scip.ParseSymbol(sym)
	if err != nil || s.Package == nil {
		return ""
	}
	if n := s.Package.Name; n != "." {
		return n
	}
	return ""
}
