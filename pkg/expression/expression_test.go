package expression

import (
	"strings"
	"testing"

	"github.com/retroenv/retroasm/pkg/lexer"
	"github.com/retroenv/retroasm/pkg/lexer/token"
	"github.com/retroenv/retroasm/pkg/scope"
	"github.com/retroenv/retrogolib/assert"
)

func TestExpression(t *testing.T) {
	tests := []struct {
		input       string
		expected    any
		expectError bool
	}{
		{input: "2\n4", expected: []byte{2, 4}},
		{input: "2-4", expected: -2},
		{input: "2^3", expected: 1},
		{input: "6/2", expected: 3},
		{input: "6%4", expected: 2},
		{input: "(1+2)*2", expected: 6},
		{input: "((1+2)*2)+1", expected: 7},
		{input: "1+2*2", expected: 5},
		{input: "1+2-3+4", expected: 4},
		// x816 byte selectors share tokens with binary comparisons.
		{input: "<$07d6", expected: 0xd6},
		{input: ">$123456", expected: 0x34},
		{input: "^$123456", expected: 0x12},
		{input: "1<2", expected: 1},
		{input: "2>1", expected: 1},
		// Commas retain each independently evaluated data value.
		{input: "1+2,3+4", expected: []byte{3, 7}},
		{input: "8,<$1234,>$1234,39,24", expected: []byte{8, 0x34, 0x12, 39, 24}},
		// These are the priorities of C and asm6.
		{input: "6&3+1", expected: 4},
		{input: "1|6&3", expected: 3},
		{input: "1|2^3", expected: 1},
		{input: "6^3&1", expected: 7},
		{input: "1+1<<2", expected: 8},
		{input: "16>>1+1", expected: 4},
		{input: "3==1+2", expected: 1},
		{input: "3=1+2", expected: 1},
		{input: "1<<2==4", expected: 1},
		{input: "2<1+2", expected: 1},
		{input: "2>1+2", expected: 0},
		{input: "8-2-1", expected: 5},
		{input: "(1+2)*", expectError: true},
		{input: "(1+2", expectError: true},
		{input: "1+2)", expectError: true},
		{input: "1+a", expectError: true},
		{input: "1/0", expectError: true},
	}

	lexerCfg := lexer.Config{
		CommentPrefixes: []string{";"},
		DecimalPrefix:   '#',
	}

	for _, tt := range tests {
		lex := lexer.New(lexerCfg, strings.NewReader(tt.input))
		result, err := runEvaluation(t, lex)

		if tt.expectError {
			assert.NotNil(t, err, "expected error for input: "+tt.input)
		} else {
			assert.NoError(t, err, "input: "+tt.input)
		}

		if tt.expected == nil {
			tt.expected = 0
		}
		assert.Equal(t, tt.expected, result, "input: "+tt.input)
	}
}

func TestExpression_StructuredErrors(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		expectedErr error
	}{
		{
			name:        "division by zero",
			input:       "5/0",
			expectedErr: errDivisionByZero,
		},
		{
			name:        "missing left parenthesis",
			input:       "1+2)",
			expectedErr: errMismatchedParenthesis,
		},
		{
			name:        "missing right parenthesis",
			input:       "(1+2",
			expectedErr: errMismatchedParenthesis,
		},
	}

	lexerCfg := lexer.Config{
		CommentPrefixes: []string{";"},
		DecimalPrefix:   '#',
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lex := lexer.New(lexerCfg, strings.NewReader(tt.input))
			_, err := runEvaluation(t, lex)

			assert.Error(t, err)
			assert.ErrorIs(t, err, tt.expectedErr)
		})
	}
}

func TestExpression_InputValidation(t *testing.T) {
	sc := scope.New(nil)
	expr := New(token.Token{
		Type:  token.Number,
		Value: "42",
	})

	// Test invalid data width (negative values)
	_, err := expr.Evaluate(sc, -1)
	assert.Error(t, err)
	assert.ErrorContains(t, err, "invalid data width")

	// Test valid data widths (0 is allowed for binary data, 1+ for numeric data)
	_, err = expr.Evaluate(sc, 0)
	assert.NoError(t, err)

	_, err = expr.Evaluate(sc, 1)
	assert.NoError(t, err)
}

func TestExpression_IntValue(t *testing.T) {
	expr := &Expression{}

	// Test not evaluated
	_, err := expr.IntValue()
	assert.ErrorIs(t, err, errExpressionNotEvaluated)

	// Test wrong type
	expr.value = "not an int"
	expr.evaluated = true
	_, err = expr.IntValue()
	assert.Error(t, err)
	assert.ErrorContains(t, err, "unexpected expression value type")

	// Test correct type
	expr.value = int64(42)
	val, err := expr.IntValue()
	assert.NoError(t, err)
	assert.Equal(t, int64(42), val)
}

