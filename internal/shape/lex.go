package shape

import (
	"regexp"
	"strings"
)

// A jsToken is one token of TypeScript or JavaScript, as far as finding
// imports needs: identifiers and keywords (numbers too), string literals
// with their contents, and single punctuation characters. Comments,
// template literals and regular expressions are skipped.
type jsToken struct {
	kind byte // 'i' identifier, 's' string, 'p' punctuation, 'x' other literal
	text string
}

// regexAfter are the keywords after which "/" starts a regular expression.
var regexAfter = map[string]bool{
	"return": true, "typeof": true, "case": true, "do": true, "else": true, "in": true, "of": true,
	"new": true, "delete": true, "void": true, "throw": true, "instanceof": true, "yield": true, "await": true,
}

func isIdent(c byte) bool {
	return c == '_' || c == '$' || c >= 0x80 || ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z') || ('0' <= c && c <= '9')
}

// jsTokens splits source into tokens. It is lexical, not a parser: a quote
// in JSX text can start a string, which ends at the end of its line at the
// latest, so one odd line never hides the rest of a file.
func jsTokens(src string) []jsToken {
	var toks []jsToken
	// templates holds, for each template literal whose "${" is open, the
	// brace depth at which its "}" resumes the template.
	var templates []int
	depth := 0
	n := len(src)
	i := 0
	regexOK := func() bool {
		if len(toks) == 0 {
			return true
		}
		t := toks[len(toks)-1]
		switch t.kind {
		case 'i':
			return regexAfter[t.text]
		case 'p':
			return t.text != ")" && t.text != "]" && t.text != "}"
		}
		return false
	}
	// template scans a template literal's text from i up to its closing
	// backtick or a "${".
	template := func() {
		for i < n {
			switch src[i] {
			case '\\':
				i += 2
				continue
			case '`':
				i++
				toks = append(toks, jsToken{kind: 'x'})
				return
			case '$':
				if i+1 < n && src[i+1] == '{' {
					i += 2
					templates = append(templates, depth)
					depth++
					toks = append(toks, jsToken{kind: 'p', text: "("})
					return
				}
			}
			i++
		}
	}
	for i < n {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '/' && i+1 < n && src[i+1] == '/':
			for i < n && src[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < n && src[i+1] == '*':
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				i = n
			} else {
				i += end + 4
			}
		case c == '\'' || c == '"':
			j := i + 1
			var b strings.Builder
			for j < n && src[j] != c && src[j] != '\n' {
				if src[j] == '\\' && j+1 < n {
					j++
				}
				b.WriteByte(src[j])
				j++
			}
			toks = append(toks, jsToken{kind: 's', text: b.String()})
			i = j + 1
		case c == '`':
			i++
			template()
		case c == '/' && regexOK():
			j, class := i+1, false
			for j < n && src[j] != '\n' {
				if src[j] == '\\' {
					j += 2
					continue
				}
				if src[j] == '[' {
					class = true
				} else if src[j] == ']' {
					class = false
				} else if src[j] == '/' && !class {
					break
				}
				j++
			}
			i = j + 1
			for i < n && isIdent(src[i]) {
				i++
			}
			toks = append(toks, jsToken{kind: 'x'})
		case isIdent(c):
			j := i
			for j < n && isIdent(src[j]) {
				j++
			}
			toks = append(toks, jsToken{kind: 'i', text: src[i:j]})
			i = j
		default:
			i++
			switch c {
			case '{':
				depth++
			case '}':
				depth--
				if k := len(templates) - 1; k >= 0 && templates[k] == depth {
					templates = templates[:k]
					toks = append(toks, jsToken{kind: 'p', text: ")"})
					template()
					continue
				}
			}
			toks = append(toks, jsToken{kind: 'p', text: string(c)})
		}
	}
	return toks
}

// maxClause is how many tokens an import or export clause may run before
// its "from".
const maxClause = 400

