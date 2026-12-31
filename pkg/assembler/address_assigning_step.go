package assembler

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/retroenv/retroasm/pkg/arch"
	"github.com/retroenv/retroasm/pkg/parser/ast"
	"github.com/retroenv/retroasm/pkg/scope"
)

type addressAssign[T any] struct {
	arch arch.Architecture[T]

	currentScope   *scope.Scope // current scope, can be a function scope with file scope as parent
	programCounter uint64

	enumActive               bool
	enumBackupProgramCounter uint64
}

// segmentEnd is the end address of the last segment of a memory area.
type segmentEnd struct {
	name    string
	address uint64
}

// ArgumentValue returns the value of an instruction argument, either a number or a symbol value.
func (aa *addressAssign[T]) ArgumentValue(argument any) (uint64, error) {
	switch arg := argument.(type) {
	case uint64:
		return arg, nil

	case ast.Number:
		return arg.Value, nil

	case reference:
		name, offset := parseReferenceOffset(arg.name)

		sym, err := aa.currentScope.GetSymbol(name)
		if err != nil {
			return 0, fmt.Errorf("getting instruction argument: %w", err)
		}

		value, err := sym.Value(aa.currentScope)
		if err != nil {
			return 0, fmt.Errorf("getting symbol '%s' value: %w", name, err)
		}

		switch v := value.(type) {
		case int64:
			adjusted, err := applyInt64Offset(v, offset)
			if err != nil {
				return 0, err
			}
			if adjusted < 0 {
				return 0, fmt.Errorf("reference '%s' resolved to negative value %d", arg.name, adjusted)
			}
			return uint64(adjusted), nil

		case uint64:
			return applyUint64Offset(v, offset)
		default:
			return 0, fmt.Errorf("unexpected argument value type %T", value)
		}

	case ast.Label:
		return aa.ArgumentValue(reference{name: arg.Name})

	case ast.Identifier:
		return aa.ArgumentValue(reference{name: arg.Name})

	case ast.Expression:
		return aa.argumentExpressionValue(arg)

	default:
		return 0, fmt.Errorf("unexpected argument type %T", arg)
	}
}

// RelativeOffset returns the relative offset between two addresses.
func (aa *addressAssign[T]) RelativeOffset(destination, addressAfterInstruction uint64) (byte, error) {
	diff := int64(destination) - int64(addressAfterInstruction)

	switch {
	case diff < -128 || diff > 127:
		return 0, fmt.Errorf("relative distance %d exceeds limit", diff)

	case diff >= 0:
		return byte(diff), nil

	default:
		return byte(256 + diff), nil
	}
}

// ProgramCounter returns the current program counter.
func (aa *addressAssign[T]) ProgramCounter() uint64 {
	return aa.programCounter
}

func (aa *addressAssign[T]) argumentExpressionValue(exprNode ast.Expression) (uint64, error) {
	if exprNode.Value == nil {
		return 0, errors.New("expression argument value is nil")
	}

	width := aa.addressWidth()

	var (
		value any
		err   error
	)

	if exprNode.Value.IsEvaluatedAtAddressAssign() {
		value, err = exprNode.Value.EvaluateAtProgramCounter(aa.currentScope, width, aa.programCounter)
	} else {
		value, err = exprNode.Value.Evaluate(aa.currentScope, width)
	}

	if err != nil {
		return 0, fmt.Errorf("evaluating expression argument: %w", err)
	}

	switch v := value.(type) {
	case int64:
		if v < 0 {
			return 0, fmt.Errorf("expression result %d is negative", v)
		}
		return uint64(v), nil

	case uint64:
		return v, nil
	default:
		return 0, fmt.Errorf("unexpected expression result type %T", value)
	}
}

func (aa *addressAssign[T]) addressWidth() int {
	if aa.arch == nil {
		return 16
	}
	return aa.arch.AddressWidth()
}

