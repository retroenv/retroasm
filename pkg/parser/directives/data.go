package directives

import (
	"fmt"
	"strings"

	"github.com/retroenv/retroasm/pkg/arch"
	"github.com/retroenv/retroasm/pkg/expression"
	"github.com/retroenv/retroasm/pkg/lexer/token"
	"github.com/retroenv/retroasm/pkg/parser/ast"
)

// Widths include compatibility-specific spellings. The active handler map
// decides their meaning; for example, x816 overrides asm6's low-byte .dl.
var dataByteWidth = map[string]int{
	"align": 1,
	"byt":   1,
	"byte":  1,
	"db":    1,
	"dcb":   1,
	"dcl":   3, // x816 long (3-byte)
	"dcw":   2,
	"dcd":   4, // x816 double-word (4-byte)
	"dd":    4, // x816 double-word alias
	"dl":    3, // x816 long alias
	"ds":    1, // NESASM
	"dsb":   1,
	"dsd":   4, // x816 double-word storage
	"dsl":   3, // x816 long storage
	"dsw":   2,
	"dw":    2,
	"pad":   1, // padding
	"word":  2,
}

// Data parses a data definition directive (.byte, .word, .db, .dw).
func Data(p arch.Parser) (ast.Node, error) {
	if p.NextToken(2).Type.IsTerminator() {
		return nil, errMissingParameter
	}

	p.AdvanceReadPosition(1)
	typ := p.NextToken(0)
	typName := strings.ToLower(typ.Value)
	if typName == "dcb" && p.NextToken(1).Type == token.Dot {
		return readMotorolaData(p, true)
	}
	width, ok := dataByteWidth[typName]
	if !ok {
		return nil, fmt.Errorf("data width for type '%s' not found", typ.Value)
	}

	values, err := readDataValueExpressions(p)
	if err != nil {
		return nil, fmt.Errorf("reading data values: %w", err)
	}
	return constantData(p, width, values), nil
}

// DataStorage parses a storage reservation directive (.dsb, .dsw).
func DataStorage(p arch.Parser) (ast.Node, error) {
	return readDataStorageTokens(p)
}

// Padding parses a .pad directive for padding to a target address.
func Padding(p arch.Parser) (ast.Node, error) {
	data, err := readDataStorageTokens(p)
	if err != nil {
		return nil, err
	}

	return addSizeProgramCounterReference(data)
}

// Align parses a .align directive for address alignment.
func Align(p arch.Parser) (ast.Node, error) {
	data, err := readDataStorageTokens(p)
	if err != nil {
		return nil, err
	}

	// Build expression: (size - $ % size) % size
	//
	// The outer % size handles the already-aligned case: when $ is already a
	// multiple of size, (size - 0) % size = 0, so no fill bytes are emitted.
	// Without the outer modulo, the plain formula size - $ % size would
	// incorrectly emit 'size' bytes of fill instead of zero.
	programCounter := token.Token{
		Type:  token.Number,
		Value: expression.ProgramCounterReference,
	}
	percent := token.Token{Type: token.Percent}
	minus := token.Token{Type: token.Minus}
	leftParen := token.Token{Type: token.LeftParentheses}
	rightParen := token.Token{Type: token.RightParentheses}
	size := groupTokens(data.Size.Tokens())

	data.Size = expression.New(leftParen)
	data.Size.AddTokens(size...)
	data.Size.AddTokens(minus, programCounter, percent)
	data.Size.AddTokens(size...)
	data.Size.AddTokens(rightParen, percent)
	data.Size.AddTokens(size...)

	return data, nil
}

// ReadExpressionTokens reads one expression from a directive.
// A comma ends the expression when returnOnComma is true.
func ReadExpressionTokens(p arch.Parser, returnOnComma bool) ([]token.Token, error) {
	var tokens []token.Token

	// read all tokens until the terminator
	for {
		p.AdvanceReadPosition(1)
		tok, err := dataExpressionToken(p, tokens)
		if err != nil {
			return nil, err
		}

		switch {
		case tok.Type == token.Number,
			tok.Type == token.Identifier,
			tok.Type == token.LeftParentheses,
			tok.Type == token.RightParentheses,
			tok.Type.IsOperator():
			if tok.Type == token.Identifier {
				tok.Value = p.ScopeLocalLabel(tok.Value)
			}

			tokens = append(tokens, tok)

		case tok.Type == token.Comma:
			if returnOnComma {
				return tokens, nil
			}
			// Preserve list boundaries for expression evaluation; reference
			// discovery ignores these separators later.
			tokens = append(tokens, tok)

		case tok.Type == token.Assign:
			if len(tokens) == 0 {
				tokens = append(tokens, tok)
				break
			}

			// check if the previous token is any of < > or =
			// to update the previous token type
			lastPos := len(tokens) - 1
			previous := tokens[lastPos]
			switch previous.Type {
			case token.Lt:
				tokens[lastPos].Type = token.LtE
			case token.Gt:
				tokens[lastPos].Type = token.GtE
			case token.Assign:
				tokens[lastPos].Type = token.Equals
			default:
				tokens = append(tokens, tok)
			}

		default:
			return nil, fmt.Errorf("unexpected token type found: '%s'", tok.Type.String())
		}

		tok = p.NextToken(1)
		if tok.Type.IsTerminator() {
			return tokens, nil
		}
	}
}

