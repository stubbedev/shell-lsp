package syntax

import (
	"testing"
	"unsafe"
)

func TestNodesStaySmall(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("the sizes are those of a 64-bit platform")
	}
	for _, node := range []struct {
		name      string
		size, max uintptr
	}{
		{"Stmt", unsafe.Sizeof(Stmt{}), 88},
		{"CallExpr", unsafe.Sizeof(CallExpr{}), 48},
		{"Word", unsafe.Sizeof(Word{}), 24},
		{"Lit", unsafe.Sizeof(Lit{}), 32},
		{"ParamExp", unsafe.Sizeof(ParamExp{}), 88},
		{"Assign", unsafe.Sizeof(Assign{}), 72},
		{"ArrayElem", unsafe.Sizeof(ArrayElem{}), 88},
		{"CaseItem", unsafe.Sizeof(CaseItem{}), 120},
		{"FuncDecl", unsafe.Sizeof(FuncDecl{}), 112},
	} {
		if node.size > node.max {
			t.Errorf("%s takes %d bytes, more than the %d it is kept to", node.name, node.size, node.max)
		}
	}
}
