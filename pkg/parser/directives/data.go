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
	"dcd":   4,
	"dcl":   3,
	"dcw":   2,
	"dd":    4,
	"dl":    3,
	"dsb":   1,
	"dsd":   4,
	"dsl":   3,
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
	width, ok := dataByteWidth[typName]
	if !ok {
		return nil, fmt.Errorf("data width for type '%s' not found", typ.Value)
	}

	data := ast.NewData(ast.DataType, width)

	tokens, err := readDataTokens(p, false)
	if err != nil {
		return nil, fmt.Errorf("reading data tokens: %w", err)
	}
	// Data nodes carry one reference type, so address-byte lists are recognized
	// only when every element uses the same x816 extraction operator.
	if values, referenceType, ok := addressByteDataTokens(tokens); ok {
		data.Type = ast.AddressType
		data.Width = 1
		data.ReferenceType = referenceType
		data.Values = expression.New(values...)

		return data, nil
	}
	// Restrict full-address inference to the architecture's address width so
	// byte and long integer directives keep ordinary data semantics.
	if width == p.AddressWidth()/8 && addressDataTokens(tokens) {
		data.Type = ast.AddressType
		data.ReferenceType = ast.FullAddress
	}

	data.Values = expression.New(tokens...)

	return data, nil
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

// groupTokens returns the tokens in parentheses, thus an expression such as
// 4*2 keeps its value next to other operators.
func groupTokens(tokens []token.Token) []token.Token {
	group := make([]token.Token, 0, len(tokens)+2)
	group = append(group, token.Token{Type: token.LeftParentheses})
	group = append(group, tokens...)

	return append(group, token.Token{Type: token.RightParentheses})
}

func addressByteDataTokens(tokens []token.Token) ([]token.Token, ast.ReferenceType, bool) {
	tokens = dataValueTokens(tokens)
	if len(tokens) == 0 || len(tokens)%2 != 0 {
		return nil, ast.InvalidReferenceType, false
	}

	var referenceType ast.ReferenceType
	values := make([]token.Token, 0, len(tokens)/2)
	for i := 0; i < len(tokens); i += 2 {
		var currentType ast.ReferenceType
		switch tokens[i].Type {
		case token.Lt:
			currentType = ast.LowAddressByte
		case token.Gt:
			currentType = ast.HighAddressByte
		case token.Caret:
			currentType = ast.BankAddressByte
		default:
			return nil, ast.InvalidReferenceType, false
		}

		value := tokens[i+1]
		if !isAddressValueToken(value) {
			return nil, ast.InvalidReferenceType, false
		}
		if referenceType != ast.InvalidReferenceType && referenceType != currentType {
			return nil, ast.InvalidReferenceType, false
		}

		referenceType = currentType
		values = append(values, value)
	}

	return values, referenceType, true
}

func addressDataTokens(tokens []token.Token) bool {
	values := dataValueTokens(tokens)
	if len(values) == 0 {
		return false
	}
	for _, tok := range values {
		if !isAddressValueToken(tok) {
			return false
		}
	}

	return true
}

func isAddressValueToken(tok token.Token) bool {
	if tok.Type == token.Number {
		return true
	}
	if tok.Type != token.Identifier || tok.Value == "" {
		return false
	}
	return tok.Value[0] != '"' && tok.Value[0] != '\''
}

func dataValueTokens(tokens []token.Token) []token.Token {
	values := make([]token.Token, 0, len(tokens))
	for _, tok := range tokens {
		if tok.Type != token.Comma {
			values = append(values, tok)
		}
	}

	return values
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

	tokens, err := readDataTokens(p, true)
	if err != nil {
		return ast.Data{}, fmt.Errorf("reading data size tokens: %w", err)
	}
	data.Size = expression.New(tokens...)

	// fill value is optional, defaults to 0
	if p.NextToken(1).Type.IsTerminator() {
		p.AdvanceReadPosition(1)
		return data, nil
	}

	tokens, err = readDataTokens(p, false)
	if err != nil {
		return ast.Data{}, fmt.Errorf("reading data tokens: %w", err)
	}
	data.Values = expression.New(tokens...)

	return data, nil
}

// readDataTokens reads size or data tokens of a data directive.
// For size tokens a comma indicates the end of the tokens,
// for data values it acts as a separator.
func readDataTokens(p arch.Parser, returnOnComma bool) ([]token.Token, error) {
	var tokens []token.Token

	// read all tokens until the terminator
	for {
		p.AdvanceReadPosition(1)
		tok := p.NextToken(0)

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
