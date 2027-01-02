package projection

import "testing"

func TestInheritedAssignsWhatAScriptReads(t *testing.T) {
	outer := Inherit([]string{"A", "B", "path"})
	inner := outer.Child()
	sibling := outer.Child()
	inner.Add("C")
	sibling.Add("D")
	for _, tt := range []struct {
		name  string
		names *Inherited
		text  string
		want  string
	}{
		{"none", Inherit(nil), "echo $A", ""},
		{"read names and those of a shell", outer, "echo $A $C", "A=x\npath=x\n"},
		{"names of the parent", inner, "echo $C $B", "B=x\nC=x\npath=x\n"},
		{"names of a scope beside it", sibling, "echo $C $D", "D=x\npath=x\n"},
		{"a name folded over two lines", Inherit([]string{"AB"}), "echo $A\\\n  B", "AB=x\n"},
	} {
		if got := tt.names.assignments(tt.text, "x"); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}
