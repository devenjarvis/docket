package shape

import (
	"testing"

	"github.com/devenjarvis/docket/internal/model"
)

func TestGlobMatch(t *testing.T) {
	for _, c := range []struct {
		pat, name string
		want      bool
	}{
		{"src/worker/**", "src/worker/pool.ts", true},
		{"src/worker/**", "src/worker/a/b/pool.ts", true},
		{"src/**/*.ts", "src/pool.ts", true},
		{"**/pool.ts", "src/worker/pool.ts", true},
		{"src/*.ts", "src/worker/pool.ts", false},
		{"./src/b.ts", "src/b.ts", true},
		{"src/b.ts", "src/b.tsx", false},
	} {
		if got := globMatch(c.pat, c.name); got != c.want {
			t.Errorf("globMatch(%q, %q) = %v", c.pat, c.name, got)
		}
	}
}

func TestMajorityLane(t *testing.T) {
	in, logic, stores := model.LaneIn, model.LaneLogic, model.LaneStores
	for _, c := range []struct {
		lanes []string
		want  string
	}{
		{[]string{logic, logic, in}, logic},
		{[]string{logic, in}, in},
		{[]string{logic, stores}, stores},
		{[]string{stores, in}, in},
		{[]string{logic}, logic},
	} {
		if got := majorityLane(c.lanes); got != c.want {
			t.Errorf("majorityLane(%v) = %s, want %s", c.lanes, got, c.want)
		}
	}
}

func TestUsesStore(t *testing.T) {
	for _, c := range []struct {
		lang, pkg string
		want      bool
	}{
		{langGo, "github.com/jackc/pgx/v5", true},
		{langGo, "github.com/jackc/pgxpool", false},
		{langJS, "@aws-sdk/client-sqs", true},
		{langJS, "pg/lib/client", true},
		{langJS, "undici", false},
		{langPy, "google.cloud.storage", true},
		{langPy, "requests", false},
	} {
		if got := usesStore(c.lang, c.pkg); got != c.want {
			t.Errorf("usesStore(%s, %q) = %v", c.lang, c.pkg, got)
		}
	}
}

func TestFoldNamesAFolderApartFromAModuleOfTheSameName(t *testing.T) {
	var boxes []box
	boxes = append(boxes, box{name: "src/x", folder: "src", mods: []string{"src/x"}})
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"} {
		boxes = append(boxes, box{name: "src/x/" + n, folder: "src/x", mods: []string{"src/x/" + n}})
	}
	got := fold(boxes, 0, map[string]bool{"src/x": true})
	if len(got) != 2 || got[0].name != "src/x" || got[1].name != "src/x/" {
		t.Errorf("got %+v", got)
	}
}
