package assembler

import (
	"testing"

	asmcpu6502 "github.com/retroenv/retroasm/pkg/arch/cpu6502"
	"github.com/retroenv/retroasm/pkg/assembler/config"
	"github.com/retroenv/retrogolib/assert"
)

func TestAssemblerByteSelectorGroup(t *testing.T) {
	const memoryConfig = "MEMORY { PRG: start = $8000, size = $100; }\nSEGMENTS { CODE: load = PRG; }\n"

	tests := []struct {
		name     string
		code     string
		expected []byte
	}{
		{
			name:     "low byte of a group",
			code:     "l = 1\n.byte <(l+2*3)",
			expected: []byte{0x07},
		},
		{
			name:     "high byte of a group",
			code:     "l = $1234\n.byte >(l+$100)",
			expected: []byte{0x13},
		},
		{
			name:     "bank byte of a group",
			code:     ".byte ^($123456+1)",
			expected: []byte{0x12},
		},
		{
			name:     "selector inside a group",
			code:     "l = $1234\n.byte <(>l)",
			expected: []byte{0x12},
		},
		{
			name:     "nested groups",
			code:     "l = $1234\n.byte >((l+1)*2)",
			expected: []byte{0x24},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := asmcpu6502.New()
			cfg.CompatibilityMode = config.CompatCa65
			b, err := assembleText(t, cfg, memoryConfig, tt.code)
			assert.NoError(t, err)
			assert.Equal(t, tt.expected, b)
		})
	}
}
