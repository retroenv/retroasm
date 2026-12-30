// Package expression implements an expression parser and evaluator for assembly language expressions.
//
// This package provides a complete expression evaluation system using the Shunting Yard algorithm
// for parsing infix expressions into Reverse Polish Notation (RPN) and evaluating them.
//
// Key features:
//   - Mathematical operations: +, -, *, /, %
//   - Bitwise operations: &, |, ^ (XOR), <<, >>
//   - Comparison operations: ==, <, <=, >, >=
//   - Parentheses for grouping and precedence control
//   - Symbol resolution from assembly scopes
//   - Program counter ($) references for address calculations
//   - Mixed data types: int64, []byte, bool
//   - Circular dependency detection
//   - Lazy evaluation with caching support
//
// The expression evaluator supports two evaluation modes:
//   - Immediate evaluation: Expression is evaluated when requested
//   - Deferred evaluation: Expression contains program counter ($) references
//     and must be evaluated during the address assignment phase
//
// Usage:
//
//	// Create expression from tokens
//	expr := expression.New(tokens...)
//
//	// Evaluate with scope context
//	result, err := expr.Evaluate(scope, dataWidth)
//
//	// Evaluate with program counter context
//	result, err := expr.EvaluateAtProgramCounter(scope, dataWidth, pc)
package expression

import (
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/retroenv/retroasm/pkg/lexer/token"
	"github.com/retroenv/retroasm/pkg/number"
	"github.com/retroenv/retroasm/pkg/scope"
)

var (
	errCircularDependency     = errors.New("circular symbol dependency detected")
	errDivisionByZero         = errors.New("division by zero")
	errExpressionNotEvaluated = errors.New("expression is not evaluated")
	errMismatchedParenthesis  = errors.New("mismatched parenthesis found")
)

// ErrEvaluateAtAddressAssign is returned by Evaluate when the expression, or a
// symbol that it uses, refers to the program counter. Use EvaluateAtProgramCounter
// when the address is known.
var ErrEvaluateAtAddressAssign = errors.New("expression can not be referenced due to program counter $ usage")

// ProgramCounterReference references the current program address in an expression.
// This can be used in the size expression of data references to create padding.
var ProgramCounterReference = "$"

// programCounter is the address that replaces the program counter token.
type programCounter struct {
	address uint64
	known   bool
}

// Expression represents an expression or value.
type Expression struct {
	nodes []token.Token

	value      any  // contains the calculated value, can be of type int64, []byte or bool
	evaluated  bool // if evaluated and only once evaluating, the value can be returned
	evaluating bool // evaluation in progress flag to detect circular dependencies

	// = expressions are evaluated once, EQU on every usage
	evaluateOnce bool
	// if an expression uses $ to refer to the current program counter,
	// it can only be evaluated at the assembler address assigning step
	evaluateAtAddressAssign bool
}

// New creates a new expression and adds all the passed tokens.
func New(tokens ...token.Token) *Expression {
	e := &Expression{}
	e.AddTokens(tokens...)
	return e
}

// Copy creates a copy of the expression. The copy of a nil expression is nil.
func (e *Expression) Copy() *Expression {
	if e == nil {
		return nil
	}

	return &Expression{
		nodes:                   slices.Clone(e.nodes),
		value:                   e.value,
		evaluated:               e.evaluated,
		evaluating:              e.evaluating,
		evaluateOnce:            e.evaluateOnce,
		evaluateAtAddressAssign: e.evaluateAtAddressAssign,
	}
}

// CopyExpression creates a copy of the expression.
// Secondary copy function to avoid cyclic dependency.
func (e *Expression) CopyExpression() any {
	return e.Copy()
}

// SetEvaluateOnce sets the evaluate once flag for the expression.
// = will declare an alias that is evaluated on processing of the node,
// EQU will declare an expression that is evaluated on every usage and
// has access to updated/overwritten values of = aliases.
func (e *Expression) SetEvaluateOnce(evaluateOnce bool) {
	e.evaluateOnce = evaluateOnce
}

// IsEvaluatedOnce returns whether the expression is only evaluated once.
func (e *Expression) IsEvaluatedOnce() bool {
	return e.evaluateOnce
}

// IsEvaluatedAtAddressAssign returns whether the expression is only evaluated
// at the assembler address assigning step.
func (e *Expression) IsEvaluatedAtAddressAssign() bool {
	return e.evaluateAtAddressAssign
}

