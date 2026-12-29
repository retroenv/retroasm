package assembler

import (
	"strings"
	"testing"

	asmcpu6502 "github.com/retroenv/retroasm/pkg/arch/cpu6502"
	"github.com/retroenv/retroasm/pkg/parser/ast"
	"github.com/retroenv/retroasm/pkg/scope"
	cpu6502 "github.com/retroenv/retrogolib/arch/cpu/cpu6502"
	"github.com/retroenv/retrogolib/assert"
	"github.com/retroenv/retrogolib/set"
)

func TestModifierOffset(t *testing.T) { //nolint:funlen
	tests := []struct {
		name       string
		modifiers  []ast.Modifier
		wantOffset int64
		wantErr    bool
	}{
		{
			name:       "empty modifiers",
			modifiers:  nil,
			wantOffset: 0,
		},
		{
			name: "single addition",
			modifiers: []ast.Modifier{
				{Operator: ast.NewOperator("+"), Value: "5"},
			},
			wantOffset: 5,
		},
		{
			name: "single subtraction",
			modifiers: []ast.Modifier{
				{Operator: ast.NewOperator("-"), Value: "3"},
			},
			wantOffset: -3,
		},
		{
			name: "multiple modifiers cumulative",
			modifiers: []ast.Modifier{
				{Operator: ast.NewOperator("+"), Value: "10"},
				{Operator: ast.NewOperator("-"), Value: "4"},
				{Operator: ast.NewOperator("+"), Value: "1"},
			},
			wantOffset: 7,
		},
		{
			name: "hex value modifier",
			modifiers: []ast.Modifier{
				{Operator: ast.NewOperator("+"), Value: "$10"},
			},
			wantOffset: 16,
		},
		{
			name: "invalid number value",
			modifiers: []ast.Modifier{
				{Operator: ast.NewOperator("+"), Value: "xyz"},
			},
			wantErr: true,
		},
		{
			name: "unsupported operator",
			modifiers: []ast.Modifier{
				{Operator: ast.NewOperator("*"), Value: "2"},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := modifierOffset(tt.modifiers)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.wantOffset, got)
		})
	}
}

