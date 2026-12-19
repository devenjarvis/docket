package shape

import (
	"bufio"
	"bytes"
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/devenjarvis/docket/internal/diff"
)

// The limits of one Read. A checkout past maxFiles is too big to draw from
// its imports in the time a read has; a source file past maxFileSize is
// not one a person wrote, and is left out.
const (
	maxFiles    = 100_000
	maxSources  = 30_000
	maxFileSize = 1 << 20
)

// errTooBig is Read's error for a checkout with more files than it reads.
var errTooBig = errors.New("shape: the checkout has too many files to read")

// The languages Docket reads imports from.
const (
	langGo = "go"
	langJS = "js"
	langPy = "py"
)

// jsExts are the TypeScript and JavaScript extensions, in the order a
// relative import tries them.
var jsExts = []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"}

// langOf is the language a file is read as, or "" for none.
func langOf(p string) string {
	ext := path.Ext(p)
	switch {
	case ext == ".go":
		return langGo
	case ext == ".py":
		return langPy
	case slices.Contains(jsExts, ext):
		return langJS
	}
	return ""
}

// skipDir says a folder is not walked: version control, installed
// packages, and every dot-folder.
func skipDir(name string) bool {
	return name == "node_modules" || name == "vendor" || strings.HasPrefix(name, ".")
}

// source is one file Read reads imports from.
type source struct {
	rel  string // slash path relative to the checkout
	lang string
	text []byte
}

// Read reads the imports of every source file under dir. TypeScript,
// JavaScript and Python are read by a scanner that skips comments and
// strings, and Go by go/parser;
// the files a SCIP index covers also take imports from the index. The
// indexes are the files given, read together; with none given, dir's own
// "index.scip" when it has one.
func Read(dir string, indexes ...string) (Graph, error) {
	g := Graph{Dir: dir, Modules: map[string]*Module{}}
	all := map[string]bool{} // every file walked, by slash path
	var sources []source
	goMods := map[string]string{} // folder of a go.mod -> its module path
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == dir {
				return err
			}
			return nil // an unreadable corner of the checkout is left out
		}
		if d.IsDir() {
			if p != dir && skipDir(d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if len(all) >= maxFiles {
			return errTooBig
		}
		all[rel] = true
		if d.Name() == "go.mod" {
			if b, err := os.ReadFile(p); err == nil {
				if m := modulePath(b); m != "" {
					goMods[path.Dir(rel)] = m
				}
			}
			return nil
		}
		lang := langOf(rel)
		if lang == "" {
			return nil
		}
		if info, err := d.Info(); err != nil || info.Size() > maxFileSize {
			return nil
		}
		if len(sources) >= maxSources {
			return errTooBig
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		if !isModuleFile(rel, b) {
			return nil
		}
		sources = append(sources, source{rel: rel, lang: lang, text: b})
		return nil
	})
	if err != nil {
		return g, err
	}

	// Each source file's module, so imports can resolve to it.
	fileMod := map[string]string{}
	goDirs := map[string]bool{}
	for _, s := range sources {
		name := moduleName(s.rel, s.lang)
		fileMod[s.rel] = name
		if s.lang == langGo {
			goDirs[name] = true
		}
		m := g.Modules[name]
		if m == nil {
			m = &Module{Name: name}
			g.Modules[name] = m
		}
		m.Files = append(m.Files, s.rel)
	}
	// Files a SCIP index covers take imports from it as well as from their
	// import statements: an indexer run without the repository's
	// dependencies installed cannot see a package's symbols, but the
	// statement that imports it is still there.
	if len(indexes) == 0 && all[scipFile] {
		indexes = []string{filepath.Join(dir, scipFile)}
	}
	index := readIndexes(indexes, fileMod)
	r := resolver{all: all, fileMod: fileMod, goDirs: goDirs, goMods: goMods}
	for _, s := range sources {
		m := g.Modules[fileMod[s.rel]]
		var mods, outside []string
		switch s.lang {
		case langGo:
			var main bool
			mods, outside, main = r.goImports(s)
			m.Main = m.Main || main
		case langJS:
			mods, outside = r.jsImports(s)
		case langPy:
			mods, outside = r.pyImports(s)
		}
		if im, covered := index[s.rel]; covered {
			mods = append(mods, im.mods...)
			outside = append(outside, im.outside...)
		}
		for _, to := range mods {
			if to != m.Name {
				m.Imports = append(m.Imports, to)
			}
		}
		m.Outside = append(m.Outside, outside...)
	}
	for _, m := range g.Modules {
		m.Files = sortedSet(m.Files)
		m.Imports = sortedSet(m.Imports)
		m.Outside = sortedSet(m.Outside)
	}
	return g, nil
}

