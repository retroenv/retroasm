package ast

import (
	"errors"
	"fmt"

	"github.com/retroenv/retroasm/pkg/expression"
	"github.com/retroenv/retroasm/pkg/lexer/token"
)

// InstructionArgumentSymbolRewriter rewrites symbols in an independent typed argument.
// Implementations must retain the instruction form and all non-symbol operand data.
type InstructionArgumentSymbolRewriter interface {
	RewriteInstructionSymbols(rename func(string) string) (any, error)
}

// RewriteNodeSymbols returns an independent node with renamed flat symbols.
// The callback receives each symbol definition and reference, without numeric tokens.
// Unexpanded scopes, macros, and opaque arguments without a rewrite contract are rejected.
func RewriteNodeSymbols(node Node, rename func(string) string) (Node, error) {
	if node == nil {
		return node, nil // An absent operand has no symbols.
	}
	if rename == nil {
		return nil, errors.New("symbol rewrite callback is nil")
	}
	return rewriteCopiedNodeSymbols(node.Copy(), rename)
}

// rewriteCopiedNodeSymbols changes the symbols of a node that the caller owns.
func rewriteCopiedNodeSymbols(node Node, rename func(string) string) (Node, error) {
	var err error

	switch value := node.(type) {
	case Label:
		value.Name = rename(value.Name)
		return value, nil

	case Identifier:
		value.Name = rename(value.Name)
		renameTokenSymbols(value.Arguments, rename)
		return value, nil

	case Function:
		value.Name = rename(value.Name)
		return value, nil

	case Variable:
		value.Name = rename(value.Name)
		return value, nil

	case Alias:
		value.Name = rename(value.Name)
		renameExpressionSymbols(value.Expression, rename)
		return value, nil

	case Instruction:
		value.Argument, err = rewriteCopiedNodeSymbols(value.Argument, rename)
		return value, err

	case InstructionArguments:
		for index, argument := range value.Values {
			value.Values[index], err = rewriteCopiedNodeSymbols(argument, rename)
			if err != nil {
				return nil, err
			}
		}

		return value, nil

	case InstructionArgument:
		return rewriteTypedArgumentSymbols(value, rename)

	case RegisterValue:
		value.Value, err = rewriteCopiedNodeSymbols(value.Value, rename)
		return value, err

	case RegisterRegisterValue:
		value.Value, err = rewriteCopiedNodeSymbols(value.Value, rename)
		return value, err

	default:
		return rewriteDirectiveSymbols(node, rename)
	}
}

func rewriteDirectiveSymbols(node Node, rename func(string) string) (Node, error) {
	switch value := node.(type) {
	case Expression:
		renameExpressionSymbols(value.Value, rename)
		return value, nil

	case Data:
		renameExpressionSymbols(value.Size, rename)
		for _, item := range value.Values {
			renameExpressionSymbols(item, rename)
		}

		return value, nil

	case Base:
		renameExpressionSymbols(value.Address, rename)
		return value, nil

	case Enum:
		renameExpressionSymbols(value.Address, rename)
		return value, nil

	case Configuration:
		renameExpressionSymbols(value.Expression, rename)
		return value, nil

	case If:
		renameExpressionSymbols(value.Condition, rename)
		return value, nil

	case ElseIf:
		renameExpressionSymbols(value.Condition, rename)
		return value, nil

	case Ifdef:
		value.Identifier = rename(value.Identifier)
		return value, nil

	case Ifndef:
		value.Identifier = rename(value.Identifier)
		return value, nil

	case Rept:
		renameExpressionSymbols(value.Count, rename)
		return value, nil

	case nil, Number, Operator, *Comment, Segment, Bank, OffsetCounter, FunctionEnd, EnumEnd, Else, Endif, Endr,
		Error, Include:
		return node, nil
	default:
		return nil, fmt.Errorf("node %T has no flat symbol rewrite contract", node)
	}
}

func renameExpressionSymbols(value *expression.Expression, rename func(string) string) {
	if value != nil {
		renameTokenSymbols(value.Tokens(), rename)
	}
}

func renameTokenSymbols(tokens []token.Token, rename func(string) string) {
	for index, item := range tokens {
		if expression.IsSymbolToken(item) {
			tokens[index].Value = rename(item.Value)
		}
	}
}

func rewriteTypedArgumentSymbols(value InstructionArgument, rename func(string) string) (Node, error) {
	rewriter, ok := value.Value.(InstructionArgumentSymbolRewriter)
	if !ok {
		return nil, fmt.Errorf("typed argument %T has no symbol rewrite contract", value.Value)
	}
	rewritten, err := rewriter.RewriteInstructionSymbols(rename)
	if err != nil {
		return nil, fmt.Errorf("rewriting typed argument: %w", err)
	}
	value.Value = rewritten

	return value, nil
}
