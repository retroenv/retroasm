package ast

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/retroenv/retroasm/pkg/expression"
	"github.com/retroenv/retroasm/pkg/lexer/token"
	"github.com/retroenv/retrogolib/arch"
	"github.com/retroenv/retrogolib/assert"
)

func TestNodeCopyPreservesMetadata(t *testing.T) {
	handle := &entryHandle{}
	original := &node{
		comment: "original",
		handle:  handle,
	}
	copied := original.copyNode()
	assert.Equal(t, "original", copied.inlineComment())
	assert.True(t, copied.entryHandle() == handle)

	copied.SetComment("copy")
	copied.setEntryHandle(nil)
	assert.Equal(t, "original", original.inlineComment())
	assert.True(t, original.entryHandle() == handle)

	var empty *node
	copyOfEmpty := empty.copyNode()
	assert.Empty(t, copyOfEmpty.inlineComment())
	assert.Nil(t, copyOfEmpty.entryHandle())
	copyOfEmpty.SetComment("new comment")
	assert.Equal(t, "new comment", copyOfEmpty.inlineComment())
}

// TestNodeCopies checks that a copy keeps each field and owns its comment.
func TestNodeCopies(t *testing.T) {
	for _, node := range nodeCopyCases() {
		t.Run(fmt.Sprintf("%T", node), func(t *testing.T) {
			original := fillScalarFields(node)
			original.SetComment("original")
			copied := original.Copy()
			assert.Equal(t, original, copied)
			copied.SetComment("copy")

			assert.Equal(t, "original", InlineComment(original))
			assert.Equal(t, "copy", InlineComment(copied))
		})
	}

	assert.Empty(t, InlineComment(&Comment{Message: "standalone"}))
}

func nodeCopyCases() []Node {
	return []Node{
		NewInstruction("nop", 0, nil, nil),
		NewLabel("entry"),
		NewNumber(1),
		NewIdentifier("value"),
		NewExpression(token.Token{
			Type:  token.Number,
			Value: "1",
		}),
		NewOperator("+"),
		NewRegisterValue(1, NewNumber(2)),
		NewRegisterRegisterValue(1, 2, NewNumber(3)),
		NewInstructionArgument(1),
		NewInstructionArguments(NewNumber(1)),
		NewData(DataType, 1),
		NewAlias("value"),
		NewBank(1),
		NewBase(nil),
		NewOffsetCounter(1),
		NewSegment("code"),
		NewIf(nil),
		NewIfdef("value"),
		NewIfndef("value"),
		NewElse(),
		NewElseIf(nil),
		NewEndif(),
		Configuration{
			node:       &node{},
			Item:       ConfigMapper,
			Expression: expression.New(),
		},
		NewRept(nil),
		NewEndr(),
		NewScope("local"),
		NewScopeEnd(),
		NewEnum(nil),
		NewEnumEnd(),
		NewFunction("main"),
		NewFunctionEnd(),
		NewInclude("data.bin", true, 0, 1),
		NewMacro("load"),
		NewError("failure"),
		NewVariable("value", 1),
	}
}

// fillScalarFields returns the node with a nonzero value in each exported
// scalar field, thus a field that Copy does not keep makes a difference.
func fillScalarFields(original Node) Node {
	value := reflect.New(reflect.TypeOf(original)).Elem()
	value.Set(reflect.ValueOf(original))
	for _, field := range reflect.VisibleFields(value.Type()) {
		target := value.FieldByIndex(field.Index)
		if !target.CanSet() || !target.IsZero() {
			continue
		}

		switch {
		case target.CanInt():
			target.SetInt(1)
		case target.CanUint():
			target.SetUint(1)
		case target.Kind() == reflect.Bool:
			target.SetBool(true)
		case target.Kind() == reflect.String:
			target.SetString("filled")
		}
	}

	return value.Interface().(Node)
}

func TestInstructionFromNode(t *testing.T) {
	instr := NewInstruction("lda", 1, NewNumber(42), nil)

	for _, node := range []Node{instr, &instr} {
		got, ok := InstructionFromNode(node)
		assert.True(t, ok)
		assert.Equal(t, instr, got)
	}

	var nilInstr *Instruction
	_, ok := InstructionFromNode(nilInstr)
	assert.False(t, ok)
}

