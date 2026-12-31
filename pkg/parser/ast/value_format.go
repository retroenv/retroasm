package ast

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/retroenv/retroasm/pkg/expression"
	"github.com/retroenv/retroasm/pkg/lexer/token"
	"github.com/retroenv/retroasm/pkg/number"
)

var ErrUnsupportedValueFormat = errors.New("unsupported AST value format")

// ValueFormatOptions controls target-neutral scalar and expression spelling.
type ValueFormatOptions struct {
	Decimal          bool
	MinimumHexDigits int
}

// FormatValue returns deterministic assembly spelling for an AST scalar or expression.
func FormatValue(value Node, options ValueFormatOptions) (string, error) {
	if numberValue, ok := NumberValue(value); ok {
		return formatNumberValue(numberValue, options), nil
	}
	if name, ok := symbolName(value); ok {
		return name, nil
	}

	switch typed := value.(type) {
	case Expression:
		return FormatExpression(typed.Value)

	case *Expression:
		if typed != nil {
			return FormatExpression(typed.Value)
		}
	}

	return "", fmt.Errorf("%w: %T", ErrUnsupportedValueFormat, value)
}

// FormatExpression returns deterministic assembly spelling for an expression.
func FormatExpression(value *expression.Expression) (string, error) {
	if value == nil {
		return "", ErrUnsupportedValueFormat
	}

	var builder strings.Builder
	for _, expressionToken := range value.Tokens() {
		if expressionToken.Type == token.Percent {
			// Spaces keep modulo distinct from the assembly binary-number prefix.
			builder.WriteString(" % ")
			continue
		}
		if expressionToken.Type == token.Identifier && expression.IsKeywordOperator(expressionToken.Value) {
			// Spaces keep a keyword operator apart from the names next to it.
			builder.WriteString(" " + expressionToken.Value + " ")
			continue
		}
		tokenValue := expressionToken.Value
		if expressionToken.Type == token.Number && tokenValue != "$" {
			parsed, err := number.Parse(tokenValue)
			if err != nil {
				return "", fmt.Errorf("%w: invalid number %q: %w", ErrUnsupportedValueFormat, tokenValue, err)
			}
			tokenValue = fmt.Sprintf("0x%X", parsed)
		}

		if tokenValue == "" {
			tokenValue = expressionToken.Type.String()
		}

		builder.WriteString(tokenValue)
	}

	if builder.Len() == 0 {
		return "", ErrUnsupportedValueFormat
	}
	return builder.String(), nil
}

func formatNumberValue(value uint64, options ValueFormatOptions) string {
	if options.Decimal {
		return strconv.FormatUint(value, 10)
	}
	if options.MinimumHexDigits > 0 {
		return fmt.Sprintf("0x%0*X", options.MinimumHexDigits, value)
	}
	return fmt.Sprintf("0x%X", value)
}