// AddTokens adds tokens to the expression.
func (e *Expression) AddTokens(tokens ...token.Token) {
	for _, tok := range tokens {
		if tok.Type == token.Number && tok.Value == ProgramCounterReference {
			e.evaluateAtAddressAssign = true
		}

		e.nodes = append(e.nodes, tok)
	}
}

// Tokens returns the tokens of the expression.
func (e *Expression) Tokens() []token.Token {
	return e.nodes
}

// IntValue returns the int value of the expression, it will return an error
// if the expression is not evaluated or resulted in a different type than int64.
func (e *Expression) IntValue() (int64, error) {
	if !e.evaluated {
		return 0, errExpressionNotEvaluated
	}
	i, ok := e.value.(int64)
	if !ok {
		return 0, fmt.Errorf("unexpected expression value type %T", e.value)
	}
	return i, nil
}

// SetValue sets the evaluated value of the expression and marks it as evaluated.
// This is useful in case the stored value needs to be updated.
func (e *Expression) SetValue(value int64) {
	e.value = value
	e.evaluated = true
}

// Evaluate the expression. The returned value is of type int64 or []byte.
// A comparison gives 1 or 0.
func (e *Expression) Evaluate(scope *scope.Scope, dataWidth int) (any, error) {
	if dataWidth < 0 {
		return 0, fmt.Errorf("invalid data width: %d", dataWidth)
	}
	if e.evaluated && e.evaluateOnce {
		return e.value, nil
	}
	if e.evaluating {
		return 0, errCircularDependency
	}
	if e.evaluateAtAddressAssign {
		return 0, ErrEvaluateAtAddressAssign
	}

	return e.evaluate(scope, dataWidth, programCounter{})
}

// EvaluateAtProgramCounter evaluates the expression using the current program counter.
// The returned value is of type int64 or []byte. A comparison gives 1 or 0.
func (e *Expression) EvaluateAtProgramCounter(scope *scope.Scope, dataWidth int, address uint64) (any, error) {
	if dataWidth < 0 {
		return 0, fmt.Errorf("invalid data width: %d", dataWidth)
	}
	pc := programCounter{
		address: address,
		known:   true,
	}
	return e.evaluate(scope, dataWidth, pc)
}

func (e *Expression) evaluate(scope *scope.Scope, dataWidth int, pc programCounter) (any, error) {
	e.evaluating = true
	// Forward references may fail on an early pass and must remain retryable once symbols have addresses.
	defer func() {
		e.evaluating = false
	}()

	rpn, err := parseToRPN(scope, e.nodes, pc)
	if err != nil {
		return 0, fmt.Errorf("parsing expression to RPN: %w", err)
	}

	e.value, err = evaluateRPN(rpn, dataWidth)
	if err != nil {
		return 0, fmt.Errorf("evaluating RPN nodes: %w", err)
	}

	e.evaluated = true

	return e.value, nil
}

// StringLiteralBytes returns the bytes of a string or character literal. It
// removes one pair of quotes. In a string in double quotes, \" is a quote and
// \\ is a backslash. Other characters after a backslash do not change.
func StringLiteralBytes(value string) []byte {
	if len(value) < 2 || !isQuoted(value) || value[len(value)-1] != value[0] {
		return []byte(value)
	}

	quote := value[0]
	content := value[1 : len(value)-1]
	if quote != '"' {
		return []byte(content)
	}

	b := make([]byte, 0, len(content))
	for i := 0; i < len(content); i++ {
		if content[i] == '\\' && i+1 < len(content) && (content[i+1] == '"' || content[i+1] == '\\') {
			i++
		}

		b = append(b, content[i])
	}

	return b
}

// inlineOrigin holds the symbols that a token was inlined from.
type inlineOrigin []*scope.Symbol

// rpnItem is an operand or an operator of the RPN list. A resolved symbol
// keeps its typed value, thus a string, a negative number, or a bool does not
// become token text again.
type rpnItem struct {
	token.Token

	value any // the value of a resolved symbol, nil for a token
}