func runEvaluation(t *testing.T, lex *lexer.Lexer) (any, error) {
	t.Helper()

	sc := scope.New(nil)
	var e Expression

	for {
		tok, err := lex.NextToken()
		assert.NoError(t, err)
		if tok.Type == token.Illegal {
			t.Fail()
		}
		if tok.Type == token.EOF {
			break
		}
		if tok.Type.IsTerminator() {
			continue
		}
		e.nodes = append(e.nodes, tok)
	}

	return e.Evaluate(sc, 1)
}

func TestExpression_ComparisonAsOperand(t *testing.T) {
	tests := []struct {
		input    string
		expected any
	}{
		{input: "(1<2)+1", expected: int64(2)},
		{input: "(1<2)*(2<1)", expected: int64(0)},
		{input: "1<2,2<1", expected: []byte{1, 0}},
	}

	for _, tt := range tests {
		lex := lexer.New(lexer.Config{CommentPrefixes: []string{";"}}, strings.NewReader(tt.input))
		value, err := runEvaluation(t, lex)
		assert.NoError(t, err, tt.input)
		assert.Equal(t, tt.expected, value, tt.input)
	}
}

func TestExpression_SymbolWithProgramCounterKeepsFollowingTokens(t *testing.T) {
	number := func(value string) token.Token {
		return token.Token{
			Type:  token.Number,
			Value: value,
		}
	}
	plus := token.Token{Type: token.Plus}

	sc := scope.New(nil)
	sym, err := scope.NewSymbol(sc, "LEN", scope.EquType)
	assert.NoError(t, err)
	sym.SetExpression(New(number(ProgramCounterReference), token.Token{Type: token.Minus}, number("10")))

	length := token.Token{
		Type:  token.Identifier,
		Value: "LEN",
	}
	e := New(length, plus, number("1"), plus, number("2"), plus, number("3"))

	// The second evaluation makes sure that the first one did not change the tokens.
	for range 2 {
		value, err := e.EvaluateAtProgramCounter(sc, 1, 100)
		assert.NoError(t, err)
		assert.Equal(t, int64(96), value)
	}
}

func TestExpression_EvaluateRejectsInlinedProgramCounter(t *testing.T) {
	sc := scope.New(nil)
	sym, err := scope.NewSymbol(sc, "HERE", scope.EquType)
	assert.NoError(t, err)
	sym.SetExpression(New(token.Token{
		Type:  token.Number,
		Value: ProgramCounterReference,
	}))

	e := New(token.Token{
		Type:  token.Identifier,
		Value: "HERE",
	})
	_, err = e.Evaluate(sc, 2)
	assert.ErrorIs(t, err, ErrEvaluateAtAddressAssign)

	value, err := e.EvaluateAtProgramCounter(sc, 2, 0x8001)
	assert.NoError(t, err)
	assert.Equal(t, int64(0x8001), value)
}

func TestExpression_InlinedSymbolThatUsesItself(t *testing.T) {
	identifier := func(name string) token.Token {
		return token.Token{
			Type:  token.Identifier,
			Value: name,
		}
	}
	plus := token.Token{Type: token.Plus}
	programCounter := token.Token{
		Type:  token.Number,
		Value: ProgramCounterReference,
	}

	sc := scope.New(nil)
	a, err := scope.NewSymbol(sc, "A", scope.EquType)
	assert.NoError(t, err)
	a.SetExpression(New(identifier("A"), plus, programCounter))

	_, err = New(identifier("A")).EvaluateAtProgramCounter(sc, 1, 0x8000)
	assert.ErrorIs(t, err, errCircularDependency)

	// A symbol that is used two times in one expression is not circular.
	y, err := scope.NewSymbol(sc, "Y", scope.EquType)
	assert.NoError(t, err)
	y.SetExpression(New(programCounter))
	x, err := scope.NewSymbol(sc, "X", scope.EquType)
	assert.NoError(t, err)
	x.SetExpression(New(identifier("Y"), plus, identifier("Y")))

	value, err := New(identifier("X"), plus, identifier("X")).EvaluateAtProgramCounter(sc, 1, 2)
	assert.NoError(t, err)
	assert.Equal(t, int64(8), value)
}

func TestStringLiteralBytes(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{input: `"abc"`, expected: "abc"},
		{input: `""`, expected: ""},
		{input: `"'a'"`, expected: "'a'"},
		{input: `'"'`, expected: `"`},
		{input: `"a\"b"`, expected: `a"b`},
		{input: `"a\\"`, expected: `a\`},
		{input: `"c:\dir"`, expected: `c:\dir`},
	}

	for _, tt := range tests {
		assert.Equal(t, []byte(tt.expected), StringLiteralBytes(tt.input), tt.input)
	}
}
