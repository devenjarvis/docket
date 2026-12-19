package diff

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// The kinds of changed file, for the size of a change. Docket sorts every
// changed file into one by rule (specs/size.feature); the agent has no say.
const (
	KindLogic     = "logic"
	KindTests     = "tests"
	KindConfig    = "config and docs"
	KindGenerated = "generated" // generated files and lockfiles
)

// Kinds lists the kinds in the order the size bar shows them.
var Kinds = []string{KindLogic, KindTests, KindConfig, KindGenerated}

// Size is how much of a change is of each kind: its changed lines (added
// plus removed; a binary file counts 0) and the paths of its files.
type Size struct {
	Logic     int `json:"logic"`
	Tests     int `json:"tests"`
	Config    int `json:"config"`
	Generated int `json:"generated"`
	// Total is every changed line.
	Total int `json:"total"`
	// Files lists the paths of each kind, by kind, in diff order.
	Files map[string][]string `json:"files"`
}

// KindOf is the kind of one changed file: generated (by path, or a
// generated-code header in its first five lines), else tests, else config
// and docs, else logic. A renamed file goes by its new path.
func KindOf(f File) string {
	dirs, name := splitPath(f.Path)
	switch {
	case generatedByPath(dirs, name) || generatedHeader(f):
		return KindGenerated
	case isTest(dirs, name):
		return KindTests
	case isConfig(dirs, name):
		return KindConfig
	}
	return KindLogic
}

// SizeOf is the size of a diff.
func SizeOf(files []File) Size {
	sz := Size{Files: map[string][]string{}}
	for _, f := range files {
		kind := KindOf(f)
		n := 0
		if !f.Binary {
			n = f.Additions + f.Deletions
		}
		switch kind {
		case KindLogic:
			sz.Logic += n
		case KindTests:
			sz.Tests += n
		case KindConfig:
			sz.Config += n
		case KindGenerated:
			sz.Generated += n
		}
		sz.Total += n
		sz.Files[kind] = append(sz.Files[kind], f.Path)
	}
	return sz
}

// splitPath gives the folders a path sits in and its file name.
func splitPath(p string) (dirs []string, name string) {
	parts := strings.Split(p, "/")
	return parts[:len(parts)-1], parts[len(parts)-1]
}

func inFolder(dirs []string, names ...string) bool {
	for _, d := range dirs {
		if slices.Contains(names, d) {
			return true
		}
	}
	return false
}

func hasSuffix(name string, suffixes ...string) bool {
	for _, s := range suffixes {
		if strings.HasSuffix(name, s) {
			return true
		}
	}
	return false
}

// lockfiles are written by package managers, never by hand.
var lockfiles = []string{
	"go.sum", "package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml",
	"bun.lockb", "Cargo.lock", "poetry.lock", "uv.lock", "Pipfile.lock",
	"Gemfile.lock", "composer.lock", "flake.lock",
}

func generatedByPath(dirs []string, name string) bool {
	return slices.Contains(lockfiles, name) ||
		hasSuffix(name, ".gen.go", ".pb.go", "_pb2.py", ".min.js", ".min.css", ".snap") ||
		inFolder(dirs, "__snapshots__", "vendor", "node_modules", "generated")
}

// generatedRe matches the markers code generators put at the top of what
// they write: Go's "Code generated ... DO NOT EDIT." and "@generated".
var generatedRe = regexp.MustCompile(`Code generated .*DO NOT EDIT|@generated`)

// generatedHeader looks for a generator's marker in lines 1-5 of the new
// side, as far as the diff shows them (added or context lines).
func generatedHeader(f File) bool {
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			if l.Kind != "-" && l.New >= 1 && l.New <= 5 && generatedRe.MatchString(l.Text) {
				return true
			}
		}
	}
	return false
}

// testNameRe matches test files by name across the common languages. The
// separators matter: "contest.go" is not a test.
var testNameRe = regexp.MustCompile(`(_test\.[^.]+|\.test\.[^.]+|\.spec\.[^.]+|^test_.*\.py|_spec\.rb|Tests?\.(java|kt)|Tests\.(swift|cs))$`)

func isTest(dirs []string, name string) bool {
	return inFolder(dirs, "test", "tests", "__tests__", "testdata", "spec") || testNameRe.MatchString(name)
}

// configExts are prose, data and settings formats.
var configExts = []string{
	".md", ".mdx", ".rst", ".txt", ".adoc", ".json", ".yaml", ".yml", ".toml",
	".ini", ".cfg", ".conf", ".xml", ".svg",
}

// configFiles are build, CI and repository files by exact name.
var configFiles = []string{
	"Makefile", ".gitignore", ".gitattributes", ".editorconfig", ".dockerignore",
	"CODEOWNERS", "go.mod", "go.work",
}

func isConfig(dirs []string, name string) bool {
	return slices.Contains(configExts, strings.ToLower(path.Ext(name))) ||
		slices.Contains(configFiles, name) ||
		strings.HasPrefix(name, "Dockerfile") || strings.HasPrefix(name, "LICENSE") ||
		inFolder(dirs, "docs", ".github")
}