func TestWithInstructionOpcodeID(t *testing.T) {
	identity := NewOpcodeID(arch.Z80, 7)
	original := NewInstruction("ld", 0, nil, nil)

	updated := WithInstructionOpcodeID(original, identity)
	instruction, ok := InstructionFromNode(updated)
	assert.True(t, ok)
	assert.Equal(t, identity, instruction.OpcodeID)
	assert.Equal(t, OpcodeID{}, original.OpcodeID)
	assert.True(t, identity.ValidFor(arch.Z80))
	assert.False(t, identity.ValidFor(arch.SM83))
}

func TestIsInstruction(t *testing.T) {
	instr := NewInstruction("nop", 0, nil, nil)
	assert.True(t, IsInstruction(instr))
	assert.True(t, IsInstruction(&instr))

	var nilInstr *Instruction
	assert.False(t, IsInstruction(nilInstr))
	assert.False(t, IsInstruction(NewNumber(1)))
}

func TestIsLabel(t *testing.T) {
	label := NewLabel("loop")
	assert.True(t, IsLabel(label))
	assert.True(t, IsLabel(&label))

	var nilLabel *Label
	assert.False(t, IsLabel(nilLabel))
	assert.False(t, IsLabel(NewNumber(1)))
}

func TestLabelIndices(t *testing.T) {
	label := NewLabel("start")
	nodes := []Node{
		&label,
		NewInstruction("nop", 0, nil, nil),
		NewLabel("done"),
	}

	indices := LabelIndices(nodes)
	assert.Len(t, indices, 2)
	assert.Equal(t, 0, indices["start"])
	assert.Equal(t, 2, indices["done"])
}

func TestFillLabelIndices(t *testing.T) {
	indices := map[string]int{"stale": 7}
	FillLabelIndices([]Node{NewLabel("only")}, indices)

	assert.Len(t, indices, 1)
	assert.Equal(t, 0, indices["only"])
}

func TestIdentifierName(t *testing.T) {
	identifier := NewIdentifier("target")

	for _, node := range []Node{identifier, &identifier} {
		got, ok := IdentifierName(node)
		assert.True(t, ok)
		assert.Equal(t, identifier.Name, got)
	}

	var nilIdentifier *Identifier
	_, ok := IdentifierName(nilIdentifier)
	assert.False(t, ok)
}

func TestLabelName(t *testing.T) {
	label := NewLabel("loop")

	for _, node := range []Node{label, &label} {
		got, ok := LabelName(node)
		assert.True(t, ok)
		assert.Equal(t, label.Name, got)
	}

	var nilLabel *Label
	_, ok := LabelName(nilLabel)
	assert.False(t, ok)
}

func TestNumberValue(t *testing.T) {
	number := NewNumber(42)

	for _, node := range []Node{number, &number} {
		got, ok := NumberValue(node)
		assert.True(t, ok)
		assert.Equal(t, number.Value, got)
	}

	var nilNumber *Number
	_, ok := NumberValue(nilNumber)
	assert.False(t, ok)
}

func TestSymbolName(t *testing.T) {
	label := NewLabel("loop")
	identifier := NewIdentifier("target")
	tests := []struct {
		node Node
		want string
	}{
		{node: label, want: label.Name},
		{node: &label, want: label.Name},
		{node: identifier, want: identifier.Name},
		{node: &identifier, want: identifier.Name},
	}
	for _, test := range tests {
		assert.Equal(t, test.want, SymbolName(test.node))
	}

	var nilIdentifier *Identifier
	assert.Equal(t, "", SymbolName(nilIdentifier))
}

func TestSameOperand(t *testing.T) {
	number := NewNumber(42)
	identifier := NewIdentifier("target")
	label := NewLabel("target")

	assert.True(t, SameOperand(number, &number))
	assert.True(t, SameOperand(identifier, &label))
	assert.True(t, SameOperand(nil, nil))
	assert.False(t, SameOperand(number, identifier))
	assert.False(t, SameOperand(identifier, NewIdentifier("other")))
}

func TestInstruction_ArgumentSymbolName(t *testing.T) {
	labelInstr := NewInstruction("beq", 1, NewLabel("done"), nil)
	assert.Equal(t, "done", labelInstr.ArgumentSymbolName())

	identifierInstr := NewInstruction("jmp", 1, NewIdentifier("main"), nil)
	assert.Equal(t, "main", identifierInstr.ArgumentSymbolName())

	numberInstr := NewInstruction("lda", 1, NewNumber(42), nil)
	assert.Equal(t, "", numberInstr.ArgumentSymbolName())
}