// jsSpecifiers are the module specifiers a TypeScript or JavaScript file
// imports, in order: static imports, exports from a module, require calls
// and dynamic imports of a string.
func jsSpecifiers(src string) []string {
	toks := jsTokens(src)
	at := func(i int, kind byte, text string) bool {
		return i >= 0 && i < len(toks) && toks[i].kind == kind && (text == "" || toks[i].text == text)
	}
	str := func(i int) bool { return at(i, 's', "") }
	// fromAt finds "from" followed by a string at or after i, before the
	// clause ends; it returns the string's index.
	fromAt := func(i int) int {
		for j := i; j < len(toks) && j < i+maxClause; j++ {
			if at(j, 'p', ";") {
				return -1
			}
			if j > i && (at(j, 'i', "import") || at(j, 'i', "export")) {
				return -1
			}
			if at(j, 'i', "from") && str(j+1) {
				return j + 1
			}
		}
		return -1
	}
	var out []string
	for i, t := range toks {
		if t.kind != 'i' || at(i-1, 'p', ".") {
			continue
		}
		switch t.text {
		case "import":
			switch {
			case str(i + 1): // import "x"
				out = append(out, toks[i+1].text)
			case at(i+1, 'p', "("): // import("x")
				if str(i+2) && (at(i+3, 'p', ")") || at(i+3, 'p', ",")) {
					out = append(out, toks[i+2].text)
				}
			case at(i+1, 'p', "."): // import.meta
			default:
				if j := fromAt(i + 1); j >= 0 {
					out = append(out, toks[j].text)
				}
			}
		case "export":
			j := i + 1
			if at(j, 'i', "type") {
				j++
			}
			switch {
			case at(j, 'p', "*"):
				if k := fromAt(j + 1); k >= 0 {
					out = append(out, toks[k].text)
				}
			case at(j, 'p', "{"):
				d := 0
				for k := j; k < len(toks) && k < j+maxClause; k++ {
					if at(k, 'p', "{") {
						d++
					} else if at(k, 'p', "}") {
						d--
						if d == 0 {
							if at(k+1, 'i', "from") && str(k+2) {
								out = append(out, toks[k+2].text)
							}
							break
						}
					}
				}
			}
		case "require":
			if at(i+1, 'p', "(") && str(i+2) && at(i+3, 'p', ")") {
				out = append(out, toks[i+2].text)
			}
		}
	}
	return out
}

// A pyImport is one Python import statement: "import a.b, c" has no from
// and the names "a.b" and "c"; "from .x import y, z" has the from ".x" and
// the names "y" and "z".
type pyImport struct {
	from  string
	names []string
}

var (
	pyImportRe = regexp.MustCompile(`^import\s+(.+)$`)
	pyFromRe   = regexp.MustCompile(`^from\s+(\.*[\w.]*)\s+import\s*(.+)$`)
)

// pyStatements are the import statements of a Python file.
func pyStatements(src string) []pyImport {
	var out []pyImport
	for _, ln := range pyLogicalLines(src) {
		for _, st := range strings.Split(ln, ";") {
			st = strings.TrimSpace(st)
			if m := pyImportRe.FindStringSubmatch(st); m != nil {
				var names []string
				for _, part := range strings.Split(m[1], ",") {
					if f := strings.Fields(part); len(f) > 0 {
						names = append(names, f[0])
					}
				}
				out = append(out, pyImport{names: names})
			} else if m := pyFromRe.FindStringSubmatch(st); m != nil && m[1] != "" {
				var names []string
				list := strings.NewReplacer("(", " ", ")", " ").Replace(m[2])
				for _, part := range strings.Split(list, ",") {
					if f := strings.Fields(part); len(f) > 0 && f[0] != "*" {
						names = append(names, f[0])
					}
				}
				out = append(out, pyImport{from: m[1], names: names})
			}
		}
	}
	return out
}

// pyLogicalLines splits Python source into logical lines, with comments
// dropped, string literals emptied, and lines joined inside brackets and
// after a backslash.
func pyLogicalLines(src string) []string {
	var lines []string
	var cur strings.Builder
	depth := 0
	n := len(src)
	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			lines = append(lines, s)
		}
		cur.Reset()
	}
	for i := 0; i < n; {
		c := src[i]
		switch {
		case c == '#':
			for i < n && src[i] != '\n' {
				i++
			}
		case c == '\\' && i+1 < n && src[i+1] == '\n':
			cur.WriteByte(' ')
			i += 2
		case c == '\n':
			if depth > 0 {
				cur.WriteByte(' ')
			} else {
				flush()
			}
			i++
		case c == '\'' || c == '"':
			q := string(c)
			if strings.HasPrefix(src[i:], q+q+q) {
				end := strings.Index(src[i+3:], q+q+q)
				if end < 0 {
					i = n
				} else {
					i += end + 6
				}
			} else {
				j := i + 1
				for j < n && src[j] != c && src[j] != '\n' {
					if src[j] == '\\' {
						j++
					}
					j++
				}
				i = j + 1
			}
			cur.WriteString(`""`)
		default:
			switch c {
			case '(', '[', '{':
				depth++
			case ')', ']', '}':
				if depth > 0 {
					depth--
				}
			}
			cur.WriteByte(c)
			i++
		}
	}
	flush()
	return lines
}
