package expression

import (
	"fmt"
	"slices"

	"github.com/retroenv/retroasm/pkg/lexer/token"
	"github.com/retroenv/retroasm/pkg/scope"
)

// priorityTable gives the priority of each binary operator. A higher number
// binds more strongly. All binary operators are left associative.
type priorityTable map[token.Type]int

// cPriorities gives the priorities of C and asm6, from high to low:
// multiplicative, additive, shift, relational, equality, bitwise AND, bitwise
// XOR, bitwise OR.
var cPriorities = priorityTable{
	token.Asterisk:   8,
	token.Slash:      8,
	token.Percent:    8,
	token.Plus:       7,
	token.Minus:      7,
	token.ShiftLeft:  6,
	token.ShiftRight: 6,
	token.Gt:         5,
	token.GtE:        5,
	token.Lt:         5,
	token.LtE:        5,
	token.Equals:     4,
	token.Ampersand:  3,
	token.Caret:      2,
	token.BitwiseXor: 2,
	token.Pipe:       1,
}

// ca65Priorities gives the priorities of ca65, from high to low:
// multiplicative with the bitwise AND, XOR, and the shifts; additive with the
// bitwise OR; comparison.
var ca65Priorities = priorityTable{
	token.Asterisk:   3,
	token.Slash:      3,
	token.Percent:    3,
	token.Ampersand:  3,
	token.Caret:      3,
	token.BitwiseXor: 3,
	token.ShiftLeft:  3,
	token.ShiftRight: 3,
	token.Plus:       2,
	token.Minus:      2,
	token.Pipe:       2,
	token.Gt:         1,
	token.GtE:        1,
	token.Lt:         1,
	token.LtE:        1,
	token.Equals:     1,
}

// operatorPriorities returns the priority table for the operator rules of the scope.
func operatorPriorities(sc *scope.Scope) priorityTable {
	if sc.OperatorRules() == scope.OperatorRulesCa65 {
		return ca65Priorities
	}

	return cPriorities
}

// evaluateOperator executes an operator.
func evaluateOperator(operator token.Type, a, b any) (any, error) {
	firstInt, firstIsInt := a.(int64)
	secondInt, secondIsInt := b.(int64)
	firstByte, firstIsByte := a.([]byte)
	secondByte, secondIsByte := b.([]byte)

	switch {
	case firstIsInt && secondIsInt:
		return evaluateOperatorIntInt(operator, firstInt, secondInt)

	case firstIsByte && secondIsInt:
		// The operand can be the value of a symbol, thus the operator changes a copy.
		return evaluateOperatorByteInt(operator, slices.Clone(firstByte), secondInt)

	case firstIsByte && secondIsByte:
		return evaluateOperatorByteByte(operator, slices.Clone(firstByte), secondByte)

	default:
		return 0, fmt.Errorf("unsupported operator argument type combination of %T and %T",
			a, b)
	}
}

// evaluateOperatorIntInt executes an operator for a and b of type int64.
func evaluateOperatorIntInt(operator token.Type, a, b int64) (any, error) {
	switch operator {
	case token.Plus:
		return a + b, nil
	case token.Minus:
		return a - b, nil
	case token.Asterisk:
		return a * b, nil

	case token.Percent:
		if b == 0 {
			return 0, errDivisionByZero
		}
		return a % b, nil

	case token.Slash:
		if b == 0 {
			return 0, errDivisionByZero
		}
		return a / b, nil

	case token.ShiftLeft, token.ShiftRight, token.Ampersand, token.Pipe, token.BitwiseXor, token.Caret:
		return evaluateBitwiseIntInt(operator, a, b)
	case token.Equals:
		return a == b, nil
	case token.Lt:
		return a < b, nil
	case token.LtE:
		return a <= b, nil
	case token.Gt:
		return a > b, nil
	case token.GtE:
		return a >= b, nil
	default:
		return 0, fmt.Errorf("unsupported operator %d for arguments of type int64", operator)
	}
}

// evaluateBitwiseIntInt executes bitwise/shift operators for int64 operands.
func evaluateBitwiseIntInt(operator token.Type, a, b int64) (any, error) {
	switch operator {
	case token.ShiftLeft:
		return a << uint(b), nil
	case token.ShiftRight:
		return a >> uint(b), nil
	case token.Ampersand:
		return a & b, nil
	case token.Pipe:
		return a | b, nil
	case token.BitwiseXor, token.Caret:
		// A binary ^ is the bitwise XOR, as in asm6, ca65, and nesasm.
		return a ^ b, nil
	default:
		return 0, fmt.Errorf("unsupported bitwise operator %d", operator)
	}
}

// evaluateOperatorByteInt executes an operator for type a of []byte and type b of int64.
func evaluateOperatorByteInt(operator token.Type, a []byte, b int64) (any, error) {
	bb := byte(b)
	var operate func(v byte) byte

	switch operator {
	case token.Plus:
		operate = func(v byte) byte {
			return v + bb
		}

	case token.Minus:
		operate = func(v byte) byte {
			return v - bb
		}

	case token.Asterisk:
		operate = func(v byte) byte {
			return v * bb
		}

	case token.Percent:
		// The operand is the low byte of b.
		if bb == 0 {
			return nil, errDivisionByZero
		}
		operate = func(v byte) byte {
			return v % bb
		}

	case token.Slash:
		if bb == 0 {
			return nil, errDivisionByZero
		}
		operate = func(v byte) byte {
			return v / bb
		}

	case token.Caret, token.BitwiseXor:
		operate = func(v byte) byte {
			return v ^ bb
		}

	default:
		return nil, fmt.Errorf("unsupported operator %d for arguments of type []byte and int64", operator)
	}

	for i := range a {
		a[i] = operate(a[i])
	}

	return a, nil
}

// evaluateOperatorByteByte executes an operator for a and b of type []byte.
func evaluateOperatorByteByte(operator token.Type, a, b []byte) (any, error) {
	if len(b) == 0 {
		return a, nil
	}

	operate, err := byteByteOperation(operator)
	if err != nil {
		return nil, err
	}

	for i := range a {
		if err := operate(i, i%len(b), a, b); err != nil {
			return nil, err
		}
	}

	return a, nil
}

// byteByteOperation returns the function that applies an operator to one element pair of two []byte operands.
func byteByteOperation(operator token.Type) (func(i, j int, a, b []byte) error, error) {
	switch operator {
	case token.Plus:
		return func(i, j int, a, b []byte) error {
			a[i] += b[j]
			return nil
		}, nil

	case token.Minus:
		return func(i, j int, a, b []byte) error {
			a[i] -= b[j]
			return nil
		}, nil

	case token.Asterisk:
		return func(i, j int, a, b []byte) error {
			a[i] *= b[j]
			return nil
		}, nil

	case token.Percent:
		return func(i, j int, a, b []byte) error {
			if b[j] == 0 {
				return errDivisionByZero
			}
			a[i] %= b[j]
			return nil
		}, nil

	case token.Slash:
		return func(i, j int, a, b []byte) error {
			if b[j] == 0 {
				return errDivisionByZero
			}
			a[i] /= b[j]
			return nil
		}, nil

	case token.Caret, token.BitwiseXor:
		return func(i, j int, a, b []byte) error {
			a[i] ^= b[j]
			return nil
		}, nil

	default:
		return nil, fmt.Errorf("unsupported operator %d for arguments of type []byte and []byte", operator)
	}
}
