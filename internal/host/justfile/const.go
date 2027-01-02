package justfile

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/stubbedev/shell-lsp/internal/text/char"
)

// maxComputed bounds the size of a string or list put together from others: each
// variable may double the one before it.
const maxComputed = 4096

type constant struct {
	values []string
	known  bool
}

// constants keeps what each variable holds. Requests share the file, and a
// variable counts as unknown while it is evaluated, so one evaluates at a time.
type constants struct {
	f         *File
	mu        sync.Mutex
	variables map[string]constant
}

func (f *File) Constant(e *Expr) ([]string, bool) {
	f.constants.mu.Lock()
	defer f.constants.mu.Unlock()
	return f.constants.eval(e)
}

func (f *File) holds(condition *Expr) (holds, known bool) {
	f.constants.mu.Lock()
	defer f.constants.mu.Unlock()
	return f.constants.condition(condition)
}

func (c *constants) scalar(e *Expr) (string, bool) {
	values, ok := c.eval(e)
	if !ok || len(values) != 1 {
		return "", false
	}
	return values[0], true
}

func (c *constants) eval(e *Expr) ([]string, bool) {
	if e == nil {
		return nil, false
	}
	switch e.Kind {
	case ExprString:
		s, ok := c.str(e.Str)
		if !ok {
			return nil, false
		}
		return []string{s}, true
	case ExprGroup:
		return c.eval(e.Args[0])
	case ExprList:
		var out []string
		for _, item := range e.Args {
			values, ok := c.eval(item)
			if !ok {
				return nil, false
			}
			out = append(out, values...)
		}
		return out, true
	case ExprBinary:
		return c.binary(e)
	case ExprRoot:
		s, ok := c.scalar(e.Args[0])
		if !ok {
			return nil, false
		}
		return []string{"/" + s}, true
	case ExprIf:
		return c.conditional(e)
	case ExprVariable:
		return c.variable(e.Name.Text)
	case ExprNot:
		values, ok := c.eval(e.Args[0])
		return truth(len(values) == 0), ok
	case ExprCall:
		return c.assertion(e)
	case ExprBacktick, ExprBad:
	}
	return nil, false
}

func truth(holds bool) []string {
	if holds {
		return []string{"true"}
	}
	return nil
}

func (c *constants) assertion(e *Expr) ([]string, bool) {
	if e.Name.Text != "assert" || len(e.Args) == 0 {
		return nil, false
	}
	values, ok := c.eval(e.Args[0])
	if !ok || len(values) == 0 {
		return nil, false
	}
	if c.f.Enabled("lists") {
		return values, true
	}
	return []string{""}, true
}

func (c *constants) binary(e *Expr) ([]string, bool) {
	switch e.Op {
	case "||", "&&":
		left, ok := c.eval(e.Args[0])
		switch {
		case !ok:
			return nil, false
		case len(left) > 0 && e.Op == "||":
			return left, true
		case len(left) == 0 && e.Op == "&&":
			return nil, true
		}
		return c.eval(e.Args[1])
	case "++":
		left, okLeft := c.eval(e.Args[0])
		right, okRight := c.eval(e.Args[1])
		if !okLeft || !okRight || size(left)+size(right) > maxComputed {
			return nil, false
		}
		return slices.Concat(left, right), true
	}
	if isComparison(e) {
		holds, ok := c.condition(e)
		return truth(holds), ok
	}
	left, okLeft := c.scalar(e.Args[0])
	right, okRight := c.scalar(e.Args[1])
	if !okLeft || !okRight {
		return nil, false
	}
	switch e.Op {
	case "+":
		return computed(left, right)
	case "/":
		return computed(left, "/", right)
	}
	return nil, false
}

// size counts an empty string too, as a list of them grows like any other.
func size(values []string) int {
	total := len(values)
	for _, value := range values {
		total += len(value)
	}
	return total
}

func computed(parts ...string) ([]string, bool) {
	if size(parts) > maxComputed {
		return nil, false
	}
	return []string{strings.Join(parts, "")}, true
}

func (c *constants) conditional(e *Expr) ([]string, bool) {
	holds, ok := c.condition(e.Args[0])
	switch {
	case !ok:
		return nil, false
	case holds:
		return c.eval(e.Args[1])
	case len(e.Args) > 2:
		return c.eval(e.Args[2])
	}
	return nil, true
}

func (c *constants) condition(cond *Expr) (bool, bool) {
	if !isComparison(cond) {
		return false, false
	}
	left, okLeft := c.scalar(cond.Args[0])
	right, okRight := c.scalar(cond.Args[1])
	if !okLeft || !okRight {
		return false, false
	}
	switch cond.Op {
	case "==":
		return left == right, true
	case "!=":
		return left != right, true
	case "=~", "!~":
		re, err := regexp.Compile(right)
		if err != nil {
			return false, false
		}
		return re.MatchString(left) == (cond.Op == "=~"), true
	}
	return false, false
}

func (c *constants) variable(name string) ([]string, bool) {
	if held, seen := c.variables[name]; seen {
		return held.values, held.known
	}
	a, assigned := c.f.assigned[name]
	if !assigned {
		return nil, false
	}
	c.variables[name] = constant{}
	values, known := c.eval(a.Value)
	c.variables[name] = constant{values: values, known: known}
	return values, known
}

func (c *constants) str(lit *StringLit) (string, bool) {
	switch lit.Prefix {
	case 'x':
		return staticExpansion(lit.Value)
	case 'f':
		return c.format(lit)
	}
	return lit.Value, true
}

func (c *constants) format(lit *StringLit) (string, bool) {
	var template strings.Builder
	var values []string
	for _, seg := range lit.Segments {
		switch seg.Kind {
		case FragmentText:
			template.WriteString(c.f.Text[seg.Span.Start:seg.Span.End])
		case FragmentEscape:
			template.WriteString("{{")
		case FragmentInterpolation:
			value, ok := c.scalar(seg.Interp)
			if !ok {
				return "", false
			}
			template.WriteString(placeholder(len(values)))
			values = append(values, value)
		}
	}
	out, invalid := cook(template.String(), !lit.Raw(), lit.Indented())
	if invalid != "" {
		return "", false
	}
	for i, v := range values {
		out = strings.Replace(out, placeholder(i), v, 1)
	}
	return out, true
}

func placeholder(i int) string { return "\x00" + strconv.Itoa(i) + "\x00" }

func staticExpansion(s string) (string, bool) {
	if s == "~" || strings.HasPrefix(s, "~/") {
		return "", false
	}
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] != char.Dollar:
			sb.WriteByte(s[i])
		case i+1 < len(s) && s[i+1] == char.Dollar:
			sb.WriteByte(char.Dollar)
			i++
		case i+1 < len(s) && (s[i+1] == char.LeftBrace || s[i+1] == char.Underscore || char.Alnum(s[i+1])):
			return "", false
		default:
			sb.WriteByte(char.Dollar)
		}
	}
	return sb.String(), true
}