func TestNameWithModifiers(t *testing.T) { //nolint:funlen
	tests := []struct {
		name      string
		symName   string
		modifiers []ast.Modifier
		want      string
		wantErr   bool
	}{
		{
			name:      "no modifiers",
			symName:   "label",
			modifiers: nil,
			want:      "label",
		},
		{
			name:    "positive offset",
			symName: "noise",
			modifiers: []ast.Modifier{
				{Operator: ast.NewOperator("+"), Value: "5"},
			},
			want: "noise+5",
		},
		{
			name:    "negative offset",
			symName: "label",
			modifiers: []ast.Modifier{
				{Operator: ast.NewOperator("-"), Value: "3"},
			},
			want: "label-3",
		},
		{
			name:    "zero offset",
			symName: "base",
			modifiers: []ast.Modifier{
				{Operator: ast.NewOperator("+"), Value: "0"},
			},
			want: "base+0",
		},
		{
			name:    "combined modifiers net positive",
			symName: "tileData",
			modifiers: []ast.Modifier{
				{Operator: ast.NewOperator("+"), Value: "8"},
				{Operator: ast.NewOperator("-"), Value: "2"},
			},
			want: "tileData+6",
		},
		{
			name:    "invalid modifier propagates error",
			symName: "label",
			modifiers: []ast.Modifier{
				{Operator: ast.NewOperator("+"), Value: "bad"},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := nameWithModifiers(tt.symName, tt.modifiers)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestParseInstruction(t *testing.T) { //nolint:funlen
	tests := []struct {
		name    string
		ins     ast.Instruction
		wantArg any
		wantErr bool
	}{
		{
			name:    "no argument no modifier",
			ins:     ast.NewInstruction("nop", 0, nil, nil),
			wantArg: nil,
		},
		{
			name:    "number argument no modifier",
			ins:     ast.NewInstruction("lda", 0, ast.NewNumber(0xFF), nil),
			wantArg: uint64(0xFF),
		},
		{
			name: "number argument with addition modifier",
			ins: ast.NewInstruction("lda", 0, ast.NewNumber(0x10), []ast.Modifier{
				{Operator: ast.NewOperator("+"), Value: "5"},
			}),
			wantArg: uint64(0x15),
		},
		{
			name: "number argument with subtraction modifier",
			ins: ast.NewInstruction("lda", 0, ast.NewNumber(0x10), []ast.Modifier{
				{Operator: ast.NewOperator("-"), Value: "2"},
			}),
			wantArg: uint64(0x0E),
		},
		{
			name:    "label argument no modifier",
			ins:     ast.NewInstruction("jmp", 0, ast.NewLabel("loop"), nil),
			wantArg: reference{name: "loop"},
		},
		{
			name: "label argument with positive modifier",
			ins: ast.NewInstruction("jmp", 0, ast.NewLabel("tileData"), []ast.Modifier{
				{Operator: ast.NewOperator("+"), Value: "8"},
			}),
			wantArg: reference{name: "tileData+8"},
		},
		{
			name: "label argument with negative modifier",
			ins: ast.NewInstruction("jmp", 0, ast.NewLabel("base"), []ast.Modifier{
				{Operator: ast.NewOperator("-"), Value: "3"},
			}),
			wantArg: reference{name: "base-3"},
		},
		{
			name:    "identifier argument no modifier",
			ins:     ast.NewInstruction("jsr", 0, ast.NewIdentifier("myFunc"), nil),
			wantArg: reference{name: "myFunc"},
		},
		{
			name: "identifier argument with modifier",
			ins: ast.NewInstruction("jsr", 0, ast.NewIdentifier("noise"), []ast.Modifier{
				{Operator: ast.NewOperator("+"), Value: "1"},
			}),
			wantArg: reference{name: "noise+1"},
		},
		{
			name: "invalid modifier on number argument",
			ins: ast.NewInstruction("lda", 0, ast.NewNumber(0x10), []ast.Modifier{
				{Operator: ast.NewOperator("+"), Value: "bad"},
			}),
			wantErr: true,
		},
		{
			name: "invalid modifier on label argument",
			ins: ast.NewInstruction("jmp", 0, ast.NewLabel("label"), []ast.Modifier{
				{Operator: ast.NewOperator("*"), Value: "2"},
			}),
			wantErr: true,
		},
		{
			name: "typed argument without modifiers",
			ins: ast.NewInstruction(
				"ld",
				0,
				ast.NewInstructionArgument(testTypedInstructionArgument{
					register: "a",
					width:    8,
				}),
				nil,
			),
			wantArg: testTypedInstructionArgument{
				register: "a",
				width:    8,
			},
		},
		{
			name: "typed argument with modifiers returns error",
			ins: ast.NewInstruction(
				"ld",
				0,
				ast.NewInstructionArgument(testTypedInstructionArgument{
					register: "a",
					width:    8,
				}),
				[]ast.Modifier{
					{Operator: ast.NewOperator("+"), Value: "1"},
				},
			),
			wantErr: true,
		},
		{
			name: "multi operand argument conversion",
			ins: ast.NewInstruction(
				"ld",
				0,
				ast.NewInstructionArguments(
					ast.NewInstructionArgument(testTypedInstructionArgument{
						register: "a",
						width:    8,
					}),
					ast.NewNumber(0x2A),
					ast.NewLabel("target"),
				),
				nil,
			),
			wantArg: []any{
				testTypedInstructionArgument{
					register: "a",
					width:    8,
				},
				uint64(0x2A),
				reference{name: "target"},
			},
		},
		{
			name: "multi operand with modifiers returns error",
			ins: ast.NewInstruction(
				"ld",
				0,
				ast.NewInstructionArguments(ast.NewNumber(1), ast.NewNumber(2)),
				[]ast.Modifier{
					{Operator: ast.NewOperator("+"), Value: "1"},
				},
			),
			wantErr: true,
		},
		{
			name: "register value argument with immediate",
			ins: ast.NewInstruction(
				"ld",
				0,
				ast.NewRegisterValue(7, ast.NewNumber(0x2A)),
				nil,
			),
			wantArg: RegisterValueArgument{
				Register: 7,
				Value:    uint64(0x2A),
			},
		},
		{
			name: "register value argument with label",
			ins: ast.NewInstruction(
				"ld",
				0,
				ast.NewRegisterValue(4, ast.NewLabel("target")),
				nil,
			),
			wantArg: RegisterValueArgument{
				Register: 4,
				Value:    reference{name: "target"},
			},
		},
		{
			name: "register register value argument with label",
			ins: ast.NewInstruction(
				"ld",
				0,
				ast.NewRegisterRegisterValue(1, 2, ast.NewLabel("target")),
				nil,
			),
			wantArg: RegisterRegisterValueArgument{
				Register1: 1,
				Register2: 2,
				Value:     reference{name: "target"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nodes, err := parseInstruction(tt.ins)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
			assert.Len(t, nodes, 1)

			ins, ok := nodes[0].(*instruction)
			assert.True(t, ok)
			assert.Equal(t, tt.wantArg, ins.argument)
		})
	}
}

func TestParseScope(t *testing.T) {
	fileScope := scope.New(nil)
	p := &parseAST[struct{}]{
		currentScope: fileScope,
	}

	nodes, err := parseASTNode(t.Context(), p, ast.NewScope("inner"))
	assert.NoError(t, err)
	assert.Len(t, nodes, 2)
	assert.NotNil(t, p.currentScope)
	assert.Equal(t, fileScope, p.currentScope.Parent())

	scopeNode, ok := nodes[0].(scopeChange)
	assert.True(t, ok)
	assert.Equal(t, p.currentScope, scopeNode.scope)

	symNode, ok := nodes[1].(*symbol)
	assert.True(t, ok)

	sym, err := fileScope.GetSymbol("inner")
	assert.NoError(t, err)
	assert.Equal(t, symNode.Symbol, sym)
}

func TestParseUnnamedScope(t *testing.T) {
	fileScope := scope.New(nil)
	p := &parseAST[struct{}]{
		currentScope: fileScope,
	}

	nodes, err := parseASTNode(t.Context(), p, ast.NewScope(""))
	assert.NoError(t, err)
	assert.Len(t, nodes, 1)
	assert.Equal(t, fileScope, p.currentScope.Parent())

	scopeNode, ok := nodes[0].(scopeChange)
	assert.True(t, ok)
	assert.Equal(t, p.currentScope, scopeNode.scope)
}

func TestParseScopeEnd(t *testing.T) {
	fileScope := scope.New(nil)
	childScope := scope.New(fileScope)
	p := &parseAST[struct{}]{
		currentScope: childScope,
	}

	nodes, err := parseASTNode(t.Context(), p, ast.NewScopeEnd())
	assert.NoError(t, err)
	assert.Len(t, nodes, 1)
	assert.Equal(t, fileScope, p.currentScope)

	scopeNode, ok := nodes[0].(scopeChange)
	assert.True(t, ok)
	assert.Equal(t, fileScope, scopeNode.scope)
}

func TestParseScopeEndWithoutParent(t *testing.T) {
	p := &parseAST[struct{}]{
		currentScope: scope.New(nil),
	}

	_, err := parseASTNode(t.Context(), p, ast.NewScopeEnd())
	assert.Error(t, err)
}

func TestParseSourceIncludeCycle(t *testing.T) {
	cfg := asmcpu6502.New()
	assert.NoError(t, cfg.ReadCa65Config(strings.NewReader(unitTestConfig)))

	p := &parseAST[*cpu6502.Instruction]{
		cfg: cfg,
		fileReader: func(name string) ([]byte, error) {
			switch name {
			case "defs.asm":
				return []byte(".include \"more.asm\"\n"), nil
			case "more.asm":
				return []byte(".include \"defs.asm\"\n"), nil
			default:
				return nil, nil
			}
		},
		includeActive: set.New[string](),
		currentScope:  scope.New(nil),
		segments:      map[string]*segment{},
	}

	_, err := parseASTNode(t.Context(), p, ast.NewInclude("defs.asm", false, 0, 0))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "include cycle detected")
	assert.Contains(t, err.Error(), "defs.asm -> more.asm -> defs.asm")
}

type testTypedInstructionArgument struct {
	register string
	width    int
}
