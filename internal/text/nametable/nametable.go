package nametable

import (
	"fmt"
)

type Table[E ~uint8] []string

func (t Table[E]) Name(e E) string {
	if int(e) >= len(t) || t[e] == "" {
		panic(fmt.Sprintf("nametable: %T %d has no name", e, e))
	}
	return t[e]
}

func (t Table[E]) Named(name string) (E, bool) {
	for e, n := range t {
		if n != "" && n == name {
			return E(e), true
		}
	}
	return 0, false
}
