package shape_test

import (
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/shape"
	"github.com/devenjarvis/docket/specs"
)

// files is a repository: each path relative to its root, with its content.
type files map[string]string

func (f files) clone() files {
	out := files{}
	for k, v := range f {
		out[k] = v
	}
	return out
}

// write lays the files out in a fresh temp directory.
func write(t *testing.T, s *brine.Step, f files) string {
	dir := t.TempDir()
	for p, body := range f {
		full := filepath.Join(dir, filepath.FromSlash(p))
		s.NoError(os.MkdirAll(filepath.Dir(full), 0o755))
		s.NoError(os.WriteFile(full, []byte(body), 0o644))
	}
	return dir
}

// read writes the files and reads their graph. The error is the outcome's
// to check: a step that observes the graph asserts there was none.
func read(t *testing.T, s *brine.Step, f files) (shape.Graph, error) {
	return shape.Read(write(t, s, f))
}

// rel is a TypeScript relative import from one file to another, without
// the extension.
func rel(from, to string) string {
	r, err := filepath.Rel(path.Dir(from), strings.TrimSuffix(to, path.Ext(to)))
	if err != nil {
		panic(err)
	}
	r = filepath.ToSlash(r)
	if !strings.HasPrefix(r, ".") {
		r = "./" + r
	}
	return r
}

// tsImports is a TypeScript file importing each of the given paths.
func tsImports(from string, to ...string) string {
	var b strings.Builder
	for i, p := range to {
		b.WriteString("import { v" + strconv.Itoa(i) + " } from '" + rel(from, p) + "';\n")
	}
	b.WriteString("export const v = 1;\n")
	return b.String()
}

// chain is the chain repo: src/a.ts imports b, b imports c, c imports d.
func chain() files {
	return files{
		"src/a.ts": tsImports("src/a.ts", "src/b.ts"),
		"src/b.ts": tsImports("src/b.ts", "src/c.ts"),
		"src/c.ts": tsImports("src/c.ts", "src/d.ts"),
		"src/d.ts": "export const v = 1;\n",
	}
}

// listed splits "x and y" into its quoted-free paths.
func listed(v string) []string {
	return strings.Split(v, " and ")
}

// split splits "a, b, c" into its names.
func split(v string) []string {
	if v == "" {
		return nil
	}
	return strings.Split(v, ", ")
}

func has(list []string, v string) bool {
	for _, e := range list {
		if e == v {
			return true
		}
	}
	return false
}

// sortedJoin is the names sorted and joined the way the spec writes them.
func sortedJoin(names []string) string {
	c := append([]string(nil), names...)
	sort.Strings(c)
	return strings.Join(c, ", ")
}

func boxNames(m model.Map) []string {
	var out []string
	for _, b := range m.Boxes {
		out = append(out, b.Name)
	}
	return out
}

func box(s *brine.Step, m model.Map, name string) model.Box {
	for _, b := range m.Boxes {
		if b.Name == name {
			return b
		}
	}
	s.Assert(false, "the map has a box "+name+"; it has "+strings.Join(boxNames(m), ", "))
	return model.Box{}
}

func line(s *brine.Step, m model.Map, from, to string) model.Line {
	for _, l := range m.Lines {
		if l.From == from && l.To == to {
			return l
		}
	}
	s.Assert(false, "the map has a line from "+from+" to "+to)
	return model.Line{}
}

func module(s *brine.Step, g shape.Graph, name string) *shape.Module {
	m, ok := g.Modules[name]
	var names []string
	for n := range g.Modules {
		names = append(names, n)
	}
	s.Assert(ok && m != nil, "there is a module "+name+"; there are "+sortedJoin(names))
	if m == nil {
		return &shape.Module{}
	}
	return m
}

// world is a base and head checkout, the diff and the agent's shape.
type world struct {
	base, head files
	changed    []string
	shape      *model.Shape
	m          model.Map
	problems   []string
	// err is the first error reading base or head.
	err error
}

