package owners

import "testing"

func TestMatchStarStaysInOneSegment(t *testing.T) {
	cases := []struct {
		pattern, path string
		want          bool
	}{
		{"docs/*", "docs/a.md", true},
		{"docs/*", "docs/a/b.md", false},
		{"/docs/*", "docs/a/b.md", false},
		{"docs/**", "docs/a/b.md", true},
		{"docs/", "docs/a/b.md", true},
		{"/build/logs", "build/logs/x.log", true},
		{"src/*/", "src/a/b.go", true},
		{"*", "a/b/c.go", true},
	}
	for _, c := range cases {
		if got := match(c.pattern, c.path); got != c.want {
			t.Errorf("match(%q, %q) = %v, want %v", c.pattern, c.path, got, c.want)
		}
	}
}
