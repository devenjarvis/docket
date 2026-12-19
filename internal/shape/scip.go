package shape

import (
	"os"
	"path"
	"path/filepath"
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

// readIndex reads the checkout's SCIP index, when it has a readable one,
// into the imports of each source file it covers, by slash path. A file
// imports the module of every other source file that defines a symbol it
// references; a referenced symbol no document defines names an outside
// package. Read takes imports for these files from here and parses none
// of them.
func readIndex(dir string, fileMod map[string]string) map[string]indexed {
	p := filepath.Join(dir, scipFile)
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
	b = nil

	// The documents, by slash path, and every file defining each symbol.
	docs := map[string]*scip.Document{}
	defs := map[string][]string{}
	for _, d := range idx.Documents {
		rel, ok := cleanRel(d.RelativePath)
		if !ok {
			continue
		}
		docs[rel] = d
		for _, o := range d.Occurrences {
			if o.SymbolRoles&int32(scip.SymbolRole_Definition) != 0 && !isLocal(o.Symbol) {
				if list := defs[o.Symbol]; len(list) == 0 || list[len(list)-1] != rel {
					defs[o.Symbol] = append(list, rel)
				}
			}
		}
	}

	out := map[string]indexed{}
	for rel, d := range docs {
		if _, ok := fileMod[rel]; !ok {
			continue // not a source file of the checkout
		}
		own := map[string]bool{}
		for _, o := range d.Occurrences {
			if o.SymbolRoles&int32(scip.SymbolRole_Definition) != 0 {
				own[o.Symbol] = true
			}
		}
		var im indexed
		seen := map[string]bool{}
		for _, o := range d.Occurrences {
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
