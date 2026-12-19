package shape

import (
	"path"
	"strings"

	ts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/javascript"
	"github.com/odvcencio/gotreesitter/grammars/python"
	"github.com/odvcencio/gotreesitter/grammars/tsx"
	"github.com/odvcencio/gotreesitter/grammars/typescript"
)

// parseTimeout bounds one file's parse, in microseconds. A parse that runs
// out of time gives the imports of the part it read.
const parseTimeout = 5_000_000

// parsers holds a tree-sitter parser per grammar for one Read, made the
// first time a file needs it.
type parsers struct {
	byGrammar map[string]*grammarParser
}

type grammarParser struct {
	lang   *ts.Language
	parser *ts.Parser
}

// grammarOf names the tree-sitter grammar a TypeScript, JavaScript or
// Python file is parsed with.
func grammarOf(rel string) string {
	switch path.Ext(rel) {
	case ".ts":
		return "typescript"
	case ".tsx":
		return "tsx"
	case ".py":
		return "python"
	}
	return "javascript"
}

func (ps *parsers) get(grammar string) *grammarParser {
	if gp := ps.byGrammar[grammar]; gp != nil {
		return gp
	}
	var lang *ts.Language
	switch grammar {
	case "typescript":
		lang = typescript.Language()
	case "tsx":
		lang = tsx.Language()
	case "python":
		lang = python.Language()
	default:
		lang = javascript.Language()
	}
	p := ts.NewParser(lang)
	p.SetTimeoutMicros(parseTimeout)
	gp := &grammarParser{lang: lang, parser: p}
	if ps.byGrammar == nil {
		ps.byGrammar = map[string]*grammarParser{}
	}
	ps.byGrammar[grammar] = gp
	return gp
}

// walk parses a file and calls visit for every node of its tree, parents
// before children; visit returns false to skip a node's children. A file
// that does not parse at all is not visited.
func (ps *parsers) walk(rel string, src []byte, visit func(n *ts.Node, typ string, lang *ts.Language) bool) {
	gp := ps.get(grammarOf(rel))
	tree, err := gp.parser.Parse(src)
	if tree != nil {
		defer tree.Release()
	}
	if err != nil || tree == nil {
		return
	}
	root := tree.RootNode()
	if root == nil {
		return
	}
	stack := []*ts.Node{root}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if !visit(n, n.Type(gp.lang), gp.lang) {
			continue
		}
		for i := n.ChildCount() - 1; i >= 0; i-- {
			if c := n.Child(i); c != nil {
				stack = append(stack, c)
			}
		}
	}
}

// childOfType is n's first direct child of the given type.
func childOfType(n *ts.Node, typ string, lang *ts.Language) *ts.Node {
	for i := 0; i < n.ChildCount(); i++ {
		if c := n.Child(i); c != nil && c.Type(lang) == typ {
			return c
		}
	}
	return nil
}

// stringValue is the text of a string literal node, without its quotes.
func stringValue(n *ts.Node, src []byte) (string, bool) {
	t := n.Text(src)
	if len(t) < 2 {
		return "", false
	}
	return t[1 : len(t)-1], true
}

// jsSpecifiers are the module specifiers a TypeScript or JavaScript file
// imports, in order: static imports, exports from a module, "import x =
// require()", require calls and dynamic imports of a string.
func (ps *parsers) jsSpecifiers(rel string, src []byte) (out []string) {
	add := func(n *ts.Node) {
		if n == nil {
			return
		}
		if s, ok := stringValue(n, src); ok && s != "" {
			out = append(out, s)
		}
	}
	ps.walk(rel, src, func(n *ts.Node, typ string, lang *ts.Language) bool {
		switch typ {
		case "import_statement":
			if s := n.ChildByFieldName("source", lang); s != nil {
				add(s)
			} else if c := childOfType(n, "import_require_clause", lang); c != nil {
				add(childOfType(c, "string", lang))
			}
			return false
		case "export_statement":
			add(n.ChildByFieldName("source", lang))
		case "call_expression":
			fn, args := n.ChildByFieldName("function", lang), n.ChildByFieldName("arguments", lang)
			if fn == nil || args == nil || args.NamedChildCount() == 0 {
				break
			}
			first := args.NamedChild(0)
			if first == nil || first.Type(lang) != "string" {
				break
			}
			switch {
			case fn.Type(lang) == "import":
				add(first)
			case fn.Type(lang) == "identifier" && fn.Text(src) == "require" && args.NamedChildCount() == 1:
				add(first)
			}
		}
		return true
	})
	return out
}

// A pyImport is one Python import statement: "import a.b, c" has no from
// and the names "a.b" and "c"; "from .x import y, z" has the from ".x" and
// the names "y" and "z".
type pyImport struct {
	from  string
	names []string
}

// pyStatements are the import statements of a Python file.
func (ps *parsers) pyStatements(rel string, src []byte) (out []pyImport) {
	// dotted is a dotted name's text, without any space or comment
	// between its parts.
	dotted := func(n *ts.Node, lang *ts.Language) string {
		var parts []string
		for i := 0; i < n.NamedChildCount(); i++ {
			if c := n.NamedChild(i); c != nil && c.Type(lang) == "identifier" {
				parts = append(parts, c.Text(src))
			}
		}
		return strings.Join(parts, ".")
	}
	// name is the module or name an import lists: a dotted name, or the
	// dotted name an alias renames.
	name := func(n *ts.Node, lang *ts.Language) string {
		switch n.Type(lang) {
		case "dotted_name":
			return dotted(n, lang)
		case "aliased_import":
			if d := childOfType(n, "dotted_name", lang); d != nil {
				return dotted(d, lang)
			}
		}
		return ""
	}
	ps.walk(rel, src, func(n *ts.Node, typ string, lang *ts.Language) bool {
		switch typ {
		case "import_statement":
			var im pyImport
			for i := 0; i < n.NamedChildCount(); i++ {
				if s := name(n.NamedChild(i), lang); s != "" {
					im.names = append(im.names, s)
				}
			}
			out = append(out, im)
			return false
		case "import_from_statement":
			var im pyImport
			mod := n.ChildByFieldName("module_name", lang)
			if mod == nil {
				return false
			}
			switch mod.Type(lang) {
			case "relative_import":
				if p := childOfType(mod, "import_prefix", lang); p != nil {
					im.from = strings.Join(strings.Fields(p.Text(src)), "")
				}
				if d := childOfType(mod, "dotted_name", lang); d != nil {
					im.from += dotted(d, lang)
				}
			case "dotted_name":
				im.from = dotted(mod, lang)
			}
			for i := 0; i < n.NamedChildCount(); i++ {
				c := n.NamedChild(i)
				if c == nil || c.StartByte() == mod.StartByte() {
					continue
				}
				if s := name(c, lang); s != "" {
					im.names = append(im.names, s)
				}
			}
			if im.from != "" {
				out = append(out, im)
			}
			return false
		}
		return true
	})
	return out
}