// assignAddressesStep assigns an address for every node in each scope.
func assignAddressesStep[T any](_ context.Context, asm *Assembler[T]) error {
	var err error
	aa := addressAssign[T]{
		arch:         asm.cfg.Arch,
		currentScope: asm.fileScope,
	}

	// The end address of the last segment in each memory area.
	memoryEnds := map[string]segmentEnd{}

	for _, seg := range asm.layoutOrder() {
		aa.programCounter, err = segmentStartAddress(seg, memoryEnds)
		if err != nil {
			return err
		}

		for _, node := range seg.nodes {
			if err := assignNodeAddress(&aa, node); err != nil {
				return err
			}
			// The addresses of an enum block are not in the memory area.
			if aa.enumActive {
				continue
			}
			if aa.programCounter < seg.config.Memory.Start ||
				aa.programCounter-seg.config.Memory.Start > seg.config.Memory.Size {

				return fmt.Errorf("segment %q exceeds memory %q size %d at $%x",
					seg.config.SegmentName, seg.config.Memory.Name,
					seg.config.Memory.Size, aa.programCounter)
			}
		}

		memoryEnds[seg.config.Memory.Name] = segmentEnd{
			name:    seg.config.SegmentName,
			address: aa.programCounter,
		}
	}

	return nil
}

// assignNodeAddress assigns the address of a node and moves the program counter.
func assignNodeAddress[T any](aa *addressAssign[T], node ast.Node) error {
	var err error

	switch n := node.(type) {
	case ast.Base:
		aa.programCounter, err = assignBaseAddress(n)

	case ast.Configuration:

	case ast.Enum:
		aa.programCounter, err = assignEnumAddress(aa, n)

	case ast.EnumEnd:
		aa.programCounter, err = assignEnumEndAddress(aa)

	case *data:
		aa.programCounter, err = assignDataAddress(*aa, n)

	case *instruction:
		aa.programCounter, err = aa.arch.AssignInstructionAddress(aa, n)

	case scopeChange:
		aa.currentScope = n.scope

	case *symbol:
		err = assignSymbolAddress(*aa, n)

	case *variable:
		aa.programCounter, err = assignVariableAddress(*aa, n)

	default:
		return fmt.Errorf("unsupported node type %T", n)
	}

	return err
}

// segmentStartAddress returns the start address of a segment. A segment
// without a fixed start follows the previous segment of its memory area and
// moves up to its alignment. A fixed start before the end of the previous
// segment, or not on the alignment, is an error.
func segmentStartAddress(seg *segment, memoryEnds map[string]segmentEnd) (uint64, error) {
	start := seg.config.SegmentStart
	previous, ok := memoryEnds[seg.config.Memory.Name]
	if ok && previous.address > start {
		if seg.config.StartFixed {
			return 0, fmt.Errorf("segment %q at $%x overlaps segment %q that ends at $%x",
				seg.config.SegmentName, start, previous.name, previous.address)
		}
		start = previous.address
	}

	align := seg.config.Align
	if align <= 1 || start%align == 0 {
		return start, nil
	}
	if seg.config.StartFixed {
		return 0, fmt.Errorf("segment %q start $%x is not aligned to $%x",
			seg.config.SegmentName, start, align)
	}

	return start + align - start%align, nil
}

// parseReferenceOffset splits a reference name into a base symbol name and
// an integer offset. It handles names like "symbol+8" or "symbol-3".
// If no offset is present, offset is 0.
func parseReferenceOffset(name string) (string, int64) {
	if idx := strings.LastIndexAny(name, "+-"); idx > 0 {
		offsetStr := name[idx:]
		if n, err := strconv.ParseInt(offsetStr, 10, 64); err == nil {
			return name[:idx], n
		}
	}

	return name, 0
}

func applyInt64Offset(base, offset int64) (int64, error) {
	if (offset > 0 && base > math.MaxInt64-offset) ||
		(offset < 0 && base < math.MinInt64-offset) {

		return 0, fmt.Errorf("offset overflow for base %d and offset %d", base, offset)
	}

	return base + offset, nil
}