//nolint:funlen,cyclop // Shunting Yard algorithm with one case per token type
func parseToRPN(scope *scope.Scope, nodes []token.Token, pc programCounter) ([]rpnItem, error) {
	// x816 uses the comparison tokens as unary byte selectors when an operand is expected.
	nodes = normalizeUnaryAddressOperators(nodes)

	// origins holds for each token the symbols that it was inlined from, to
	// find a symbol that uses itself.
	origins := make([]inlineOrigin, len(nodes))

	values := &stack[rpnItem]{}
	operators := &stack[token.Token]{}
	priorities := operatorPriorities(scope)

	for i := 0; i < len(nodes); i++ {
		tok := resolveKeywordOperator(nodes[i])

		switch tok.Type {
		case token.Identifier:
			sym, symbolTokens, err := parseToRPNHandleIdentifier(scope, tok, values)
			if err != nil {
				return nil, err
			}
			if len(symbolTokens) == 0 {
				continue
			}

			nodes, origins, err = inlineSymbolTokens(nodes, origins, i, sym, symbolTokens)
			if err != nil {
				return nil, err
			}
			i--

		case token.Number:
			if tok.Value == ProgramCounterReference {
				// An inlined symbol can bring a program counter token.
				if !pc.known {
					return nil, ErrEvaluateAtAddressAssign
				}
				tok.Value = strconv.FormatUint(pc.address, 10)
			}

			values.push(rpnItem{Token: tok})

		case token.LeftParentheses:
			operators.push(tok)

		case token.RightParentheses:
			if err := closeRPNParenthesis(values, operators); err != nil {
				return nil, err
			}

		case token.Comma:
			// Each comma terminates an independently evaluated data-list element.
			flushRPNOperators(values, operators)

		default:
			if err := parseToRPNHandleOperator(priorities, tok, values, operators); err != nil {
				return nil, err
			}
		}
	}

	// process remaining operators
	for range operators.len() {
		operator := operators.pop()
		if operator.Type == token.LeftParentheses {
			return nil, fmt.Errorf("%w: missing right parenthesis", errMismatchedParenthesis)
		}
		values.push(rpnItem{Token: operator})
	}

	return values.data, nil
}

// inlineSymbolTokens replaces the token at index i with the tokens of the
// symbol. It returns an error if the token was inlined from the same symbol.
// The new slices keep the tokens after the symbol and the tokens of the
// stored expression unchanged.
func inlineSymbolTokens(nodes []token.Token, origins []inlineOrigin, i int, sym *scope.Symbol,
	symbolTokens []token.Token) ([]token.Token, []inlineOrigin, error) {

	if slices.Contains(origins[i], sym) {
		return nil, nil, fmt.Errorf("%w: symbol '%s' uses itself", errCircularDependency, nodes[i].Value)
	}

	origin := append(slices.Clip(origins[i]), sym)
	symbolOrigins := make([]inlineOrigin, len(symbolTokens))
	for index := range symbolOrigins {
		symbolOrigins[index] = origin
	}

	nodes = slices.Concat(nodes[:i:i], symbolTokens, nodes[i+1:])
	origins = slices.Concat(origins[:i:i], symbolOrigins, origins[i+1:])

	return nodes, origins, nil
}

func closeRPNParenthesis(values *stack[rpnItem], operators *stack[token.Token]) error {
	for operators.len() > 0 {
		op := operators.pop()
		if op.Type == token.LeftParentheses {
			return nil
		}
		values.push(rpnItem{Token: op})
	}

	return fmt.Errorf("%w: missing left parenthesis", errMismatchedParenthesis)
}

func flushRPNOperators(values *stack[rpnItem], operators *stack[token.Token]) {
	for operators.len() > 0 && operators.last().Type != token.LeftParentheses {
		values.push(rpnItem{Token: operators.pop()})
	}
}

// normalizeUnaryAddressOperators rewrites x816 low, high, and bank selectors
// without changing binary comparison operators that use the same tokens.
func normalizeUnaryAddressOperators(nodes []token.Token) []token.Token {
	normalized := make([]token.Token, 0, len(nodes))
	operandExpected := true

	for i := 0; i < len(nodes); i++ {
		tok, merged := mergeOperatorTokens(nodes, i, operandExpected)
		i += merged

		if operandExpected && i+1 < len(nodes) && isUnaryAddressOperator(tok.Type) {
			if operand := unaryAddressOperand(nodes, i+1); len(operand) > 0 {
				normalized = append(normalized, unaryAddressExpression(tok, normalizeUnaryAddressOperators(operand))...)
				i += len(operand)
				operandExpected = false

				continue
			}
		}

		normalized = append(normalized, tok)
		switch {
		case tok.Type == token.Identifier || tok.Type == token.Number || tok.Type == token.RightParentheses:
			operandExpected = false
		case tok.Type.IsOperator() || tok.Type == token.LeftParentheses || tok.Type == token.Comma:
			operandExpected = true
		}
	}

	return normalized
}

