package assembler

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/retroenv/retroasm/pkg/arch"
	"github.com/retroenv/retroasm/pkg/expression"
	"github.com/retroenv/retroasm/pkg/lexer/token"
	"github.com/retroenv/retroasm/pkg/number"
	"github.com/retroenv/retroasm/pkg/parser/ast"
	"github.com/retroenv/retroasm/pkg/scope"
)

var (
	errExpressionCantReferenceProgramCounter = errors.New("expression can not reference program counter")
	errConditionOutsideIfContext             = errors.New("directive used outside of if context")
	errMissingEndif                          = errors.New("missing endif")
	errMultipleElseFound                     = errors.New("multiple else found")
	errReptCountNegative                     = errors.New("rept count can not be negative")
)

type expressionEvaluation[T any] struct {
	arch      arch.Architecture[T]
	byteOrder binary.ByteOrder

	currentContext *conditionalContext
	currentScope   *scope.Scope // current scope, can be a function scope with file scope as parent

	fillValues *expression.Expression
}

// evaluateExpressionsStep parses the AST nodes and evaluates aliases to their values.
func evaluateExpressionsStep[T any](_ context.Context, asm *Assembler[T]) error {
	expEval := expressionEvaluation[T]{
		arch:         asm.cfg.Arch,
		byteOrder:    asm.byteOrder,
		currentScope: asm.fileScope,
		currentContext: &conditionalContext{
			processNodes: true,
			parent:       nil,
		},
	}

	for segNr, seg := range asm.segmentsOrder {
		nodes := make([]ast.Node, 0, len(seg.nodes))

		// nolint:intrange // seg.nodes gets modified in the loop
		for nodeNr := 0; nodeNr < len(seg.nodes); nodeNr++ {
			node := seg.nodes[nodeNr]
			removeNode, err := evaluateNode[T](&expEval, seg, nodeNr, node)
			if err != nil {
				return fmt.Errorf("evaluating node %d in segment %d: %w", nodeNr, segNr, err)
			}
			if !removeNode {
				nodes = append(nodes, node)
			}
		}

		seg.nodes = nodes
	}

	if expEval.currentContext.parent != nil {
		return errMissingEndif
	}
	return nil
}

// evaluateNode evaluates a node and returns whether the node should be removed.
// This is useful for conditional nodes with an expression that does not match and
// that wraps other nodes.
//
//nolint:cyclop,funlen // type switch with one case per AST node type
func evaluateNode[T any](expEval *expressionEvaluation[T], seg *segment, currentNodeIndex int, node any) (bool, error) {
	// always handle conditional nodes
	switch n := node.(type) {
	case ast.If:
		return true, parseIfCondition(expEval, n)

	case ast.Ifdef:
		parseIfdefCondition(expEval, n)
		return true, nil

	case ast.Ifndef:
		parseIfndefCondition(expEval, n)
		return true, nil

	case ast.Else:
		return true, processElseCondition(expEval)
	case ast.ElseIf:
		return true, parseElseIfCondition(expEval, n)
	case ast.Endif:
		return true, processEndifCondition(expEval)

	case ast.Error:
		if expEval.currentContext.processNodes {
			return true, errors.New(n.Message)
		}
	}

	// skip processing nodes in case the if context condition is not met
	if !expEval.currentContext.processNodes {
		return true, nil
	}

	switch n := node.(type) {
	case ast.Base:
		_, err := n.Address.Evaluate(expEval.currentScope, expEval.arch.AddressWidth())
		if err != nil {
			return false, fmt.Errorf("evaluating base expression: %w", err)
		}

	case ast.Configuration:
		if err := parseConfigExpression(expEval, n); err != nil {
			return false, err
		}

		if n.Item == ast.ConfigFillValue {
			expEval.fillValues = n.Expression
		}

	case ast.Enum:
		_, err := n.Address.Evaluate(expEval.currentScope, expEval.arch.AddressWidth())
		if err != nil {
			return false, fmt.Errorf("evaluating enum expression: %w", err)
		}

	case ast.Rept:
		if err := parseRept(expEval, n, seg, currentNodeIndex); err != nil {
			return false, err
		}
		return true, nil

	case ast.Endr:
		return true, nil

	case *data:
		return false, parseDataExpression(expEval, n)

	case *symbol:
		return false, parseSymbolExpression(expEval, n)
	}

	return false, nil
}

