package config

import (
	"testing"

	"github.com/retroenv/retroasm/pkg/lexer"
	"github.com/retroenv/retrogolib/assert"
)

func TestParseCompatibilityMode(t *testing.T) {
	tests := []struct {
		input    string
		expected CompatibilityMode
		wantErr  bool
	}{
		{"default", CompatDefault, false},
		{"x816", CompatX816, false},
		{"asm6", CompatAsm6, false},
		{"ca65", CompatCa65, false},
		{"nesasm", CompatNesasm, false},
		{"X816", CompatX816, false},   // case insensitive
		{"ASM6", CompatAsm6, false},   // case insensitive
		{" ca65 ", CompatCa65, false}, // whitespace trimming
		{"invalid", CompatDefault, true},
		{"", CompatDefault, true},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			mode, err := ParseCompatibilityMode(tt.input)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.expected, mode)
		})
	}
}

func TestCompatibilityMode_String(t *testing.T) {
	tests := []struct {
		mode     CompatibilityMode
		expected string
	}{
		{CompatDefault, "default"},
		{CompatX816, "x816"},
		{CompatAsm6, "asm6"},
		{CompatCa65, "ca65"},
		{CompatNesasm, "nesasm"},
		{CompatibilityMode(99), "CompatibilityMode(99)"},
	}

	for _, tt := range tests {
		assert.Equal(t, tt.expected, tt.mode.String())
	}
}

func TestCompatibilityMode_Features(t *testing.T) {
	t.Run("colon optional labels", func(t *testing.T) {
		assert.False(t, CompatDefault.ColonOptionalLabels())
		assert.True(t, CompatX816.ColonOptionalLabels())
		assert.True(t, CompatAsm6.ColonOptionalLabels())
		assert.False(t, CompatCa65.ColonOptionalLabels())
		assert.False(t, CompatNesasm.ColonOptionalLabels())
	})

	t.Run("anonymous labels", func(t *testing.T) {
		assert.False(t, CompatDefault.AnonymousLabels())
		assert.True(t, CompatX816.AnonymousLabels())
		assert.True(t, CompatAsm6.AnonymousLabels())
		assert.False(t, CompatCa65.AnonymousLabels())
		assert.False(t, CompatNesasm.AnonymousLabels())
	})

	t.Run("asterisk program counter", func(t *testing.T) {
		assert.False(t, CompatDefault.AsteriskProgramCounter())
		assert.True(t, CompatX816.AsteriskProgramCounter())
		assert.False(t, CompatAsm6.AsteriskProgramCounter())
		assert.True(t, CompatCa65.AsteriskProgramCounter())
		assert.True(t, CompatNesasm.AsteriskProgramCounter())
	})

	t.Run("local label scoping", func(t *testing.T) {
		assert.False(t, CompatDefault.LocalLabelScoping())
		assert.False(t, CompatX816.LocalLabelScoping())
		assert.True(t, CompatAsm6.LocalLabelScoping())
		assert.True(t, CompatCa65.LocalLabelScoping())
		assert.False(t, CompatNesasm.LocalLabelScoping())
	})

	t.Run("unnamed labels", func(t *testing.T) {
		assert.False(t, CompatDefault.UnnamedLabels())
		assert.False(t, CompatX816.UnnamedLabels())
		assert.False(t, CompatAsm6.UnnamedLabels())
		assert.True(t, CompatCa65.UnnamedLabels())
		assert.False(t, CompatNesasm.UnnamedLabels())
	})
}

func TestCompatibilityMode_NesasmFeatures(t *testing.T) {
	t.Run("dot local labels", func(t *testing.T) {
		assert.False(t, CompatDefault.DotLocalLabels())
		assert.False(t, CompatX816.DotLocalLabels())
		assert.False(t, CompatAsm6.DotLocalLabels())
		assert.False(t, CompatCa65.DotLocalLabels())
		assert.True(t, CompatNesasm.DotLocalLabels())
	})

	t.Run("nesasm macro syntax", func(t *testing.T) {
		assert.False(t, CompatDefault.NesasmMacroSyntax())
		assert.False(t, CompatX816.NesasmMacroSyntax())
		assert.False(t, CompatAsm6.NesasmMacroSyntax())
		assert.False(t, CompatCa65.NesasmMacroSyntax())
		assert.True(t, CompatNesasm.NesasmMacroSyntax())
	})

	t.Run("bank byte operator", func(t *testing.T) {
		assert.False(t, CompatDefault.BankByteOperator())
		assert.True(t, CompatX816.BankByteOperator())
		assert.False(t, CompatAsm6.BankByteOperator())
		assert.True(t, CompatCa65.BankByteOperator())
		assert.False(t, CompatNesasm.BankByteOperator())
	})
}

func TestCompatibilityModeBlockComments(t *testing.T) {
	assert.Equal(t, []lexer.BlockComment{
		{
			Start: ".comment",
			End:   ".end",
		},
	}, CompatX816.BlockComments())

	for _, mode := range []CompatibilityMode{CompatDefault, CompatAsm6, CompatCa65, CompatNesasm} {
		assert.Len(t, mode.BlockComments(), 0, mode.String())
	}
}
