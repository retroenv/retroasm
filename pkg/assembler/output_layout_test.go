package assembler

import (
	"testing"

	"github.com/retroenv/retrogolib/assert"
)

func TestAssemblerOutputLayout(t *testing.T) { //nolint:funlen
	tests := []struct {
		name        string
		config      string
		code        string
		expected    []byte
		expectedErr string
	}{
		{
			name: "memory areas in configuration order",
			config: `
MEMORY { HDR: start = $0, size = $2; PRG: start = $8000, size = $10; }
SEGMENTS { CODE: load = PRG; HEADER: load = HDR; }
`,
			code:     ".segment \"CODE\"\nnop\n.segment \"HEADER\"\n.db 1\n",
			expected: []byte{0x01, 0xea},
		},
		{
			name: "unused filled memory area",
			config: `
MEMORY { HDR: start = $0, size = $2, fill = yes, fillval = $ff; PRG: start = $8000, size = $10; }
SEGMENTS { HEADER: load = HDR; CODE: load = PRG; }
`,
			code:     ".segment \"CODE\"\nnop\n",
			expected: []byte{0xff, 0xff, 0xea},
		},
		{
			name: "memory area without output file",
			config: `
MEMORY { RAM: start = $0, size = $10, file = "", fill = yes; PRG: start = $8000, size = $10; }
SEGMENTS { BSS: load = RAM; CODE: load = PRG; }
`,
			code:     ".segment \"BSS\"\n.db 1\n.segment \"CODE\"\nnop\n",
			expected: []byte{0xea},
		},
		{
			name: "segment offset",
			config: `
MEMORY { PRG: start = $8000, size = $10; }
SEGMENTS { CODE: load = PRG; DATA: load = PRG, offset = $4; }
`,
			code:     ".segment \"CODE\"\nnop\n.segment \"DATA\"\nd: .dw d\n",
			expected: []byte{0xea, 0, 0, 0, 0x04, 0x80},
		},
		{
			name: "segment alignment",
			config: `
MEMORY { PRG: start = $8000, size = $10; }
SEGMENTS { CODE: load = PRG; DATA: load = PRG, align = 4; }
`,
			code:     ".segment \"CODE\"\nnop\n.segment \"DATA\"\nd: .dw d\n",
			expected: []byte{0xea, 0, 0, 0, 0x04, 0x80},
		},
		{
			name: "fixed start not aligned",
			config: `
MEMORY { PRG: start = $8000, size = $10; }
SEGMENTS { CODE: load = PRG, start = $8001, align = 4; }
`,
			code:        ".segment \"CODE\"\nnop\n",
			expectedErr: "is not aligned to $4",
		},
		{
			name: "fixed start in the previous segment",
			config: `
MEMORY { PRG: start = $8000, size = $10; }
SEGMENTS { CODE: load = PRG; DATA: load = PRG, start = $8001; }
`,
			code:        ".segment \"CODE\"\nnop\nnop\n.segment \"DATA\"\n.db 1\n",
			expectedErr: "overlaps segment",
		},
		{
			name: "backward org writes a byte twice",
			config: `
MEMORY { PRG: start = $8000, size = $10; }
SEGMENTS { CODE: load = PRG; }
`,
			code:        ".segment \"CODE\"\n.org $8000\nnop\nnop\n.org $8001\nnop\n",
			expectedErr: "is written twice",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := runAsm6Test(t, tt.config, tt.code)
			if tt.expectedErr != "" {
				assert.ErrorContains(t, err, tt.expectedErr)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.expected, b)
		})
	}
}
