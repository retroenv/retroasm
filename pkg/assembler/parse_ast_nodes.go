package assembler

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"

	"github.com/retroenv/retroasm/pkg/assembler/config"
	"github.com/retroenv/retroasm/pkg/expression"
	"github.com/retroenv/retroasm/pkg/lexer/token"
	"github.com/retroenv/retroasm/pkg/number"
	"github.com/retroenv/retroasm/pkg/parser"
	"github.com/retroenv/retroasm/pkg/parser/ast"
	"github.com/retroenv/retroasm/pkg/scope"
	"github.com/retroenv/retrogolib/set"
)

type parseAST[T any] struct {
	cfg       *config.Config[T]
	byteOrder binary.ByteOrder

	// a function that reads in a file, for testing includes, defaults to os.ReadFile
	fileReader    func(name string) ([]byte, error)
	includeActive set.Set[string]
	includeStack  []string

	currentScope   *scope.Scope // current scope, can be a function scope with file scope as parent
	currentSegment *segment     // the current segment being parsed

	segments      map[string]*segment // maps segment name to segment
	segmentsOrder []*segment          // sorted list of all parsed segments
}

var errNilInstructionArgument = errors.New("instruction argument cannot be nil")

//nolint:cyclop,funlen // type switch with one case per AST node type
func parseASTNode[T any](ctx context.Context, asm *parseAST[T], node ast.Node) ([]ast.Node, error) {
	var (
		err   error
		nodes []ast.Node
	)

	switch n := node.(type) {
	case ast.Data:
		nodes, err = parseData(n, asm.byteOrder)

	case ast.Alias:
		nodes, err = parseAlias(asm, n)

	case ast.Label:
		nodes, err = parseLabel(asm, n)

	case ast.Function:
		nodes, err = parseFunction(asm, n)

	case ast.FunctionEnd:
		nodes, err = parseFunctionEnd(asm, n)

	case ast.Scope:
		nodes, err = parseScope(asm, n)

	case ast.ScopeEnd:
		nodes, err = parseScopeEnd(asm, n)

	case ast.Instruction:
		nodes, err = parseInstruction(n)

	case ast.Include:
		nodes, err = parseInclude(ctx, asm, n)

	case ast.Macro:
		nodes, err = parseMacro(n)

	case ast.Variable:
		parseVariable(n)

		// default case for node types that do not have special handling at this point
	default:
		return []ast.Node{n}, nil
	}

	if err != nil {
		return nil, fmt.Errorf("parsing node type %T: %w", node, err)
	}
	return nodes, nil
}

func parseSegment[T any](asm *parseAST[T], astSegment ast.Segment) error {
	name := strings.Trim(astSegment.Name, "\"'")

	seg, ok := asm.segments[name]
	if ok {
		// do not create a segment twice
		asm.currentSegment = seg
		return nil
	}

	segmentConfig, ok := asm.cfg.Segments[name]
	if !ok {
		return fmt.Errorf("configuration for segment '%s' not found", name)
	}

	seg = &segment{
		config: segmentConfig,
		nodes:  nil,
	}
	asm.currentSegment = seg
	asm.segments[seg.config.SegmentName] = seg
	asm.segmentsOrder = append(asm.segmentsOrder, seg)

	return nil
}

func parseData(astData ast.Data, order binary.ByteOrder) ([]ast.Node, error) {
	dat := &data{
		fill:  astData.Fill,
		width: astData.Width,
		size:  astData.Size,
	}
	if dat.size == nil {
		dat.size = expression.New()
	}

	switch astData.Type {
	case ast.AddressType:
		refType := astData.ReferenceType
		switch refType {
		case ast.LowAddressByte, ast.HighAddressByte, ast.BankAddressByte:
			dat.width = 1
		default:
			refType = ast.FullAddress
		}

		if err := parseDataAddress(dat, astData.Values, refType, order); err != nil {
			return nil, fmt.Errorf("parsing data address: %w", err)
		}

	case ast.DataType:
		dat.expressions = astData.Values

	default:
		return nil, fmt.Errorf("unsupported data type %d", astData.Type)
	}

	return []ast.Node{dat}, nil
}

