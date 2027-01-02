package parser

import (
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

func TestReferenceRoles(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		src  string
		want ReadRole
	}{
		{`[ -z "$v" ]`, ExistenceTest},
		{`[ ! -n "${v}" ]`, ExistenceTest},
		{`[[ -n $v ]]`, ExistenceTest},
		{`[[ ! -z "${v:-}" ]]`, ExistenceTest},
		{`[[ -n ${v#x} ]]`, ExistenceTest},
		{`[ -z "${#v}" ]`, ExistenceTest},
		{`test -z "$v"`, ExistenceTest},
		{`test ! -n "${v-}" -a -n "$w"`, ExistenceTest},
		{`[ -z "$v" -o "$w" ]`, ExistenceTest},
		{`[ "$v" ]`, ValueRead},
		{`[[ $v ]]`, ValueRead},
		{`[ -z "${v}x" ]`, ValueRead},
		{`[[ -z $v$w ]]`, ValueRead},
		{`[ -z "$(echo "$v")" ]`, ValueRead},
		{`test "$w" = -n "$v"`, ExistenceTest},
		{`test "$v" = -n`, ValueRead},
		{`command test -n "$v"`, ValueRead},
		{`echo -n "$v"`, ValueRead},
		{`v=${v:-d}`, SelfDefault},
		{`v="${v-}"`, SelfDefault},
		{`v=${v:=d}`, SelfDefault},
		{`v="${v=d}"`, SelfDefault},
		{`local v="${v:-$HOME}"`, SelfDefault},
		{`readonly v=${v:-d}`, SelfDefault},
		{`v=${v:-d} w=1`, SelfDefault},
		{`v=${v:-d} cmd`, SelfDefault},
		{`w=1 v="${v:-d}" cmd`, SelfDefault},
		{`v="${v:-} more"`, ValueRead},
		{`v=$w${v:-d}`, ValueRead},
		{`v+=${v:-d}`, ValueRead},
		{`v[1]=${v:-d}`, SelfDefault},
		{`v=${v[0]:-d}`, ValueRead},
		{`v=${v:+d}`, ValueRead},
		{`v=${v:?d}`, ValueRead},
		{`w=${v:-d}`, ValueRead},
		{`: "${v:=d}"`, DefaultAssign},
		{`: ${v=d}`, DefaultAssign},
		{`true "${v:=d}x"`, DefaultAssign},
		{`: "${w:=1}" "${v:=d}"`, DefaultAssign},
		{`: "${v:-d}"`, ValueRead},
		{`: "${v[0]:=d}"`, ValueRead},
		{`echo "${v:=d}"`, ValueRead},
		{`"${v:=d}"`, ValueRead},
	} {
		tree := Parse(c.src+"\n", dialect.Bash)
		if len(tree.Errors) != 0 {
			t.Fatalf("%q: errors = %v", c.src, messages(tree))
		}
		var got []ReadRole
		for _, r := range tree.References {
			if r.Name == "v" {
				got = append(got, r.Role)
			}
		}
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("%q: roles of v = %v, want [%v]", c.src, got, c.want)
		}
	}
}
