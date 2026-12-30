package expression

import (
	"strings"

	"github.com/retroenv/retroasm/pkg/lexer/token"
)

const (
	keywordOperatorShiftLeft  = "SHL"
	keywordOperatorShiftRight = "SHR"
	keywordOperatorAnd        = "AND"
	keywordOperatorOr         = "OR"
	keywordOperatorXor        = "XOR"
)

// keywordOperators maps assembly keyword operator names to token types.
// These allow expressions to use keyword-style operators (e.g., SHL, AND)
// in addition to symbolic operators.
var keywordOperators = map[string]token.Type{
	keywordOperatorShiftLeft:  token.ShiftLeft,
	keywordOperatorShiftRight: token.ShiftRight,
	keywordOperatorAnd:        token.Ampersand,
	keywordOperatorOr:         token.Pipe,
	keywordOperatorXor:        token.BitwiseXor,
}

// IsKeywordOperator returns whether the identifier is a keyword operator,
// such as AND or SHL. The case of the letters is not important.
func IsKeywordOperator(value string) bool {
	_, ok := keywordOperators[strings.ToUpper(value)]
	return ok
}

// IsSymbolToken returns whether the token is a symbol reference. A string, a
// character, and a keyword operator are identifier tokens but not symbols.
func IsSymbolToken(tok token.Token) bool {
	return tok.Type == token.Identifier && !isQuoted(tok.Value) && !IsKeywordOperator(tok.Value)
}

// resolveKeywordOperator converts keyword operator identifiers (SHL, SHR, AND, OR, XOR)
// to their corresponding operator token types for expression evaluation.
func resolveKeywordOperator(tok token.Token) token.Token {
	if tok.Type != token.Identifier {
		return tok
	}
	if opType, ok := keywordOperators[strings.ToUpper(tok.Value)]; ok {
		tok.Type = opType
	}

	return tok
}