func parseDataAddress(dat *data, expressions []*expression.Expression, refType ast.ReferenceType,
	order binary.ByteOrder) error {

	for index, item := range expressions {
		if item == nil {
			return fmt.Errorf("data address item %d is nil", index)
		}
		if name, offset, ok := ast.ParseSymbolReference(item); ok {
			dat.values = append(dat.values, reference{
				name:   name,
				offset: offset,
				typ:    refType,
			})
			continue
		}

		tokens := item.Tokens()
		if len(tokens) != 1 {
			return fmt.Errorf("data address item %d has %d tokens", index, len(tokens))
		}
		tok := tokens[0]

		switch tok.Type {
		case token.Number:
			i, err := number.Parse(tok.Value)
			if err != nil {
				return fmt.Errorf("parsing number '%s': %w", tok.Value, err)
			}
			// An address byte reference uses one byte of the number, as the
			// ca65 directives .lobytes, .hibytes, and .bankbytes do.
			i = addressByteOfNumber(i, refType)
			if err := number.CheckDataWidth(i, dat.width); err != nil {
				return fmt.Errorf("checking data byte width: %w", err)
			}
			b, err := number.WriteToBytesWithOrder(i, dat.width, order)
			if err != nil {
				return fmt.Errorf("writing number as bytes: %w", err)
			}
			dat.values = append(dat.values, b)

		default:
			return fmt.Errorf("unsupported value type %T", tok.Type)
		}
	}

	return nil
}

// addressByteOfNumber returns the byte of the value that the reference type
// selects. A full address reference returns the value without a change.
func addressByteOfNumber(value uint64, refType ast.ReferenceType) uint64 {
	switch refType {
	case ast.LowAddressByte:
		return value & 0xff
	case ast.HighAddressByte:
		return value >> 8 & 0xff
	case ast.BankAddressByte:
		return value >> 16 & 0xff
	default:
		return value
	}
}

func parseAlias[T any](asm *parseAST[T], alias ast.Alias) ([]ast.Node, error) {
	typ := scope.AliasType
	if !alias.SymbolReusable {
		typ = scope.EquType
	}

	sym, err := scope.NewSymbol(asm.currentScope, alias.Name, typ)
	if err != nil {
		return nil, fmt.Errorf("creating symbol: %w", err)
	}
	sym.SetExpression(alias.Expression)

	return []ast.Node{&symbol{Symbol: sym}}, nil
}

func parseLabel[T any](asm *parseAST[T], label ast.Label) ([]ast.Node, error) {
	sym, err := scope.NewSymbol(asm.currentScope, label.Name, scope.LabelType)
	if err != nil {
		return nil, fmt.Errorf("creating symbol: %w", err)
	}

	return []ast.Node{&symbol{Symbol: sym}}, nil
}

func parseInstruction(astInstruction ast.Instruction) ([]ast.Node, error) {
	ins := &instruction{
		addressing: astInstruction.Addressing,
		argument:   astInstruction.Argument,
		name:       astInstruction.Name,
		opcodeID:   astInstruction.OpcodeID,
	}

	if astInstruction.Argument == nil {
		return []ast.Node{ins}, nil
	}

	argument, err := convertInstructionArgument(astInstruction.Argument, astInstruction.Modifier)
	if err != nil {
		return nil, fmt.Errorf("converting instruction argument: %w", err)
	}
	ins.argument = argument

	return []ast.Node{ins}, nil
}

