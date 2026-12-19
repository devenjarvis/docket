package web

import (
	"encoding/json"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// docs/tokens.json is the design system's record of Quiet, and docket.css is
// what the app runs. These tests fail when they disagree, so neither drifts
// from the other, and when a pair a component relies on drops under its
// contrast in either mode.

type tokenFile struct {
	Color struct {
		Modes  []struct{ ID string } `json:"modes"`
		Tokens []struct {
			Name string `json:"name"`
		} `json:"tokens"`
		Light map[string]string `json:"light"`
		Dark  map[string]string `json:"dark"`
		Pairs []struct {
			Fg  string  `json:"fg"`
			Bg  string  `json:"bg"`
			Min float64 `json:"min"`
		} `json:"pairs"`
	} `json:"color"`
	Type struct {
		Fonts []struct {
			Family string `json:"family"`
			File   string `json:"file"`
		} `json:"fonts"`
		Families map[string]string `json:"families"`
	} `json:"type"`
	Spacing struct {
		Tokens []struct{ Name, Value string } `json:"tokens"`
	} `json:"spacing"`
	Radius struct {
		Tokens []struct{ Name, Value string } `json:"tokens"`
	} `json:"radius"`
	Stroke struct {
		Tokens []struct{ Name, Value string } `json:"tokens"`
	} `json:"stroke"`
}

var cssVar = regexp.MustCompile(`--([\w-]+):\s*([^;]+);`)

// The selectors of the two modes' blocks in docket.css. Light is also
// :root, so a page with no data-theme still has colour.
const (
	lightSel = `:root, [data-theme="light"]`
	darkSel  = `[data-theme="dark"]`
)

// cssBlock returns the custom properties declared in the first rule whose
// selector list is sel.
func cssBlock(t *testing.T, css, sel string) map[string]string {
	t.Helper()
	i := strings.Index(css, sel+" {")
	if i < 0 {
		t.Fatalf("docket.css has no %s block", sel)
	}
	end := strings.Index(css[i:], "\n}")
	out := map[string]string{}
	for _, m := range cssVar.FindAllStringSubmatch(css[i:i+end], -1) {
		out[m[1]] = strings.TrimSpace(m[2])
	}
	return out
}

func normColor(v string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(v), " ", ""))
}

func readTokens(t *testing.T) (tokenFile, string) {
	t.Helper()
	raw, err := os.ReadFile("../../docs/tokens.json")
	if err != nil {
		t.Fatal(err)
	}
	var tf tokenFile
	if err := json.Unmarshal(raw, &tf); err != nil {
		t.Fatalf("docs/tokens.json: %v", err)
	}
	css, err := files.ReadFile("static/docket.css")
	if err != nil {
		t.Fatal(err)
	}
	return tf, string(css)
}

func modes(tf tokenFile) map[string]map[string]string {
	return map[string]map[string]string{"light": tf.Color.Light, "dark": tf.Color.Dark}
}

func TestTokensMatchStylesheet(t *testing.T) {
	tf, css := readTokens(t)
	if len(tf.Color.Modes) != 2 || tf.Color.Modes[0].ID != "light" || tf.Color.Modes[1].ID != "dark" {
		t.Fatalf("tokens.json modes must be light then dark, got %+v", tf.Color.Modes)
	}
	named := map[string]bool{}
	for _, tok := range tf.Color.Tokens {
		named[tok.Name] = true
	}

	// Both modes are declared with exactly the recorded tokens.
	for mode, want := range modes(tf) {
		sel := lightSel
		if mode == "dark" {
			sel = darkSel
		}
		got := cssBlock(t, css, sel)
		for _, tok := range tf.Color.Tokens {
			w, ok := want[tok.Name]
			if !ok {
				t.Errorf("%s: tokens.json gives no value for --%s", mode, tok.Name)
				continue
			}
			if normColor(got[tok.Name]) != normColor(w) {
				t.Errorf("--%s (%s): docket.css has %q, tokens.json has %q", tok.Name, mode, got[tok.Name], w)
			}
		}
		for name := range got {
			if !named[name] {
				t.Errorf("docket.css declares --%s for %s, but tokens.json does not record it", name, mode)
			}
		}
	}

	root := cssBlock(t, css, ":root")
	find := func(list []struct{ Name, Value string }, name string) string {
		for _, x := range list {
			if x.Name == name {
				return x.Value
			}
		}
		return ""
	}
	for v, tok := range map[string]string{
		"u": find(tf.Spacing.Tokens, "u"), "line": find(tf.Stroke.Tokens, "line"),
		"radius": find(tf.Radius.Tokens, "radius"), "radius-s": find(tf.Radius.Tokens, "radius-s"),
	} {
		if root[v] != tok {
			t.Errorf("--%s: docket.css has %q, tokens.json has %q", v, root[v], tok)
		}
	}
	for key, stack := range tf.Type.Families {
		if got := root[key]; got != stack {
			t.Errorf("--%s: docket.css has %q, tokens.json has %q", key, got, stack)
		}
	}

	// Every font the tokens name is bundled, and declared with @font-face.
	for _, f := range tf.Type.Fonts {
		if _, err := files.ReadFile("static/" + f.File); err != nil {
			t.Errorf("font %s: %v", f.File, err)
		}
		if !strings.Contains(css, `url("`+f.File+`")`) {
			t.Errorf("font %s has no @font-face in docket.css", f.File)
		}
	}
}

// TestContrast checks every pair a component relies on, in both modes,
// against the minimum tokens.json records for it.
func TestContrast(t *testing.T) {
	tf, _ := readTokens(t)
	if len(tf.Color.Pairs) == 0 {
		t.Fatal("tokens.json records no contrast pairs")
	}
	for mode, v := range modes(tf) {
		for _, p := range tf.Color.Pairs {
			got := contrast(t, v[p.Fg], v[p.Bg])
			if got+1e-9 < p.Min {
				t.Errorf("%s: --%s on --%s is %.2f:1, needs %.1f:1", mode, p.Fg, p.Bg, got, p.Min)
			}
		}
	}
}

func luminance(t *testing.T, hex string) float64 {
	t.Helper()
	hex = strings.TrimPrefix(hex, "#")
	if len(hex) != 6 {
		t.Fatalf("%q is not a #rrggbb colour", hex)
	}
	var c [3]float64
	for i := range c {
		n, err := strconv.ParseUint(hex[i*2:i*2+2], 16, 8)
		if err != nil {
			t.Fatalf("%q: %v", hex, err)
		}
		x := float64(n) / 255
		if x <= 0.03928 {
			c[i] = x / 12.92
		} else {
			c[i] = math.Pow((x+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]
}

func contrast(t *testing.T, a, b string) float64 {
	la, lb := luminance(t, a), luminance(t, b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}