func (w *world) graphs(t *testing.T, s *brine.Step) (shape.Graph, shape.Graph) {
	base, err := read(t, s, w.base)
	head, err2 := read(t, s, w.head)
	if err == nil {
		err = err2
	}
	w.err = err
	return base, head
}

func (w *world) draw(t *testing.T, s *brine.Step) {
	base, head := w.graphs(t, s)
	w.m = shape.Draw(shape.Input{Base: base, Head: head, Changed: w.changed, Shape: w.shape})
}

func (w *world) check(t *testing.T, s *brine.Step) {
	base, head := w.graphs(t, s)
	w.problems = shape.Check(w.shape, base, head)
}

// read checks both checkouts were read, for an outcome step.
func (w *world) read(s *brine.Step) {
	s.NoError(w.err)
}

func chainWorld() *world {
	return &world{base: chain(), head: chain()}
}

// readsRepos are the repositories SHAPE-001 and SHAPE-002 describe.
var readsRepos = map[string]files{
	"src/a.ts imports './b' and src/b.ts": {
		"src/a.ts": "import { b } from './b';\nexport const a = b;\n",
		"src/b.ts": "export const b = 1;\n",
	},
	"src/a.ts imports './lib' and src/lib/index.ts": {
		"src/a.ts":         "import { l } from './lib';\nexport const a = l;\n",
		"src/lib/index.ts": "export const l = 1;\n",
	},
	"web/app.jsx imports '../src/b.js' and src/b.js": {
		"web/app.jsx": "import { b } from '../src/b.js';\nexport const App = () => b;\n",
		"src/b.js":    "export const b = 1;\n",
	},
	"go.mod for module example.com/m, cmd/m/main.go imports 'example.com/m/store' and store/store.go": {
		"go.mod":         "module example.com/m\n\ngo 1.22\n",
		"cmd/m/main.go":  "package main\n\nimport \"example.com/m/store\"\n\nfunc main() { store.Open() }\n",
		"store/store.go": "package store\n\nfunc Open() {}\n",
	},
	"app/main.py has 'from .util import x' and app/util.py": {
		"app/main.py": "from .util import x\n\nprint(x)\n",
		"app/util.py": "x = 1\n",
	},
	"app/main.py has 'import app.db' and app/db.py": {
		"app/main.py": "import app.db\n\nprint(app.db.x)\n",
		"app/db.py":   "x = 1\n",
	},
	"src/a.ts imports 'react'": {
		"src/a.ts": "import React from 'react';\nexport const a = React;\n",
	},
	"src/a.ts imports '@aws-sdk/client-sqs'": {
		"src/a.ts": "import { SQSClient } from '@aws-sdk/client-sqs';\nexport const a = new SQSClient({});\n",
	},
	"go.mod for module example.com/m, store/store.go imports 'github.com/jackc/pgx/v5'": {
		"go.mod":         "module example.com/m\n\ngo 1.22\n",
		"store/store.go": "package store\n\nimport \"github.com/jackc/pgx/v5\"\n\nvar _ = pgx.Connect\n",
	},
	"app/main.py has 'import requests'": {
		"app/main.py": "import requests\n\nrequests.get('https://example.com')\n",
	},
}

func repoFor(s *brine.Step, desc string) files {
	f, ok := readsRepos[desc]
	s.Assert(ok, "the test knows the repository "+desc)
	return f
}

// SHAPE-001: Imports that resolve to a module
func TestSHAPE_001(t *testing.T) {
	brine.ScenarioRows(t, specs.SHAPE_001, "bf54", func(row *brine.RowSpec) *brine.Steps {
		var f files
		var g shape.Graph
		var err error
		return brine.NewSteps().
			Given("a repository holding {files}", func(s *brine.Step) { f = repoFor(s, s.Str("files")) }).
			When("Docket reads its imports", func(s *brine.Step) { g, err = read(t, s, f) }).
			Then("the module {from} imports {to}", func(s *brine.Step) {
				s.NoError(err)
				m := module(s, g, s.Str("from"))
				s.Assert(has(m.Imports, s.Str("to")), s.Str("from")+" imports "+s.Str("to")+"; it imports "+strings.Join(m.Imports, ", "))
			})
	})
}