func convertInstructionArgument(argument ast.Node, modifiers []ast.Modifier) (any, error) {
	if argument == nil {
		return nil, errNilInstructionArgument
	}

	switch arg := argument.(type) {
	case ast.Number:
		value := arg.Value
		if len(modifiers) > 0 {
			offset, err := modifierOffset(modifiers)
			if err != nil {
				return nil, fmt.Errorf("applying number modifiers: %w", err)
			}
			value += uint64(offset)
		}

		return value, nil

	case ast.Label:
		name, err := nameWithModifiers(arg.Name, modifiers)
		if err != nil {
			return nil, fmt.Errorf("applying label modifiers: %w", err)
		}
		return reference{name: name}, nil

	case ast.Identifier:
		name, err := nameWithModifiers(arg.Name, modifiers)
		if err != nil {
			return nil, fmt.Errorf("applying modifiers: %w", err)
		}
		return reference{name: name}, nil

	case ast.InstructionArgument:
		if len(modifiers) > 0 {
			return nil, errors.New("modifiers are not supported for typed instruction arguments")
		}
		return arg.Value, nil

	case ast.InstructionArguments:
		return convertInstructionArgumentList(arg, modifiers)

	case ast.RegisterValue:
		return convertRegisterValue(arg)

	case ast.RegisterRegisterValue:
		return convertRegisterRegisterValue(arg)

	case ast.Expression:
		return arg, nil

	default:
		return nil, fmt.Errorf("unexpected argument type %T", arg)
	}
}

func convertRegisterValue(arg ast.RegisterValue) (RegisterValueArgument, error) {
	value, err := convertInstructionArgument(arg.Value, nil)
	if err != nil {
		return RegisterValueArgument{}, err
	}
	return RegisterValueArgument{
		Register: arg.Register,
		Value:    value,
	}, nil
}

func convertRegisterRegisterValue(arg ast.RegisterRegisterValue) (RegisterRegisterValueArgument, error) {
	value, err := convertInstructionArgument(arg.Value, nil)
	if err != nil {
		return RegisterRegisterValueArgument{}, err
	}
	return RegisterRegisterValueArgument{
		Register1: arg.Register1,
		Register2: arg.Register2,
		Value:     value,
	}, nil
}

func convertInstructionArgumentList(arguments ast.InstructionArguments, modifiers []ast.Modifier) ([]any, error) {
	if len(modifiers) > 0 {
		return nil, errors.New("modifiers are not supported for multi-operand instruction arguments")
	}

	values := make([]any, 0, len(arguments.Values))
	for _, operand := range arguments.Values {
		value, err := convertInstructionArgument(operand, nil)
		if err != nil {
			return nil, fmt.Errorf("converting multi-operand argument item: %w", err)
		}
		values = append(values, value)
	}

	return values, nil
}

// modifierOffset computes the cumulative integer offset from a list of modifiers.
func modifierOffset(modifiers []ast.Modifier) (int64, error) {
	var offset int64
	for _, mod := range modifiers {
		v, err := number.Parse(mod.Value)
		if err != nil {
			return 0, fmt.Errorf("parsing modifier value '%s': %w", mod.Value, err)
		}
		switch mod.Operator.Operator {
		case "+":
			offset += int64(v)
		case "-":
			offset -= int64(v)
		default:
			return 0, fmt.Errorf("unsupported modifier operator '%s'", mod.Operator.Operator)
		}
	}

	return offset, nil
}

// nameWithModifiers appends the combined modifier offset to a symbol name in a format
// that parseReferenceOffset can parse (e.g. "noise+5" or "label-3").
func nameWithModifiers(name string, modifiers []ast.Modifier) (string, error) {
	if len(modifiers) == 0 {
		return name, nil
	}
	offset, err := modifierOffset(modifiers)
	if err != nil {
		return "", err
	}
	if offset >= 0 {
		return fmt.Sprintf("%s+%d", name, offset), nil
	}
	return fmt.Sprintf("%s%d", name, offset), nil // offset is negative, fmt includes '-'
}

func parseInclude[T any](ctx context.Context, asm *parseAST[T], inc ast.Include) ([]ast.Node, error) {
	name := strings.Trim(inc.Name, "\"'")

	if inc.Binary {
		return parseBinaryInclude(asm, name)
	}

	return parseSourceInclude(ctx, asm, name)
}

func parseBinaryInclude[T any](asm *parseAST[T], name string) ([]ast.Node, error) {
	b, err := asm.fileReader(name)
	if err != nil {
		return nil, fmt.Errorf("reading file '%s': %w", name, err)
	}

	dat := &data{size: expression.New()}
	dat.size.SetValue(1)
	dat.values = append(dat.values, b)

	return []ast.Node{dat}, nil
}

