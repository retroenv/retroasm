// Package directives contains assembler directives parser.
//
// This package implements parsing for assembly directives (commands starting with '.')
// that control the assembler behavior. Supported directive categories include:
//   - Data: .byte, .word, .db, .dw (data definition)
//   - Storage: .dsb, .dsw, .res (reserved space)
//   - Organization: .org, .base, .align, .pad (memory layout)
//   - Conditionals: .if/.else/.endif, .ifdef/.ifndef (conditional assembly)
//   - Macros: .macro/.endm, .rept/.endr (code generation)
//   - Includes: .include, .incbin (file inclusion)
//   - Configuration: .segment, .bank, .setcpu (assembler settings)
//
// BuildHandlers provides the dispatch mechanism for directive-specific parsing.
// Each handler receives a parser instance and returns the corresponding AST node.
package directives

import (
	"errors"
	"maps"

	"github.com/retroenv/retroasm/pkg/arch"
	"github.com/retroenv/retroasm/pkg/assembler/config"
	"github.com/retroenv/retroasm/pkg/parser/ast"
	"github.com/retroenv/retrogolib/set"
)

var (
	errMissingParameter    = errors.New("missing parameter")
	errSingleValue         = errors.New("only one value is possible")
	errUnexpectedParameter = errors.New("unexpected parameter")
)

// Handler defines a handler for an assembler directive.
type Handler func(arch.Parser) (ast.Node, error)

// BuildHandlers returns an independent directive handler map for a compatibility mode.
func BuildHandlers(mode config.CompatibilityMode) map[string]Handler {
	handlers := baseHandlers()
	if mode == config.CompatX816 {
		// Apply the dialect overlay to a fresh map so remapped spellings such as
		// .dl cannot change the defaults used by other parser instances.
		maps.Copy(handlers, x816Handlers())
	}

	return handlers
}

var directiveBinaryIncludes = set.NewFromSlice([]string{
	"bin",    // asm6
	"incbin", // asm6
})

// SetCPU skips the .setcpu directive as it is not currently used.
//
//nolint:nilnil // directive is intentionally ignored
func SetCPU(p arch.Parser) (ast.Node, error) {
	p.AdvanceReadPosition(2)
	return nil, nil
}

// NoOp consumes a directive without producing an AST node.
//
//nolint:nilnil // directive is intentionally ignored
func NoOp(p arch.Parser) (ast.Node, error) {
	for {
		p.AdvanceReadPosition(1)
		if p.NextToken(0).Type.IsTerminator() {
			return nil, nil
		}
	}
}

func baseHandlers() map[string]Handler {
	return map[string]Handler{
		"addr":       Addr,
		"align":      Align, // asm6
		"bank":       Bank,
		"base":       Base,
		"bin":        Include, // asm6
		"byt":        Data,
		"byte":       Data, // asm6
		"db":         Data, // asm6
		"dc":         MotorolaData,
		"dcb":        Data,     // asm6
		"dcw":        Data,     // asm6
		"dh":         AddrHigh, // asm6
		"dl":         AddrLow,  // asm6
		"dsb":        DataStorage,
		"dsw":        DataStorage,
		"dw":         Data,   // asm6
		"else":       Else,   // asm6
		"elseif":     Elseif, // asm6
		"endif":      Endif,  // asm6
		"ende":       Ende,   // asm6
		"endproc":    EndProc,
		"endr":       Endr,      // asm6
		"enum":       Enum,      // asm6
		"error":      Error,     // asm6
		"fillvalue":  FillValue, // asm6
		"hex":        Hex,       // asm6
		"if":         If,        // asm6
		"ifdef":      Ifdef,     // asm6
		"ifndef":     Ifndef,    // asm6
		"incbin":     Include,   // asm6
		"include":    Include,   // asm6
		"incsrc":     Include,   // asm6
		"inesbat":    NesasmConfig,
		"ineschr":    NesasmConfig,
		"inesmap":    NesasmConfig,
		"inesmir":    NesasmConfig,
		"inesprg":    NesasmConfig,
		"inessubmap": NesasmConfig,
		"macro":      Macro,   // asm6
		"org":        Base,    // asm6
		"pad":        Padding, // asm6
		"proc":       Proc,
		"rept":       Rept, // asm6
		"res":        Res,
		"rsset":      NesasmOffsetCounter,
		"segment":    Segment,
		"setcpu":     SetCPU,
		"word":       Data, // asm6
	}
}