// SHAPE-002: Imports that are outside packages
func TestSHAPE_002(t *testing.T) {
	brine.ScenarioRows(t, specs.SHAPE_002, "64db", func(row *brine.RowSpec) *brine.Steps {
		var f files
		var g shape.Graph
		var err error
		var m *shape.Module
		return brine.NewSteps().
			Given("a repository holding {files}", func(s *brine.Step) { f = repoFor(s, s.Str("files")) }).
			When("Docket reads its imports", func(s *brine.Step) { g, err = read(t, s, f) }).
			Then("the module {from} imports no module", func(s *brine.Step) {
				s.NoError(err)
				m = module(s, g, s.Str("from"))
				s.Equal(len(m.Imports), 0)
			}).
			And("it uses the outside package {outside}", func(s *brine.Step) {
				s.Assert(has(m.Outside, s.Str("outside")), "it uses "+s.Str("outside")+"; it uses "+strings.Join(m.Outside, ", "))
			})
	})
}

// SHAPE-003: Tests and generated files are not modules
func TestSHAPE_003(t *testing.T) {
	brine.ScenarioRows(t, specs.SHAPE_003, "ae56", func(row *brine.RowSpec) *brine.Steps {
		var f files
		var g shape.Graph
		var err error
		return brine.NewSteps().
			Given("a repository holding {holding} and {file}, which imports {imports}", func(s *brine.Step) {
				f = files{
					s.Str("holding"): "export const a = 1;\n",
					s.Str("file"):    "import { a } from '" + s.Str("imports") + "';\nexport const b = a;\n",
				}
			}).
			When("Docket reads its imports", func(s *brine.Step) { g, err = read(t, s, f) }).
			Then("the modules are {are}", func(s *brine.Step) {
				s.NoError(err)
				var names []string
				for n := range g.Modules {
					names = append(names, n)
				}
				s.Equal(sortedJoin(names), sortedJoin(split(s.Str("are"))))
			})
	})
}

// SHAPE-004: One import out, both ways
func TestSHAPE_004(t *testing.T) {
	var w *world
	brine.Scenario(t, specs.SHAPE_004, "5826", brine.NewSteps().
		Given("the chain repo", func(s *brine.Step) { w = chainWorld() }).
		When("the diff changes {changes}", func(s *brine.Step) {
			w.changed = []string{s.Str("changes")}
			w.head[s.Str("changes")] += "// edited\n"
			w.draw(t, s)
		}).
		Then("the boxes are {are}", func(s *brine.Step) {
			w.read(s)
			s.Equal(sortedJoin(boxNames(w.m)), sortedJoin(split(s.Str("are"))))
		}))
}

// SHAPE-005: An import removed at head still counts
func TestSHAPE_005(t *testing.T) {
	var w *world
	brine.Scenario(t, specs.SHAPE_005, "4699", brine.NewSteps().
		Given("the chain repo, where at head b no longer imports c", func(s *brine.Step) {
			w = chainWorld()
			w.head["src/b.ts"] = "export const v = 1;\n"
		}).
		When("the diff changes {changes}", func(s *brine.Step) {
			w.changed = []string{s.Str("changes")}
			w.draw(t, s)
		}).
		Then("the boxes are {are}", func(s *brine.Step) {
			w.read(s)
			s.Equal(sortedJoin(boxNames(w.m)), sortedJoin(split(s.Str("are"))))
		}))
}