func applyUint64Offset(base uint64, offset int64) (uint64, error) {
	if offset >= 0 {
		delta := uint64(offset)
		if base > math.MaxUint64-delta {
			return 0, fmt.Errorf("offset overflow for base %d and offset %d", base, offset)
		}
		return base + delta, nil
	}

	delta := uint64(-offset)
	if base < delta {
		return 0, fmt.Errorf("offset underflow for base %d and offset %d", base, offset)
	}

	return base - delta, nil
}

func assignDataAddress[T any](aa addressAssign[T], d *data) (uint64, error) {
	if d.size.IsEvaluatedAtAddressAssign() {
		_, err := d.size.EvaluateAtProgramCounter(aa.currentScope, d.width, aa.programCounter)
		if err != nil {
			return 0, fmt.Errorf("evaluating data size at program counter: %w", err)
		}
		if err := scaleFillSize(d); err != nil {
			return 0, err
		}
	}

	d.address = aa.programCounter
	size, err := d.size.IntValue()
	if err != nil {
		return 0, fmt.Errorf("getting data node size: %w", err)
	}
	aa.programCounter += uint64(size)

	return aa.programCounter, nil
}

// scaleFillSize converts the item count of a storage directive to a byte count.
// updateDataSize does this for a count that does not use the program counter.
func scaleFillSize(d *data) error {
	if !d.fill || d.width <= 1 {
		return nil
	}

	count, err := d.size.IntValue()
	if err != nil {
		return fmt.Errorf("getting data node size: %w", err)
	}
	width := int64(d.width)
	if count > math.MaxInt64/width || count < math.MinInt64/width {
		return fmt.Errorf("data fill count %d with item width %d overflows the size", count, d.width)
	}
	d.size.SetValue(count * width)

	return nil
}

func assignVariableAddress[T any](aa addressAssign[T], v *variable) (uint64, error) {
	if v.v.Size < 0 {
		return 0, fmt.Errorf("reservation size %d is negative", v.v.Size)
	}
	size := uint64(v.v.Size)
	if size > math.MaxUint64-aa.programCounter {
		return 0, fmt.Errorf("reservation of %d bytes at $%x overflows the address", size, aa.programCounter)
	}
	end := aa.programCounter + size
	width := aa.arch.AddressWidth()
	if width <= 0 || width > 64 {
		return 0, fmt.Errorf("reservation address width %d is not supported", width)
	}
	if width < 64 && end > uint64(1)<<width {
		return 0, fmt.Errorf("reservation of %d bytes at $%x exceeds the %d-bit address space",
			size, aa.programCounter, width)
	}

	v.address = aa.programCounter

	return end, nil
}

func assignBaseAddress(b ast.Base) (uint64, error) {
	i, err := b.Address.IntValue()
	if err != nil {
		return 0, fmt.Errorf("getting base node address: %w", err)
	}
	return uint64(i), nil
}

func assignSymbolAddress[T any](aa addressAssign[T], sym *symbol) error {
	sym.SetAddress(aa.programCounter)
	exp := sym.Expression()
	if exp != nil && exp.IsEvaluatedAtAddressAssign() {
		_, err := exp.EvaluateAtProgramCounter(aa.currentScope, aa.arch.AddressWidth(), aa.programCounter)
		if err != nil {
			return fmt.Errorf("evaluating data size at program counter: %w", err)
		}
	}

	return nil
}

func assignEnumAddress[T any](aa *addressAssign[T], e ast.Enum) (uint64, error) {
	if aa.enumActive {
		return 0, errors.New("invalid enum inside enum context")
	}

	aa.enumBackupProgramCounter = aa.programCounter
	aa.enumActive = true

	pc, err := e.Address.IntValue()
	if err != nil {
		return 0, fmt.Errorf("getting enum address: %w", err)
	}
	return uint64(pc), nil
}

func assignEnumEndAddress[T any](aa *addressAssign[T]) (uint64, error) {
	if !aa.enumActive {
		return 0, errors.New("enum end outside of enum context")
	}

	aa.enumActive = false

	return aa.enumBackupProgramCounter, nil
}