func TestExpression_Copy(t *testing.T) {
	original := NewExpression(
		token.Token{
			Type:  token.Identifier,
			Value: "target",
		},
		token.Token{Type: token.Plus},
		token.Token{
			Type:  token.Number,
			Value: "1",
		},
	)

	copied, ok := original.Copy().(Expression)
	assert.True(t, ok)
	assert.NotNil(t, copied.Value)
	assert.Len(t, copied.Value.Tokens(), 3)
}

func TestData_Copy(t *testing.T) {
	t.Run("data with nil values", func(t *testing.T) {
		original := NewData(DataType, 1)

		copied, ok := original.Copy().(Data)
		assert.True(t, ok)
		assert.Equal(t, DataType, copied.Type)
		assert.Equal(t, 1, copied.Width)
		assert.NotNil(t, copied.Size)
		assert.Nil(t, copied.Values)
	})

	t.Run("data with value expressions", func(t *testing.T) {
		original := NewData(AddressType, 2)
		original.Values = []*expression.Expression{
			expression.New(token.Token{
				Type:  token.Identifier,
				Value: "target",
			}),
			expression.New(token.Token{
				Type:  token.Number,
				Value: "1",
			}),
		}
		original.ReferenceType = FullAddress
		original.Fill = true

		copied, ok := original.Copy().(Data)
		original.Values[0].AddTokens(token.Token{Type: token.Plus})

		assert.True(t, ok)
		assert.Equal(t, AddressType, copied.Type)
		assert.Equal(t, 2, copied.Width)
		assert.Equal(t, FullAddress, copied.ReferenceType)
		assert.True(t, copied.Fill)
		assert.Len(t, copied.Values, 2)
		assert.Len(t, copied.Values[0].Tokens(), 1)
		assert.NotNil(t, copied.Size)
	})
}

type dataValidationCase struct {
	name string
	data Data
}

func invalidDataCases(newValue func() *expression.Expression) []dataValidationCase {
	return []dataValidationCase{
		{name: "invalid type", data: NewData(InvalidDataType, 1)},
		{name: "invalid width", data: NewData(DataType, 0)},
		{name: "nil size", data: Data{
			node:   &node{},
			Type:   DataType,
			Width:  1,
			Values: []*expression.Expression{newValue()},
		}},
		{name: "missing values", data: NewData(DataType, 1)},
		{name: "nil value", data: Data{
			node:   &node{},
			Type:   DataType,
			Width:  1,
			Size:   expression.New(),
			Values: []*expression.Expression{nil},
		}},
		{name: "empty value", data: Data{
			node:   &node{},
			Type:   DataType,
			Width:  1,
			Size:   expression.New(),
			Values: []*expression.Expression{expression.New()},
		}},
	}
}

func invalidAddressCases(newValue func() *expression.Expression) []dataValidationCase {
	return []dataValidationCase{
		{name: "data with reference type", data: Data{
			node:          &node{},
			Type:          DataType,
			Width:         1,
			ReferenceType: FullAddress,
			Size:          expression.New(),
			Values:        []*expression.Expression{newValue()},
		}},
		{name: "address with invalid reference", data: Data{
			node:   &node{},
			Type:   AddressType,
			Width:  2,
			Size:   expression.New(),
			Values: []*expression.Expression{newValue()},
		}},
		{name: "address with expression", data: Data{
			node:          &node{},
			Type:          AddressType,
			Width:         2,
			ReferenceType: FullAddress,
			Size:          expression.New(),
			Values: []*expression.Expression{expression.New(token.Token{
				Type:  token.Number,
				Value: "1",
			}, token.Token{
				Type:  token.Plus,
				Value: "+",
			}, token.Token{
				Type:  token.Number,
				Value: "2",
			})},
		}},
		{name: "address fill", data: Data{
			node:          &node{},
			Type:          AddressType,
			Width:         2,
			ReferenceType: FullAddress,
			Fill:          true,
			Size:          newValue(),
			Values:        []*expression.Expression{newValue()},
		}},
		{
			name: "fill without size",
			data: Data{
				node:  &node{},
				Type:  DataType,
				Width: 1,
				Fill:  true,
				Size:  expression.New(),
			},
		}}
}

