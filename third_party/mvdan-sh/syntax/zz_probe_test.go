package syntax

import (
	"strings"
	"testing"
)

func TestZZProbe(t *testing.T) {
	for _, in := range []string{"items+=((1))\n", "x=$(( a -lt b ))\n"} {
		p := NewParser(RecoverErrors(10))
		_, err := p.Parse(strings.NewReader(in), "")
		t.Logf("%q -> %v", in, err)
	}
}