// groupTokens returns the tokens in parentheses, thus an expression such as
// 4*2 keeps its value next to other operators.
func groupTokens(tokens []token.Token) []token.Token {
	group := make([]token.Token, 0, len(tokens)+2)
	group = append(group, token.Token{Type: token.LeftParentheses})
	group = append(group, tokens...)

	return append(group, token.Token{Type: token.RightParentheses})
}

// readSingleValue reads the only expression of a directive.
func readSingleValue(p arch.Parser) ([]token.Token, error) {
	tokens, err := ReadExpressionTokens(p, true)
	if err != nil {
		return nil, err
	}
	if p.NextToken(0).Type == token.Comma {
		return nil, errSingleValue
	}
	return tokens, nil
}

func constantData(p arch.Parser, width int, values []*expression.Expression) ast.Data {
	data := ast.NewData(ast.DataType, width)
	if addresses, referenceType, matched := addressByteDataExpressions(values); matched {
		data.Type = ast.AddressType
		data.Width = 1
		data.ReferenceType = referenceType
		data.Values = addresses

		return data
	}
	if width == arch.AddressBytes(p.AddressWidth()) && addressDataExpressions(values) {
		data.Type = ast.AddressType
		data.ReferenceType = ast.FullAddress
	}

	data.Values = values

	return data
}

func addressByteDataExpressions(values []*expression.Expression) ([]*expression.Expression, ast.ReferenceType, bool) {
	var referenceType ast.ReferenceType
	addresses := make([]*expression.Expression, 0, len(values))
	for _, item := range values {
		tokens := item.Tokens()
		if len(tokens) != 2 {
			return nil, ast.InvalidReferenceType, false
		}
		var currentType ast.ReferenceType
		switch tokens[0].Type {
		case token.Lt:
			currentType = ast.LowAddressByte
		case token.Gt:
			currentType = ast.HighAddressByte
		case token.Caret:
			currentType = ast.BankAddressByte
		default:
			return nil, ast.InvalidReferenceType, false
		}

		value := tokens[1]
		if !isAddressValueToken(value) {
			return nil, ast.InvalidReferenceType, false
		}
		if referenceType != ast.InvalidReferenceType && referenceType != currentType {
			return nil, ast.InvalidReferenceType, false
		}

		referenceType = currentType
		addresses = append(addresses, expression.New(value))
	}

	return addresses, referenceType, true
}

func addressDataExpressions(values []*expression.Expression) bool {
	for _, item := range values {
		tokens := item.Tokens()
		if len(tokens) != 1 || !isAddressValueToken(tokens[0]) {
			return false
		}
	}

	return true
}

func isAddressValueToken(tok token.Token) bool {
	if tok.Type == token.Number {
		// The program counter is not a symbol reference. It is an expression
		// that gets its value during the address assignment.
		return tok.Value != expression.ProgramCounterReference
	}
	if tok.Type != token.Identifier || tok.Value == "" {
		return false
	}
	return tok.Value[0] != '"' && tok.Value[0] != '\''
}

func addSizeProgramCounterReference(data ast.Data) (ast.Node, error) {
	minus := token.Token{
		Type: token.Minus,
	}
	programCounter := token.Token{
		Type:  token.Number,
		Value: expression.ProgramCounterReference,
	}
	data.Size = expression.New(groupTokens(data.Size.Tokens())...)
	data.Size.AddTokens(minus, programCounter)

	return data, nil
}

func readDataStorageTokens(p arch.Parser) (ast.Data, error) {
	if p.NextToken(2).Type.IsTerminator() {
		return ast.Data{}, errMissingParameter
	}

	p.AdvanceReadPosition(1)
	typ := p.NextToken(0)
	typName := strings.ToLower(typ.Value)
	width, ok := dataByteWidth[typName]
	if !ok {
		return ast.Data{}, fmt.Errorf("data width for type '%s' not found", typ.Value)
	}

	data := ast.NewData(ast.DataType, width)
	data.Fill = true

	tokens, err := ReadExpressionTokens(p, true)
	if err != nil {
		return ast.Data{}, fmt.Errorf("reading data size tokens: %w", err)
	}
	data.Size = expression.New(tokens...)

	// fill value is optional, defaults to 0
	if p.NextToken(1).Type.IsTerminator() {
		p.AdvanceReadPosition(1)
		return data, nil
	}

	values, err := readDataValueExpressions(p)
	if err != nil {
		return ast.Data{}, fmt.Errorf("reading data values: %w", err)
	}
	data.Values = values

	return data, nil
}

func readDataValueExpressions(p arch.Parser) ([]*expression.Expression, error) {
	var values []*expression.Expression

	for {
		tokens, err := ReadExpressionTokens(p, true)
		if err != nil {
			return nil, err
		}
		if len(tokens) == 0 {
			return nil, errMissingParameter
		}
		values = append(values, expression.New(tokens...))

		if p.NextToken(1).Type.IsTerminator() {
			return values, nil
		}
	}
}

func dataExpressionToken(p arch.Parser, preceding []token.Token) (token.Token, error) {
	tok, err := arch.OperandSymbolToken(p, 0)
	if err != nil {
		return token.Token{}, fmt.Errorf("reading data symbol: %w", err)
	}
	if tok.Type != token.Asterisk {
		return tok, nil
	}
	if len(preceding) > 0 {
		previous := preceding[len(preceding)-1].Type
		if previous != token.LeftParentheses && !previous.IsOperator() {
			return tok, nil
		}
	}

	tok.Type = token.Number
	tok.Value = expression.ProgramCounterReference

	return tok, nil
}
