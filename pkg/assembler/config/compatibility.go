// Package config provides the assembler configuration.

package config

import (
	"errors"
	"fmt"
	"strings"

	"github.com/retroenv/retroasm/pkg/lexer"
)

// ErrInvalidCompatibilityMode indicates an unrecognized compatibility mode string.
var ErrInvalidCompatibilityMode = errors.New("invalid compatibility mode")

// CompatibilityMode selects the input syntax variant for the assembler.
type CompatibilityMode int

const (
	CompatDefault CompatibilityMode = iota // current behavior (asm6/ca65 hybrid)
	CompatAsm6                             // asm6 / asm6f
	CompatCa65                             // cc65 toolchain assembler
	CompatNesasm                           // NESASM (MagicKit)
	CompatX816                             // x816 assembler (65816/6502)
)

var compatNames = map[CompatibilityMode]string{
	CompatAsm6:    "asm6",
	CompatCa65:    "ca65",
	CompatDefault: "default",
	CompatNesasm:  "nesasm",
	CompatX816:    "x816",
}

var compatFromString = map[string]CompatibilityMode{
	"asm6":    CompatAsm6,
	"ca65":    CompatCa65,
	"default": CompatDefault,
	"nesasm":  CompatNesasm,
	"x816":    CompatX816,
}

// String returns the string representation of the compatibility mode.
func (m CompatibilityMode) String() string {
	if s, ok := compatNames[m]; ok {
		return s
	}
	return fmt.Sprintf("CompatibilityMode(%d)", int(m))
}

// AnonymousLabels returns whether this mode supports +/- anonymous labels.
func (m CompatibilityMode) AnonymousLabels() bool {
	return m == CompatX816 || m == CompatAsm6
}

// AsteriskProgramCounter returns whether this mode accepts * as a program counter reference.
func (m CompatibilityMode) AsteriskProgramCounter() bool {
	return m == CompatX816 || m == CompatCa65 || m == CompatNesasm
}

// BankByteOperator returns whether this mode supports ^ as bank byte (bits 16-23) operator.
func (m CompatibilityMode) BankByteOperator() bool {
	return m == CompatX816 || m == CompatCa65
}

// BlockComments returns the comment blocks of this mode for the lexer.
// x816 mode skips the text from .comment through the next .end.
func (m CompatibilityMode) BlockComments() []lexer.BlockComment {
	if m != CompatX816 {
		return nil
	}

	return []lexer.BlockComment{
		{
			Start: ".comment",
			End:   ".end",
		},
	}
}

// ColonOptionalLabels returns whether this mode treats trailing colons on labels as optional.
func (m CompatibilityMode) ColonOptionalLabels() bool {
	return m == CompatX816 || m == CompatAsm6
}

// DotLocalLabels returns whether this mode supports dot-prefixed local labels (.label).
func (m CompatibilityMode) DotLocalLabels() bool {
	return m == CompatNesasm
}

// LocalLabelScoping returns whether this mode supports @local label scoping between non-local labels.
func (m CompatibilityMode) LocalLabelScoping() bool {
	return m == CompatAsm6 || m == CompatCa65
}

// NesasmMacroSyntax returns whether this mode uses NESASM-style macro syntax (name .macro).
func (m CompatibilityMode) NesasmMacroSyntax() bool {
	return m == CompatNesasm
}

// UnnamedLabels returns whether this mode supports ca65-style unnamed labels (: / :- / :+).
func (m CompatibilityMode) UnnamedLabels() bool {
	return m == CompatCa65
}

// ParseCompatibilityMode parses a string into a CompatibilityMode.
func ParseCompatibilityMode(s string) (CompatibilityMode, error) {
	mode, ok := compatFromString[strings.ToLower(strings.TrimSpace(s))]
	if !ok {
		return CompatDefault, fmt.Errorf("%w: '%s' (supported: default, x816, asm6, ca65, nesasm)", ErrInvalidCompatibilityMode, s)
	}
	return mode, nil
}
