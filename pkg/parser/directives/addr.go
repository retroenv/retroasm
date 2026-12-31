package directives

import (
	"fmt"

	"github.com/retroenv/retroasm/pkg/arch"
	"github.com/retroenv/retroasm/pkg/parser/ast"
)

// Addr parses an .addr directive for full address data.
func Addr(p arch.Parser) (ast.Node, error) {
	return createAddressData(p, ast.FullAddress, arch.AddressBytes(p.AddressWidth()))
}

// AddrHigh parses a .dh directive for high address byte data.
func AddrHigh(p arch.Parser) (ast.Node, error) {
	return createAddressData(p, ast.HighAddressByte, arch.AddressBytes(p.AddressWidth()))
}

// AddrLow parses a .dl directive for low address byte data.
func AddrLow(p arch.Parser) (ast.Node, error) {
	return createAddressData(p, ast.LowAddressByte, arch.AddressBytes(p.AddressWidth()))
}

func createAddressData(p arch.Parser, refType ast.ReferenceType, width int) (ast.Data, error) {
	if p.NextToken(2).Type.IsTerminator() {
		return ast.Data{}, errMissingParameter
	}

	data := ast.NewData(ast.AddressType, width)
	data.ReferenceType = refType

	p.AdvanceReadPosition(1)
	values, err := readDataValueExpressions(p)
	if err != nil {
		return ast.Data{}, fmt.Errorf("reading address values: %w", err)
	}
	data.Values = values

	return data, nil
}