// SHAPE-006: Folding until the map fits
func TestSHAPE_006(t *testing.T) {
	brine.ScenarioRows(t, specs.SHAPE_006, "af5f", func(row *brine.RowSpec) *brine.Steps {
		var w *world
		return brine.NewSteps().
			Given("a repository where {text} imports {count} files, {files} and so on, and {text2} is the only touched file", func(s *brine.Step) {
				hub := s.Str("text")
				first := s.Str("files")
				dir := path.Dir(first)
				ext := path.Ext(first)
				f := files{}
				var to []string
				for i := 1; i <= s.Int("count"); i++ {
					p := dir + "/f" + strconv.Itoa(i) + ext
					to = append(to, p)
					f[p] = "export const v = 1;\n"
				}
				s.Equal(to[0], first)
				f[hub] = tsImports(hub, to...)
				w = &world{base: f, head: f.clone(), changed: []string{s.Str("text2")}}
				w.head[s.Str("text2")] += "// edited\n"
			}).
			When("the map is drawn", func(s *brine.Step) { w.draw(t, s) }).
			Then("the map has {boxes} boxes", func(s *brine.Step) {
				w.read(s)
				s.Equal(len(w.m.Boxes), s.Int("boxes"))
			}).
			And("the boxes include {box}", func(s *brine.Step) {
				s.Assert(has(boxNames(w.m), s.Str("box")), "the boxes include "+s.Str("box")+"; they are "+strings.Join(boxNames(w.m), ", "))
			})
	})
}

// SHAPE-007: Untouched folders fold first
func TestSHAPE_007(t *testing.T) {
	var w *world
	brine.Scenario(t, specs.SHAPE_007, "6c93", brine.NewSteps().
		Given("a repository where {text} imports {imports} to {text2} and {text3} to {text4}, and the diff changes {changes} and {text5}", func(s *brine.Step) {
			hub := s.Str("text")
			f := files{}
			var to []string
			for _, r := range [][2]string{{s.Str("imports"), s.Str("text2")}, {s.Str("text3"), s.Str("text4")}} {
				dir := path.Dir(r[0])
				s.Equal(path.Dir(r[1]), dir)
				for i := 1; i <= 6; i++ {
					p := dir + "/f" + strconv.Itoa(i) + ".ts"
					to = append(to, p)
					f[p] = "export const v = 1;\n"
				}
			}
			f[hub] = tsImports(hub, to...)
			w = &world{base: f, head: f.clone(), changed: []string{s.Str("changes"), s.Str("text5")}}
			for _, c := range w.changed {
				w.head[c] += "// edited\n"
			}
		}).
		When("the map is drawn", func(s *brine.Step) { w.draw(t, s) }).
		Then("the boxes are {are}", func(s *brine.Step) {
			w.read(s)
			s.Equal(sortedJoin(boxNames(w.m)), sortedJoin(split(s.Str("are"))))
		}))
}

// headChanges are the changes at head SHAPE-008 and SHAPE-009 describe,
// made to the chain repo.
var headChanges = map[string]func(f files){
	"src/e.ts is added, b imports it": func(f files) {
		f["src/e.ts"] = "export const v = 1;\n"
		f["src/b.ts"] = tsImports("src/b.ts", "src/c.ts", "src/e.ts")
	},
	"src/c.ts is deleted": func(f files) {
		delete(f, "src/c.ts")
		f["src/b.ts"] = "export const v = 1;\n"
	},
	"src/b.ts is edited": func(f files) {
		f["src/b.ts"] += "// edited\n"
	},
	"b also imports a new src/e.ts": func(f files) {
		f["src/e.ts"] = "export const v = 1;\n"
		f["src/b.ts"] = tsImports("src/b.ts", "src/c.ts", "src/e.ts")
	},
	"b imports src/e.ts instead of c": func(f files) {
		f["src/e.ts"] = "export const v = 1;\n"
		f["src/b.ts"] = tsImports("src/b.ts", "src/e.ts")
	},
}