// mergeOperatorTokens returns the operator that starts at index i and the
// number of following tokens that it includes. The lexer gives << and >> as
// two tokens: two adjacent tokens after an operand are a shift, and "a < <b"
// compares a with the low byte of b. In an expression, = and == compare.
func mergeOperatorTokens(nodes []token.Token, i int, operandExpected bool) (token.Token, int) {
	tok := nodes[i]
	hasNext := i+1 < len(nodes)

	switch {
	case !operandExpected && hasNext && isShiftPair(tok, nodes[i+1]):
		if tok.Type == token.Lt {
			tok.Type = token.ShiftLeft
		} else {
			tok.Type = token.ShiftRight
		}

		return tok, 1

	case tok.Type == token.Assign:
		tok.Type = token.Equals
		if hasNext && nodes[i+1].Type == token.Assign {
			return tok, 1
		}
	}

	return tok, 0
}

// isShiftPair returns whether two tokens are the adjacent characters of a
// << or >> operator.
func isShiftPair(first, second token.Token) bool {
	if first.Type != second.Type || (first.Type != token.Lt && first.Type != token.Gt) {
		return false
	}

	return first.Position.Line == second.Position.Line &&
		first.Position.Column+1 == second.Position.Column
}

func isUnaryAddressOperator(typ token.Type) bool {
	return typ == token.Lt || typ == token.Gt || typ == token.Caret
}

// unaryAddressOperand returns the operand of a byte selector that starts at
// index start: a name, a number, or a group in parentheses. It returns nil
// for other tokens and for a group without its right parenthesis.
func unaryAddressOperand(nodes []token.Token, start int) []token.Token {
	switch nodes[start].Type {
	case token.Identifier, token.Number:
		return nodes[start : start+1]

	case token.LeftParentheses:
		depth := 0
		for i := start; i < len(nodes); i++ {
			switch nodes[i].Type {
			case token.LeftParentheses:
				depth++

			case token.RightParentheses:
				depth--
				if depth == 0 {
					return nodes[start : i+1]
				}

			default:
			}
		}

	default:
	}

	return nil
}

func unaryAddressExpression(prefix token.Token, operand []token.Token) []token.Token {
	left := token.Token{
		Position: prefix.Position,
		Type:     token.LeftParentheses,
	}
	right := token.Token{
		Position: operand[len(operand)-1].Position,
		Type:     token.RightParentheses,
	}
	mask := token.Token{
		Position: prefix.Position,
		Type:     token.Number,
		Value:    "$ff",
	}
	and := token.Token{
		Position: prefix.Position,
		Type:     token.Ampersand,
	}

	if prefix.Type == token.Lt {
		tokens := make([]token.Token, 0, len(operand)+4)
		tokens = append(tokens, left)
		tokens = append(tokens, operand...)

		return append(tokens, and, mask, right)
	}

	// High and bank selectors return bits 8..15 and 16..23 respectively.
	shift := "8"
	if prefix.Type == token.Caret {
		shift = "16"
	}

	tokens := make([]token.Token, 0, len(operand)+8)
	tokens = append(tokens, left, left)
	tokens = append(tokens, operand...)

	return append(tokens,
		token.Token{
			Position: prefix.Position,
			Type:     token.ShiftRight,
		},
		token.Token{
			Position: prefix.Position,
			Type:     token.Number,
			Value:    shift,
		},
		right,
		and,
		mask,
		right,
	)
}

