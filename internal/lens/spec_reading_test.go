package lens_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/lens"
	"github.com/devenjarvis/docket/specs"
)

func open(t *testing.T, home string) *lens.Store {
	t.Helper()
	st, err := lens.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func list(t *testing.T, st *lens.Store) []lens.Lens {
	t.Helper()
	all, err := st.List()
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func onOff(l lens.Lens) string {
	if l.On {
		return "on"
	}
	return "off"
}

// has says whether a lens has a quality the spec names: "builtin",
// "edited", "on" or "off".
func has(l lens.Lens, what string) bool {
	switch what {
	case "builtin":
		return l.Builtin
	case "edited":
		return l.Edited
	case "on":
		return l.On
	case "off":
		return !l.On
	}
	panic("unknown lens quality " + what)
}

// position says where id sits in a list: "first", "last", "middle" or
// "missing".
func position(all []lens.Lens, id string) string {
	for i, l := range all {
		if l.ID != id {
			continue
		}
		switch i {
		case len(all) - 1:
			return "last"
		case 0:
			return "first"
		}
		return "middle"
	}
	return "missing"
}

func writeLensFile(t *testing.T, st *lens.Store, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(st.Dir(), name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// READ-017: The first open seeds the built-ins
func TestREAD_017(t *testing.T) {
	var home string
	var all []lens.Lens
	brine.Scenario(t, specs.READ_017, "aa76", brine.NewSteps().
		Given("a Docket home with no lenses folder", func(s *brine.Step) {
			home = t.TempDir()
		}).
		When("the lenses are opened", func(s *brine.Step) {
			all = list(t, open(t, home))
		}).
		Then("there are {n} lenses", func(s *brine.Step) {
			s.Equal(len(all), s.Int("n"))
		}).
		And("the first is {id}", func(s *brine.Step) {
			s.Assert(len(all) > 0, "a lens")
			if len(all) > 0 {
				s.Equal(all[0].ID, s.Str("id"))
			}
		}).
		And("{on} are on", func(s *brine.Step) {
			n := 0
			for _, l := range all {
				if l.On {
					n++
				}
			}
			s.Equal(n, s.Int("on"))
		}))
}

// READ-018: A deleted built-in stays deleted until restored
func TestREAD_018(t *testing.T) {
	home := t.TempDir()
	var st *lens.Store
	brine.Scenario(t, specs.READ_018, "4955", brine.NewSteps().
		Given("the lenses are opened and {id} is deleted", func(s *brine.Step) {
			if err := open(t, home).Delete(s.Str("id")); err != nil {
				t.Fatal(err)
			}
		}).
		When("the lenses are opened again", func(s *brine.Step) {
			st = open(t, home)
		}).
		Then("there is no lens {id}", func(s *brine.Step) {
			_, ok := st.Get(s.Str("id"))
			s.Assert(!ok, "no lens "+s.Str("id"))
			for _, l := range list(t, st) {
				s.NotEqual(l.ID, s.Str("id"))
			}
		}).
		And("after a restore there is a lens {id}", func(s *brine.Step) {
			s.NoError(st.Restore())
			_, ok := st.Get(s.Str("id"))
			s.Assert(ok, "a lens "+s.Str("id"))
		}))
}

// READ-019: A custom lens takes its id from its name
func TestREAD_019(t *testing.T) {
	var st *lens.Store
	var saved lens.Lens
	var err error
	brine.Scenario(t, specs.READ_019, "1ee2", brine.NewSteps().
		Given("the lenses are opened", func(s *brine.Step) {
			st = open(t, t.TempDir())
		}).
		When("a lens named {name} with focus {focus} is saved", func(s *brine.Step) {
			saved, err = st.Save(lens.Lens{Name: s.Str("name"), Text: s.Str("focus"), On: true})
		}).
		Then("its id is {id}", func(s *brine.Step) {
			s.NoError(err)
			s.Equal(saved.ID, s.Str("id"))
		}).
		And("it is not {quality}", func(s *brine.Step) {
			l, ok := st.Get(saved.ID)
			s.Assert(ok, "the lens is stored")
			s.Assert(!has(l, s.Str("quality")), "not "+s.Str("quality"))
		}).
		And("it is listed {where}", func(s *brine.Step) {
			s.Equal(position(list(t, st), saved.ID), s.Str("where"))
		}))
}

// READ-020: Editing and resetting a built-in lens
func TestREAD_020(t *testing.T) {
	var st *lens.Store
	var reset lens.Lens
	var err error
	brine.Scenario(t, specs.READ_020, "6e37", brine.NewSteps().
		Given("the lenses are opened", func(s *brine.Step) {
			st = open(t, t.TempDir())
		}).
		And("lens {id} is saved off with focus {focus}", func(s *brine.Step) {
			l, ok := st.Get(s.Str("id"))
			if !ok {
				t.Fatalf("no lens %q", s.Str("id"))
			}
			l.On = false
			l.Text = s.Str("focus")
			if _, err := st.Save(l); err != nil {
				t.Fatal(err)
			}
		}).
		When("lens {id} is reset", func(s *brine.Step) {
			reset, err = st.Reset(s.Str("id"))
		}).
		Then("its focus contains {text}", func(s *brine.Step) {
			s.NoError(err)
			l, _ := st.Get(reset.ID)
			s.Contains(l.Text, s.Str("text"))
		}).
		And("it is not {quality}", func(s *brine.Step) {
			l, _ := st.Get(reset.ID)
			s.Assert(!has(l, s.Str("quality")), "not "+s.Str("quality"))
		}).
		And("it is {quality}", func(s *brine.Step) {
			l, _ := st.Get(reset.ID)
			s.Assert(has(l, s.Str("quality")), s.Str("quality"))
		}))
}

// READ-021: Lenses that are refused
func TestREAD_021(t *testing.T) {
	brine.ScenarioRows(t, specs.READ_021, "2a0e", func(row *brine.RowSpec) *brine.Steps {
		var st *lens.Store
		var result string
		return brine.NewSteps().
			Given("the lenses are opened", func(s *brine.Step) {
				st = open(t, t.TempDir())
			}).
			When("a lens named {name} with a focus of {length} characters is saved", func(s *brine.Step) {
				_, err := st.Save(lens.Lens{Name: s.Str("name"), Text: strings.Repeat("x", s.Int("length")), On: true})
				result = "saved"
				if err != nil {
					result = err.Error()
				}
			}).
			Then("the result is {result}", func(s *brine.Step) {
				s.Equal(result, s.Str("result"))
			})
	})
}

// READ-022: Resetting a lens Docket does not ship
func TestREAD_022(t *testing.T) {
	var st *lens.Store
	var err error
	brine.Scenario(t, specs.READ_022, "a0f4", brine.NewSteps().
		Given("the lenses are opened and a lens named {name} is saved", func(s *brine.Step) {
			st = open(t, t.TempDir())
			if _, err := st.Save(lens.Lens{Name: s.Str("name"), Text: "Check the docs.", On: true}); err != nil {
				t.Fatal(err)
			}
		}).
		When("lens {id} is reset", func(s *brine.Step) {
			_, err = st.Reset(s.Str("id"))
		}).
		Then("the error is {text}", func(s *brine.Step) {
			s.Assert(err != nil, "an error")
			if err != nil {
				s.Equal(err.Error(), s.Str("text"))
			}
		}))
}

// READ-023: A file with no front matter
func TestREAD_023(t *testing.T) {
	var st *lens.Store
	var id string
	brine.Scenario(t, specs.READ_023, "be04", brine.NewSteps().
		Given("the lens file {file} containing {text}", func(s *brine.Step) {
			st = open(t, t.TempDir())
			writeLensFile(t, st, s.Str("file"), s.Str("text")+"\n")
		}).
		When("the lenses are listed", func(s *brine.Step) {
			list(t, st)
		}).
		Then("lens {id} is {state}", func(s *brine.Step) {
			id = s.Str("id")
			l, ok := st.Get(id)
			s.Assert(ok, "lens "+s.Str("id"))
			s.Equal(onOff(l), s.Str("state"))
		}).
		And("its name is {name}", func(s *brine.Step) {
			l, _ := st.Get(id)
			s.Equal(l.Name, s.Str("name"))
		}).
		And("its focus is {focus}", func(s *brine.Step) {
			l, _ := st.Get(id)
			s.Equal(strings.TrimSpace(l.Text), s.Str("focus"))
		}))
}

// READ-024: Front matter turning a lens off, with Windows line endings
func TestREAD_024(t *testing.T) {
	var st *lens.Store
	var id string
	brine.Scenario(t, specs.READ_024, "f50c", brine.NewSteps().
		Given("the lens file {file} with name {name}, {on} and focus {focus} written with CRLF line endings", func(s *brine.Step) {
			st = open(t, t.TempDir())
			text := strings.Join([]string{"---", "name: " + s.Str("name"), s.Str("on"), "---", s.Str("focus"), ""}, "\r\n")
			writeLensFile(t, st, s.Str("file"), text)
		}).
		When("the lenses are listed", func(s *brine.Step) {
			list(t, st)
		}).
		Then("lens {id} is {state}", func(s *brine.Step) {
			id = s.Str("id")
			l, ok := st.Get(id)
			s.Assert(ok, "lens "+s.Str("id"))
			s.Equal(onOff(l), s.Str("state"))
		}).
		And("its name is {name}", func(s *brine.Step) {
			l, _ := st.Get(id)
			s.Equal(l.Name, s.Str("name"))
		}))
}

// READ-025: Files that are not lenses
func TestREAD_025(t *testing.T) {
	var st *lens.Store
	var all []lens.Lens
	brine.Scenario(t, specs.READ_025, "1fe0", brine.NewSteps().
		Given("the {n} built-in lenses", func(s *brine.Step) {
			st = open(t, t.TempDir())
			if got := len(list(t, st)); got != s.Int("n") {
				t.Fatalf("a fresh lens folder holds %d lenses", got)
			}
		}).
		And("the files {a} and {b} in the lens folder", func(s *brine.Step) {
			writeLensFile(t, st, s.Str("a"), "Look at the readme.\n")
			writeLensFile(t, st, s.Str("b"), "Look at bad names.\n")
		}).
		When("the lenses are listed", func(s *brine.Step) {
			all = list(t, st)
		}).
		Then("there are {n} lenses", func(s *brine.Step) {
			s.Equal(len(all), s.Int("n"))
		}))
}