// isModuleFile says a source file is a module's, not a test or generated
// file, by the same rules as the size of a change.
func isModuleFile(rel string, text []byte) bool {
	f := diff.File{Path: rel, Hunks: []diff.Hunk{{OldStart: 1, NewStart: 1}}}
	sc := bufio.NewScanner(bytes.NewReader(text))
	sc.Buffer(make([]byte, 0, 4096), maxFileSize)
	for n := 1; n <= 5 && sc.Scan(); n++ {
		f.Hunks[0].Lines = append(f.Hunks[0].Lines, diff.Line{Kind: " ", Old: n, New: n, Text: sc.Text()})
	}
	k := diff.KindOf(f)
	return k != diff.KindTests && k != diff.KindGenerated
}

// moduleName is the module a source file belongs to: its path without the
// extension, or in Go its folder ("." at the root).
func moduleName(rel, lang string) string {
	if lang == langGo {
		return path.Dir(rel)
	}
	return strings.TrimSuffix(rel, path.Ext(rel))
}

// modulePath is the module path a go.mod declares.
func modulePath(b []byte) string {
	for _, ln := range strings.Split(string(b), "\n") {
		if i := strings.Index(ln, "//"); i >= 0 {
			ln = ln[:i]
		}
		f := strings.Fields(ln)
		if len(f) == 2 && f[0] == "module" {
			if u, err := strconv.Unquote(f[1]); err == nil {
				return u
			}
			return f[1]
		}
	}
	return ""
}

func sortedSet(list []string) []string {
	if len(list) == 0 {
		return nil
	}
	out := slices.Clone(list)
	slices.Sort(out)
	return slices.Compact(out)
}

// resolver resolves imports to modules in one checkout.
type resolver struct {
	all     map[string]bool   // every file
	fileMod map[string]string // source file -> module
	goDirs  map[string]bool   // folders that are Go modules
	goMods  map[string]string // folder of a go.mod -> its module path
}

// file resolves to a file that exists: its module, and whether the file
// is there at all. A file that is there but is no module (a test, a
// stylesheet) gives "" and true.
func (r resolver) file(p string) (string, bool) {
	if !r.all[p] {
		return "", false
	}
	return r.fileMod[p], true
}

// goImports reads a Go file's imports. An import under a go.mod's module
// path resolves to that folder.
func (r resolver) goImports(s source) (mods, outside []string, main bool) {
	// A file that does not parse still gives the imports read before the
	// error.
	f, _ := parser.ParseFile(token.NewFileSet(), s.rel, s.text, parser.ImportsOnly)
	if f == nil {
		return nil, nil, false
	}
	main = f.Name != nil && f.Name.Name == "main"
	for _, im := range f.Imports {
		p, err := strconv.Unquote(im.Path.Value)
		if err != nil || p == "" || p == "C" {
			continue
		}
		if dir, ok := r.goFolder(p); ok && r.goDirs[dir] {
			mods = append(mods, dir)
			continue
		}
		outside = append(outside, p)
	}
	return mods, outside, main
}