func parseDataExpression[T any](expEval *expressionEvaluation[T], dat *data) error {
	if !dat.size.IsEvaluatedAtAddressAssign() {
		_, err := dat.size.Evaluate(expEval.currentScope, dat.width)
		if err != nil {
			return fmt.Errorf("evaluating data size expression: %w", err)
		}
	}

	// A storage directive without values uses the active fill configuration.
	if dat.fill && len(dat.expressions) == 0 && len(dat.values) == 0 && expEval.fillValues != nil {
		dat.expressions = []*expression.Expression{expEval.fillValues}
	}

	values := make([]any, 0, len(dat.expressions))
	for index, item := range dat.expressions {
		if item == nil {
			return fmt.Errorf("data expression item %d is nil", index)
		}
		// An item that uses the program counter gets its value after the address assignment.
		if item.IsEvaluatedAtAddressAssign() {
			deferDataExpressions(dat)
			return nil
		}

		value, err := item.Evaluate(expEval.currentScope, dat.width)
		if errors.Is(err, scope.ErrForwardReference) || errors.Is(err, expression.ErrEvaluateAtAddressAssign) {
			deferDataExpressions(dat)
			return nil
		}
		if err != nil {
			return fmt.Errorf("evaluating data expression item %d: %w", index, err)
		}
		values = append(values, value)
	}

	for index, value := range values {
		if err := appendDataExpressionValue(dat, value, expEval.byteOrder); err != nil {
			return fmt.Errorf("appending data expression item %d: %w", index, err)
		}
	}

	return nil
}

// deferDataExpressions reserves the size of the data items. The opcode
// generation step evaluates the items after the address assignment.
func deferDataExpressions(dat *data) {
	dat.deferred = true
	dat.deferredSize = 0
	for _, deferred := range dat.expressions {
		dat.deferredSize += dataExpressionSize(deferred.Tokens(), dat.width)
	}

	dat.values = nil
}

func appendDataExpressionValue(dat *data, value any, order binary.ByteOrder) error {
	switch v := value.(type) {
	case int64:
		b, err := number.WriteToBytesWithOrder(uint64(v), dat.width, order)
		if err != nil {
			return fmt.Errorf("writing number as bytes: %w", err)
		}

		dat.values = append(dat.values, b)

		return nil

	case []byte:
		dat.values = append(dat.values, v)
		return nil

	default:
		return fmt.Errorf("unsupported expression value type %T", value)
	}
}

// dataExpressionSize returns the byte count that the data items of the tokens
// use. A string item uses one byte for each character, all other items use
// width bytes.
func dataExpressionSize(tokens []token.Token, width int) int {
	// Operators combine operands without emitting additional data, while commas
	// separate results. Unary address-byte operators leave the result count intact.
	size := 0
	values := 0
	stringLength := -1
	operandExpected := true
	for _, tok := range tokens {
		switch {
		case tok.Type == token.Identifier || tok.Type == token.Number:
			if isStringLiteral(tok.Value) {
				stringLength = max(stringLength, len(expression.StringLiteralBytes(tok.Value)))
			}

			values++
			operandExpected = false

		case tok.Type.IsOperator() || tok.Type == token.Assign: // a single = compares
			unary := operandExpected && (tok.Type == token.Lt || tok.Type == token.Gt || tok.Type == token.Caret)
			if !unary {
				values--
			}

			operandExpected = true

		case tok.Type == token.LeftParentheses:
			operandExpected = true
		case tok.Type == token.RightParentheses:
			operandExpected = false

		case tok.Type == token.Comma:
			size += dataItemSize(values, stringLength, width)
			values = 0
			stringLength = -1
			operandExpected = true
		}
	}

	return size + dataItemSize(values, stringLength, width)
}

// dataItemSize returns the byte count of one data item. stringLength is
// negative if the item has no string.
func dataItemSize(values, stringLength, width int) int {
	if stringLength >= 0 {
		return stringLength
	}
	return values * width
}

func isStringLiteral(value string) bool {
	return value != "" && (value[0] == '"' || value[0] == '\'')
}

func parseSymbolExpression[T any](expEval *expressionEvaluation[T], sym *symbol) error {
	exp := sym.Expression()
	if exp == nil || exp.IsEvaluatedAtAddressAssign() {
		return nil
	}

	// only process constant expressions that result in a value
	if exp.IsEvaluatedOnce() {
		_, err := exp.Evaluate(expEval.currentScope, 1)
		if errors.Is(err, scope.ErrForwardReference) {
			// Aliases may depend on labels assigned in a later pass; retaining the
			// unevaluated expression lets scope lookup resolve them afterward.
			return nil
		}
		if err != nil {
			return fmt.Errorf("evaluating symbol expression: %w", err)
		}
	}

	if sym.Type() == scope.AliasType {
		if err := expEval.currentScope.AddSymbol(sym.Symbol); err != nil {
			return fmt.Errorf("setting symbol in scope: %w", err)
		}
	}

	return nil
}