func changeAtHead(s *brine.Step, w *world, change string) {
	fn, ok := headChanges[change]
	s.Assert(ok, "the test knows the change "+change)
	if ok {
		fn(w.head)
	}
}

// SHAPE-008: Box status
func TestSHAPE_008(t *testing.T) {
	brine.ScenarioRows(t, specs.SHAPE_008, "51f8", func(row *brine.RowSpec) *brine.Steps {
		var w *world
		return brine.NewSteps().
			Given("the chain repo, and at head {change}", func(s *brine.Step) {
				w = chainWorld()
				changeAtHead(s, w, s.Str("change"))
			}).
			When("the map is drawn for a diff of {diff}", func(s *brine.Step) {
				w.changed = listed(s.Str("diff"))
				w.draw(t, s)
			}).
			Then("the box {box} is {status}", func(s *brine.Step) {
				w.read(s)
				s.Equal(box(s, w.m, s.Str("box")).Status, s.Str("status"))
			})
	})
}

// SHAPE-009: Line status
func TestSHAPE_009(t *testing.T) {
	brine.ScenarioRows(t, specs.SHAPE_009, "07f9", func(row *brine.RowSpec) *brine.Steps {
		var w *world
		return brine.NewSteps().
			Given("the chain repo, and at head {change}", func(s *brine.Step) {
				w = chainWorld()
				changeAtHead(s, w, s.Str("change"))
			}).
			When("the map is drawn for a diff of {text} and {text2}", func(s *brine.Step) {
				w.changed = []string{s.Str("text"), s.Str("text2")}
				w.draw(t, s)
			}).
			Then("the line from {from} to {to} is {status}", func(s *brine.Step) {
				w.read(s)
				l := line(s, w.m, s.Str("from"), s.Str("to"))
				s.Equal(l.Status, s.Str("status"))
				s.Assert(!l.Inferred, "an import line is not inferred")
			})
	})
}

// uses is a source file in the module's language that uses the outside
// package, or none for "nothing".
func uses(module, outside string) string {
	py := strings.HasSuffix(module, ".py")
	if outside == "nothing" {
		if py {
			return "x = 1\n"
		}
		return "export const v = 1;\n"
	}
	if py {
		return "import " + outside + "\n\nx = 1\n"
	}
	return "import * as pkg from '" + outside + "';\nexport const v = pkg;\n"
}

// SHAPE-010: Lanes by rule
func TestSHAPE_010(t *testing.T) {
	brine.ScenarioRows(t, specs.SHAPE_010, "b181", func(row *brine.RowSpec) *brine.Steps {
		var w *world
		return brine.NewSteps().
			Given("a touched module {module} that uses {outside}", func(s *brine.Step) {
				mod := s.Str("module")
				w = &world{
					base:    files{mod: uses(mod, s.Str("outside"))},
					head:    files{mod: uses(mod, s.Str("outside")) + "\n"},
					changed: []string{mod},
				}
			}).
			When("the map is drawn", func(s *brine.Step) { w.draw(t, s) }).
			Then("the box {name} is in the lane {lane}", func(s *brine.Step) {
				w.read(s)
				s.Equal(box(s, w.m, s.Str("name")).Lane, s.Str("lane"))
			})
	})
}