// parseToRPNHandleIdentifier pushes the value of a symbol or a string. For a
// symbol without a value, it returns the symbol and its expression tokens.
func parseToRPNHandleIdentifier(scope *scope.Scope, tok token.Token,
	values *stack[rpnItem]) (*scope.Symbol, []token.Token, error) {

	if isQuoted(tok.Value) {
		values.push(rpnItem{Token: tok})
		return nil, nil, nil
	}

	sym, err := scope.GetSymbol(tok.Value)
	if err != nil {
		return nil, nil, fmt.Errorf("getting expression symbol '%s': %w", tok.Value, err)
	}

	var symbolTokens []token.Token

	value, err := sym.Value(scope)
	if err != nil {
		if errors.Is(err, errCircularDependency) {
			return nil, nil, fmt.Errorf("getting symbol value: %w", err)
		}

		// if symbol can't be evaluated, replace the current token with the
		// tokens of the symbol
		exp := sym.Expression()
		// Address-only symbols have no expression to inline while their value is unresolved.
		if exp == nil {
			return nil, nil, fmt.Errorf("getting symbol value: %w", err)
		}
		symbolTokens = exp.Tokens()
		if len(symbolTokens) == 0 {
			return nil, nil, fmt.Errorf("getting symbol value: %w", err)
		}
		return sym, symbolTokens, nil
	}

	item := rpnItem{
		Token: tok,
	}
	switch v := value.(type) {
	case uint64:
		item.value = int64(v)
	case int64, []byte, bool:
		item.value = v
	default:
		return nil, nil, fmt.Errorf("unsupported expression value type %T", value)
	}

	values.push(item)

	return nil, nil, nil
}

func parseToRPNHandleOperator(priorities priorityTable, tok token.Token, values *stack[rpnItem],
	operators *stack[token.Token]) error {

	priority, ok := priorities[tok.Type]
	if !ok {
		return fmt.Errorf("unexpected operator token: %d", tok.Type)
	}

	for operators.len() > 0 {
		top := operators.last()
		if top.Type == token.LeftParentheses {
			break
		}

		if priority <= priorities[top.Type] {
			operators.pop()
			values.push(rpnItem{Token: top})
		} else {
			break
		}
	}

	operators.push(tok)

	return nil
}

// evaluateRPN evaluates a list of RPNTokens and returns the calculated value.
func evaluateRPN(tokens []rpnItem, dataWidth int) (any, error) {
	if tokens == nil {
		return int64(0), nil
	}

	values := &stack[any]{
		data: make([]any, 0, len(tokens)),
	}

	for _, tok := range tokens {
		if !tok.Type.IsOperator() {
			// push all operands to the stack
			switch {
			case tok.value != nil:
				values.push(tok.value)

			case isQuoted(tok.Value):
				values.push(StringLiteralBytes(tok.Value))

			default:
				i, err := number.Parse(tok.Value)
				if err != nil {
					return 0, fmt.Errorf("parsing number '%s': %w", tok.Value, err)
				}
				values.push(int64(i))
			}

			continue
		}

		// execute current operator
		if values.len() < 2 {
			return 0, fmt.Errorf("missing operand, expected 2 but found %d", values.len())
		}

		arg2 := values.pop()
		arg1 := values.pop()

		val, err := evaluateOperator(tok.Type, arg1, arg2)
		if err != nil {
			return 0, err
		}

		// As in ca65, a comparison gives 1 if it is true and 0 if it is false.
		// Thus a comparison can be an operand, a data value, or the value of a symbol.
		if result, ok := val.(bool); ok {
			val = int64(0)
			if result {
				val = int64(1)
			}
		}

		// push result back to stack
		values.push(val)
	}

	if values.len() != 1 {
		// Serialize typed results so resolved identifiers remain numbers instead of decimal text.
		return processEvaluatedData(values.data, dataWidth)
	}

	result := values.last()

	return result, nil
}

func processEvaluatedData(values []any, dataWidth int) ([]byte, error) {
	data := make([]byte, 0, len(values)*dataWidth)
	for _, value := range values {
		switch v := value.(type) {
		case int64:
			if v < 0 {
				return nil, fmt.Errorf("data expression result %d is negative", v)
			}
			if err := number.CheckDataWidth(uint64(v), dataWidth); err != nil {
				return nil, fmt.Errorf("checking data byte width: %w", err)
			}
			b, err := number.WriteToBytes(uint64(v), dataWidth)
			if err != nil {
				return nil, fmt.Errorf("writing data bytes: %w", err)
			}
			data = append(data, b...)

		case []byte:
			data = append(data, v...)
		default:
			return nil, fmt.Errorf("unsupported data expression result type %T", value)
		}
	}

	return data, nil
}

// isQuoted returns whether the token value is a string or character literal.
func isQuoted(value string) bool {
	return value != "" && (value[0] == '"' || value[0] == '\'')
}