func TestData_Validate(t *testing.T) {
	newValue := func() *expression.Expression {
		return expression.New(token.Token{
			Type:  token.Number,
			Value: "1",
		})
	}

	validData := NewData(DataType, 1)
	validData.Values = []*expression.Expression{newValue()}
	assert.NoError(t, validData.Validate())

	validFill := NewData(DataType, 2)
	validFill.Fill = true
	validFill.Size = newValue()
	assert.NoError(t, validFill.Validate())

	tests := append(invalidDataCases(newValue), invalidAddressCases(newValue)...)
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.ErrorIs(t, test.data.Validate(), ErrInvalidData)
		})
	}

	address := NewData(AddressType, 2)
	address.ReferenceType = FullAddress
	address.Values = []*expression.Expression{newValue()}
	for _, candidate := range []Node{address, &address} {
		data, ok := DataFromNode(candidate)
		assert.True(t, ok)
		assert.Equal(t, AddressType, data.Type)
	}
}

func TestConfiguration_CopyWithoutExpression(t *testing.T) {
	// A numeric configuration has no expression, so its copy must keep a nil expression.
	original := NewConfiguration(ConfigMapper)
	original.Value = 4

	copied, ok := original.Copy().(Configuration)
	assert.True(t, ok)
	assert.Equal(t, ConfigMapper, copied.Item)
	assert.Equal(t, uint64(4), copied.Value)
	assert.Nil(t, copied.Expression)
}

func TestInstructionCopyKeepsMetadataIndependent(t *testing.T) {
	t.Parallel()
	identifier := NewIdentifier("value")
	identifier.Arguments = []token.Token{
		{Type: token.Number, Value: "1"},
	}
	for _, argument := range []Node{NewNumber(42), identifier, NewLabel("value"), nil} {
		original := NewInstruction("lda", 1, argument, []Modifier{{Value: "1"}})
		original.OpcodeID = NewOpcodeID(arch.Z80, 7)
		original.SetComment("instruction")
		original.setEntryHandle(&entryHandle{})
		if argument != nil {
			argument.SetComment("operand")
			argument.(entryCarrier).setEntryHandle(&entryHandle{})
		}
		copied := original.Copy().(Instruction)
		assert.Equal(t, original, copied)
		assert.Equal(t, "instruction", InlineComment(copied))
		copied.SetComment("changed instruction")
		copied.setEntryHandle(nil)
		copied.Modifier[0].Value = "2"
		assert.Equal(t, "instruction", InlineComment(original))
		assert.NotNil(t, original.entryHandle())
		assert.Equal(t, "1", original.Modifier[0].Value)
		if argument == nil {
			continue
		}
		assert.Equal(t, "operand", InlineComment(copied.Argument))
		copied.Argument.SetComment("changed operand")
		copied.Argument.(entryCarrier).setEntryHandle(nil)
		assert.Equal(t, "operand", InlineComment(original.Argument))
		assert.NotNil(t, original.Argument.(entryCarrier).entryHandle())
		assert.Equal(t, "changed instruction", InlineComment(copied))
		if copiedIdentifier, ok := copied.Argument.(Identifier); ok {
			copiedIdentifier.Arguments[0].Value = "2"
			assert.Equal(t, "1", original.Argument.(Identifier).Arguments[0].Value)
		}
	}
}

func TestInstructionCopyAcceptsNilMetadata(t *testing.T) {
	t.Parallel()
	for _, argument := range []Node{Number{Value: 42}, Identifier{Name: "value"}} {
		original := Instruction{Argument: argument}
		copied := original.Copy().(Instruction)
		copied.SetComment("instruction")
		copied.Argument.SetComment("operand")
		assert.Empty(t, InlineComment(original))
		assert.Empty(t, InlineComment(original.Argument))
		assert.Equal(t, "instruction", InlineComment(copied))
		assert.Equal(t, "operand", InlineComment(copied.Argument))
	}
}

func TestInstructionCopyKeepsExplicitSize(t *testing.T) {
	t.Parallel()

	instruction := NewInstruction("lda", 1, NewNumber(0x12), nil)
	instruction.ExplicitSize = true

	copied, ok := instruction.Copy().(Instruction)
	assert.True(t, ok)
	assert.True(t, copied.ExplicitSize)
}

func TestInstructionCopyKeepsModifierOperatorsIndependent(t *testing.T) {
	operator := NewOperator("+")
	operator.SetComment("source operator")
	original := NewInstruction("lda", 1, NewNumber(1), []Modifier{{
		Operator: operator,
		Value:    "1",
	}})
	copied := original.Copy().(Instruction)
	copied.Modifier[0].Operator.SetComment("copy operator")
	assert.Equal(t, "source operator", InlineComment(original.Modifier[0].Operator))
	assert.Equal(t, "copy operator", InlineComment(copied.Modifier[0].Operator))
}