func parseConfigExpression[T any](expEval *expressionEvaluation[T], cfg ast.Configuration) error {
	exp := cfg.Expression
	if exp == nil {
		return nil
	}

	if exp.IsEvaluatedAtAddressAssign() {
		return errExpressionCantReferenceProgramCounter
	}

	// only process constant expressions that result in a value
	if exp.IsEvaluatedOnce() {
		_, err := exp.Evaluate(expEval.currentScope, 1)
		if err != nil {
			return fmt.Errorf("evaluating config expression: %w", err)
		}
	}

	return nil
}

func parseIfCondition[T any](expEval *expressionEvaluation[T], cond ast.If) error {
	conditionMet, err := evaluateCondition(expEval, cond.Condition)
	if err != nil {
		return err
	}

	ctx := &conditionalContext{
		processNodes: conditionMet,
		parent:       expEval.currentContext,
	}
	expEval.currentContext = ctx

	return nil
}

// evaluateCondition evaluates the condition of an if or else if directive.
// A number that is not zero is a met condition.
func evaluateCondition[T any](expEval *expressionEvaluation[T], condition *expression.Expression) (bool, error) {
	if condition.IsEvaluatedAtAddressAssign() {
		return false, errExpressionCantReferenceProgramCounter
	}

	value, err := condition.Evaluate(expEval.currentScope, expEval.arch.AddressWidth())
	if err != nil {
		return false, fmt.Errorf("evaluating if condition: %w", err)
	}

	v, ok := value.(int64)
	if !ok {
		return false, fmt.Errorf("unsupported expression value type %T", value)
	}

	return v != 0, nil
}

func parseIfdefCondition[T any](expEval *expressionEvaluation[T], cond ast.Ifdef) {
	parseSymbolExistsCondition(expEval, cond.Identifier, true)
}

func parseIfndefCondition[T any](expEval *expressionEvaluation[T], cond ast.Ifndef) {
	parseSymbolExistsCondition(expEval, cond.Identifier, false)
}

// parseSymbolExistsCondition handles both ifdef and ifndef by checking symbol
// existence and comparing against the expected result.
func parseSymbolExistsCondition[T any](expEval *expressionEvaluation[T], identifier string, expectDefined bool) {
	_, err := expEval.currentScope.GetSymbol(identifier)
	defined := err == nil

	ctx := &conditionalContext{
		processNodes: defined == expectDefined,
		parent:       expEval.currentContext,
	}
	expEval.currentContext = ctx
}

func parseElseIfCondition[T any](expEval *expressionEvaluation[T], cond ast.ElseIf) error {
	if expEval.currentContext.parent == nil {
		return errConditionOutsideIfContext
	}

	conditionMet, err := evaluateCondition(expEval, cond.Condition)
	if err != nil {
		return err
	}

	expEval.currentContext.processNodes = conditionMet

	return nil
}

func parseRept[T any](expEval *expressionEvaluation[T], rept ast.Rept, seg *segment, currentNodeIndex int) error {
	if rept.Count.IsEvaluatedAtAddressAssign() {
		return errExpressionCantReferenceProgramCounter
	}

	_, err := rept.Count.Evaluate(expEval.currentScope, expEval.arch.AddressWidth())
	if err != nil {
		return fmt.Errorf("evaluating if condition at program counter: %w", err)
	}

	count, err := rept.Count.IntValue()
	if err != nil {
		return fmt.Errorf("getting rept count: %w", err)
	}
	if count < 0 {
		return errReptCountNegative
	}

	var nodes []ast.Node
	var reptEnded bool

	for i := currentNodeIndex + 1; i < len(seg.nodes); i++ {
		node := seg.nodes[i]
		if _, ok := node.(ast.Endr); !ok {
			nodes = append(nodes, node)
		} else {
			reptEnded = true
			break
		}
	}

	if !reptEnded {
		return errors.New("rept without endr found")
	}

	unrollReptNodes(nodes, seg, currentNodeIndex, count)

	return nil
}

func unrollReptNodes(nodes []ast.Node, seg *segment, currentNodeIndex int, count int64) {
	nodesToInsert := make([]ast.Node, 0, len(nodes)*int(count))

	if count > 0 {
		// insert the nodes count-1 times, as the first insertion are the existing nodes
		count--
		for range count {
			for _, node := range nodes {
				nodesToInsert = append(nodesToInsert, node.Copy())
			}
		}

		// copy nodes up to endr
		nodes = seg.nodes[:currentNodeIndex+len(nodesToInsert)-1]
		// append now node copies
		nodes = append(nodes, nodesToInsert...)
		// append nodes after endr
		nodes = append(nodes, seg.nodes[currentNodeIndex+len(nodesToInsert):]...)
	} else {
		reptNodeCount := len(nodes)
		// copy nodes up to rept
		nodes = seg.nodes[:currentNodeIndex+1]
		// append nodes after endr
		nodes = append(nodes, seg.nodes[currentNodeIndex+reptNodeCount+2:]...)
	}

	seg.nodes = nodes
}