// SHAPE-011: A group of files becomes one named box
func TestSHAPE_011(t *testing.T) {
	var w *world
	brine.Scenario(t, specs.SHAPE_011, "9c8d", brine.NewSteps().
		Given("the chain repo, and the agent's group {group} with paths {paths} and {text} and kind {kind}", func(s *brine.Step) {
			w = chainWorld()
			w.shape = &model.Shape{Groups: []model.Group{{
				Name:  s.Str("group"),
				Paths: []string{s.Str("paths"), s.Str("text")},
				Kind:  s.Str("kind"),
			}}}
		}).
		When("the map is drawn for a diff of {text}", func(s *brine.Step) {
			w.changed = []string{s.Str("text")}
			w.head[s.Str("text")] += "// edited\n"
			w.draw(t, s)
		}).
		Then("the boxes are {are}", func(s *brine.Step) {
			w.read(s)
			s.Equal(sortedJoin(boxNames(w.m)), sortedJoin(split(s.Str("are"))))
		}).
		And("the box {text} is {text2}", func(s *brine.Step) {
			s.Equal(box(s, w.m, s.Str("text")).Status, s.Str("text2"))
		}).
		And("the box {text} has the kind {kind}", func(s *brine.Step) {
			s.Equal(box(s, w.m, s.Str("text")).Kind, s.Str("kind"))
		}).
		And("the line from {text} to {text2} is {text3}", func(s *brine.Step) {
			s.Equal(line(s, w.m, s.Str("text"), s.Str("text2")).Status, s.Str("text3"))
		}))
}

// SHAPE-012: A table the change alters
func TestSHAPE_012(t *testing.T) {
	var w *world
	brine.Scenario(t, specs.SHAPE_012, "b50c", brine.NewSteps().
		Given("the chain repo, and the agent's group {group} of kind {kind} with status {status} and note {note}", func(s *brine.Step) {
			w = chainWorld()
			w.shape = &model.Shape{Groups: []model.Group{{
				Name:   s.Str("group"),
				Kind:   s.Str("kind"),
				Status: s.Str("status"),
				Note:   s.Str("note"),
			}}}
		}).
		When("the map is drawn for a diff of {text}", func(s *brine.Step) {
			w.changed = []string{s.Str("text")}
			w.head[s.Str("text")] += "// edited\n"
			w.draw(t, s)
		}).
		Then("the box {text} is {text2}", func(s *brine.Step) {
			w.read(s)
			s.Equal(box(s, w.m, s.Str("text")).Status, s.Str("text2"))
		}).
		And("the box {text} is in the lane {lane}", func(s *brine.Step) {
			s.Equal(box(s, w.m, s.Str("text")).Lane, s.Str("lane"))
		}).
		And("the box {text} has the note {note}", func(s *brine.Step) {
			s.Equal(box(s, w.m, s.Str("text")).Note, s.Str("note"))
		}))
}

// tableAndLine is the chain repo's shape with a table and a line to it.
func tableAndLine(s *brine.Step) *model.Shape {
	return &model.Shape{
		Groups: []model.Group{{Name: s.Str("group"), Kind: s.Str("kind")}},
		Inferred: []model.Inferred{{
			From: s.Str("text"),
			To:   s.Str("text2"),
			Kind: s.Str("that"),
			At:   s.Str("text3"),
		}},
	}
}

// SHAPE-013: An inferred line, with its citation
func TestSHAPE_013(t *testing.T) {
	var w *world
	brine.Scenario(t, specs.SHAPE_013, "828f", brine.NewSteps().
		Given("the chain repo, and the agent's group {group} of kind {kind}, and the agent's line from {text} to {text2} that {that}, at {text3}", func(s *brine.Step) {
			w = chainWorld()
			w.shape = tableAndLine(s)
		}).
		When("the map is drawn for a diff of {text}", func(s *brine.Step) {
			w.changed = []string{s.Str("text")}
			w.head[s.Str("text")] += "// edited\n"
			w.draw(t, s)
		}).
		Then("the line from {text} to {text2} is inferred, {inferred}, at {text3}", func(s *brine.Step) {
			w.read(s)
			l := line(s, w.m, s.Str("text"), s.Str("text2"))
			s.Assert(l.Inferred, "the line is inferred")
			s.Equal(l.Kind, s.Str("inferred"))
			s.Equal(l.At, s.Str("text3"))
		}))
}