// goFolder is the folder a Go import path names, when it is under the
// module path of one of the checkout's go.mod files.
func (r resolver) goFolder(p string) (string, bool) {
	best, bestDir := "", ""
	for dir, mod := range r.goMods {
		if (p == mod || strings.HasPrefix(p, mod+"/")) && len(mod) > len(best) {
			best, bestDir = mod, dir
		}
	}
	if best == "" {
		return "", false
	}
	return path.Join(bestDir, strings.TrimPrefix(strings.TrimPrefix(p, best), "/")), true
}

// jsImports reads a TypeScript or JavaScript file's imports. A relative
// import tries the path as written, then each source extension, then an
// index file in that folder; anything else is an outside package.
func (r resolver) jsImports(s source) (mods, outside []string) {
	// A file that does not parse at all imports nothing.
	for _, spec := range jsSpecifiers(string(s.text)) {
		mod, found := r.jsResolve(s.rel, spec)
		switch {
		case mod != "":
			mods = append(mods, mod)
		case !found:
			outside = append(outside, spec)
		}
	}
	return mods, outside
}

func (r resolver) jsResolve(from, spec string) (string, bool) {
	if !(spec == "." || spec == ".." || strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../")) {
		return "", false
	}
	p := path.Join(path.Dir(from), spec)
	if p == ".." || strings.HasPrefix(p, "../") {
		return "", false
	}
	tries := []string{p}
	for _, ext := range jsExts {
		tries = append(tries, p+ext)
	}
	for _, ext := range jsExts {
		tries = append(tries, path.Join(p, "index"+ext))
	}
	// TypeScript written for ES modules imports "./x.js" for "./x.ts".
	switch ext := path.Ext(p); ext {
	case ".js", ".jsx", ".mjs", ".cjs":
		stem := strings.TrimSuffix(p, ext)
		tries = append(tries, stem+".ts", stem+".tsx")
	}
	for _, t := range tries {
		if mod, ok := r.file(t); ok {
			return mod, true
		}
	}
	return "", false
}

// pyImports reads a Python file's imports. Dotted names resolve from the
// checkout's root, leading dots from the importing file's folder.
func (r resolver) pyImports(s source) (mods, outside []string) {
	// A file that does not parse at all imports nothing.
	for _, im := range pyStatements(string(s.text)) {
		if im.from == "" {
			for _, name := range im.names {
				if mod, found := r.pyResolve(".", name); found {
					if mod != "" {
						mods = append(mods, mod)
					}
					continue
				}
				outside = append(outside, name)
			}
			continue
		}
		dir, rest := ".", im.from
		if strings.HasPrefix(rest, ".") {
			dots := len(rest) - len(strings.TrimLeft(rest, "."))
			rest = rest[dots:]
			dir = path.Dir(s.rel)
			for i := 1; i < dots; i++ {
				dir = path.Dir(dir)
			}
		}
		resolved := false
		for _, name := range im.names {
			sub := name
			if rest != "" {
				sub = rest + "." + name
			}
			if mod, found := r.pyResolve(dir, sub); found {
				resolved = true
				if mod != "" {
					mods = append(mods, mod)
				}
			}
		}
		if resolved {
			continue
		}
		if rest == "" {
			if mod, found := r.file(path.Join(dir, "__init__.py")); found {
				if mod != "" {
					mods = append(mods, mod)
				}
				continue
			}
		} else if mod, found := r.pyResolve(dir, rest); found {
			if mod != "" {
				mods = append(mods, mod)
			}
			continue
		}
		outside = append(outside, im.from)
	}
	return mods, outside
}

// pyResolve resolves a dotted name under dir to a file, "x/y.py" or
// "x/y/__init__.py".
func (r resolver) pyResolve(dir, dotted string) (string, bool) {
	if dotted == "" || dotted == "*" {
		return "", false
	}
	p := path.Join(dir, strings.ReplaceAll(dotted, ".", "/"))
	if p == ".." || strings.HasPrefix(p, "../") {
		return "", false
	}
	for _, t := range []string{p + ".py", path.Join(p, "__init__.py")} {
		if mod, ok := r.file(t); ok {
			return mod, true
		}
	}
	return "", false
}
