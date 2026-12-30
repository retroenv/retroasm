package ast

// Variable represents a variable reservation directive (.res, .rs).
type Variable struct {
	*node

	Name string
	Size int
	// UseOffsetCounter is true for a NESASM .rs reservation. The assembler
	// does not support it and returns an error.
	UseOffsetCounter bool
}

// NewVariable returns a new variable node.
func NewVariable(name string, size int) Variable {
	return Variable{
		node: &node{},
		Name: name,
		Size: size,
	}
}

// Copy returns a copy of the variable node.
func (v Variable) Copy() Node {
	return Variable{
		node:             v.node.copyNode(),
		Name:             v.Name,
		Size:             v.Size,
		UseOffsetCounter: v.UseOffsetCounter,
	}
}