// shapeChanges are the changes SHAPE-014 makes to the shape with the
// table webhook_events.
var shapeChanges = map[string]func(sh *model.Shape){
	"a second group named webhook_events": func(sh *model.Shape) {
		sh.Groups = append(sh.Groups, model.Group{Name: "webhook_events", Kind: model.KindTable})
	},
	"a group with no name": func(sh *model.Shape) {
		sh.Groups = append(sh.Groups, model.Group{Kind: model.KindTable})
	},
	"a group named lib with paths 'lib/**'": func(sh *model.Shape) {
		sh.Groups = append(sh.Groups, model.Group{Name: "lib", Paths: []string{"lib/**"}})
	},
	"webhook_events kind set to 'database'": func(sh *model.Shape) {
		sh.Groups[0].Kind = "database"
	},
	"webhook_events lane set to 'middle'": func(sh *model.Shape) {
		sh.Groups[0].Lane = "middle"
	},
	"a line from 'src/zzz' to 'webhook_events', at 'src/c.ts:1'": func(sh *model.Shape) {
		sh.Inferred = append(sh.Inferred, model.Inferred{From: "src/zzz", To: "webhook_events", Kind: "writes", At: "src/c.ts:1"})
	},
	"a line from 'src/c' to 'webhook_events' that 'deletes'": func(sh *model.Shape) {
		sh.Inferred = append(sh.Inferred, model.Inferred{From: "src/c", To: "webhook_events", Kind: "deletes", At: "src/c.ts:1"})
	},
	"a line from 'src/c' to 'webhook_events', at 'src/c.ts:99'": func(sh *model.Shape) {
		sh.Inferred = append(sh.Inferred, model.Inferred{From: "src/c", To: "webhook_events", Kind: "writes", At: "src/c.ts:99"})
	},
	"a line from 'src/c' to 'webhook_events', at 'src/c.ts'": func(sh *model.Shape) {
		sh.Inferred = append(sh.Inferred, model.Inferred{From: "src/c", To: "webhook_events", Kind: "writes", At: "src/c.ts"})
	},
}

// SHAPE-014: Shape problems
func TestSHAPE_014(t *testing.T) {
	brine.ScenarioRows(t, specs.SHAPE_014, "9436", func(row *brine.RowSpec) *brine.Steps {
		var w *world
		return brine.NewSteps().
			Given("the chain repo, the agent's group {group} of kind {kind}, and {change}", func(s *brine.Step) {
				w = chainWorld()
				w.shape = &model.Shape{Groups: []model.Group{{Name: s.Str("group"), Kind: s.Str("kind")}}}
				fn, ok := shapeChanges[s.Str("change")]
				s.Assert(ok, "the test knows the change "+s.Str("change"))
				if ok {
					fn(w.shape)
				}
			}).
			When("the shape is checked", func(s *brine.Step) { w.check(t, s) }).
			Then("the problems include {problem}", func(s *brine.Step) {
				w.read(s)
				s.Assert(has(w.problems, s.Str("problem")), "the problems include "+s.Str("problem")+"; they are "+strings.Join(w.problems, " | "))
			})
	})
}

// SHAPE-015: A shape that holds up has no problems
func TestSHAPE_015(t *testing.T) {
	var w *world
	brine.Scenario(t, specs.SHAPE_015, "53ba", brine.NewSteps().
		Given("the chain repo, and the agent's group {group} of kind {kind}, and the agent's line from {text} to {text2} that {that}, at {text3}", func(s *brine.Step) {
			w = chainWorld()
			w.shape = tableAndLine(s)
		}).
		When("the shape is checked", func(s *brine.Step) { w.check(t, s) }).
		Then("the number of problems is {n}", func(s *brine.Step) {
			w.read(s)
			s.Equal(len(w.problems), s.Int("n"))
			if len(w.problems) != s.Int("n") {
				s.Assert(false, "problems: "+strings.Join(w.problems, " | "))
			}
		}))
}