func parseSourceInclude[T any](ctx context.Context, asm *parseAST[T], name string) ([]ast.Node, error) {
	if asm.includeActive.Contains(name) {
		chain := append(append([]string{}, asm.includeStack...), name)
		return nil, fmt.Errorf("include cycle detected: %s", strings.Join(chain, " -> "))
	}
	asm.includeActive.Add(name)
	asm.includeStack = append(asm.includeStack, name)
	defer func() {
		asm.includeActive.Remove(name)
		asm.includeStack = asm.includeStack[:len(asm.includeStack)-1]
	}()

	b, err := asm.fileReader(name)
	if err != nil {
		return nil, fmt.Errorf("reading file '%s': %w", name, err)
	}

	pars := parser.New[T](asm.cfg.Arch, bytes.NewReader(b), asm.cfg.CompatibilityMode)
	if err := pars.Read(ctx); err != nil {
		return nil, fmt.Errorf("parsing included file '%s': %w", name, err)
	}

	nodes, err := pars.TokensToAstNodes()
	if err != nil {
		return nil, fmt.Errorf("converting tokens for included file '%s': %w", name, err)
	}

	var result []ast.Node
	for _, node := range nodes {
		switch n := node.(type) {
		case *ast.Comment:
			continue

		case ast.Segment:
			if err := parseSegment(asm, n); err != nil {
				return nil, fmt.Errorf("parsing segment in included file '%s': %w", name, err)
			}

		default:
			newNodes, err := parseASTNode(ctx, asm, node)
			if err != nil {
				return nil, fmt.Errorf("processing node in included file '%s': %w", name, err)
			}
			result = append(result, newNodes...)
		}
	}

	return result, nil
}

func parseVariable(astVar ast.Variable) []ast.Node {
	v := &variable{v: astVar}
	return []ast.Node{v}
}

func parseFunction[T any](asm *parseAST[T], fun ast.Function) ([]ast.Node, error) {
	sym, err := scope.NewSymbol(asm.currentScope, fun.Name, scope.FunctionType)
	if err != nil {
		return nil, fmt.Errorf("creating symbol: %w", err)
	}

	asm.currentScope = scope.New(asm.currentScope)
	newScope := scopeChange{
		scope: asm.currentScope,
	}

	return []ast.Node{newScope, &symbol{Symbol: sym}}, nil
}

func parseFunctionEnd[T any](asm *parseAST[T], _ ast.FunctionEnd) ([]ast.Node, error) {
	parentScope := asm.currentScope.Parent()
	if parentScope == nil {
		return nil, errors.New("unexpected function end, no parent scope found")
	}

	asm.currentScope = parentScope

	newScope := scopeChange{
		scope: asm.currentScope,
	}

	return []ast.Node{newScope}, nil
}

func parseScope[T any](asm *parseAST[T], s ast.Scope) ([]ast.Node, error) {
	asm.currentScope = scope.New(asm.currentScope)
	newScope := scopeChange{
		scope: asm.currentScope,
	}

	if s.Name == "" {
		return []ast.Node{newScope}, nil
	}

	sym, err := scope.NewSymbol(asm.currentScope.Parent(), s.Name, scope.LabelType)
	if err != nil {
		return nil, fmt.Errorf("creating symbol: %w", err)
	}

	return []ast.Node{newScope, &symbol{Symbol: sym}}, nil
}

func parseScopeEnd[T any](asm *parseAST[T], _ ast.ScopeEnd) ([]ast.Node, error) {
	parentScope := asm.currentScope.Parent()
	if parentScope == nil {
		return nil, errors.New("unexpected scope end, no parent scope found")
	}

	asm.currentScope = parentScope

	newScope := scopeChange{
		scope: asm.currentScope,
	}

	return []ast.Node{newScope}, nil
}

func parseMacro(astMacro ast.Macro) ([]ast.Node, error) {
	mac := macro{
		name:      astMacro.Name,
		arguments: map[string]int{},
		tokens:    astMacro.Token,
	}

	for i, argument := range astMacro.Arguments {
		_, ok := mac.arguments[argument]
		if ok {
			return nil, fmt.Errorf("macro argument '%s' found twice", argument)
		}
		mac.arguments[argument] = i
	}

	return []ast.Node{mac}, nil
}
