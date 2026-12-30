package config

import (
	"bytes"
	"testing"

	"github.com/retroenv/retrogolib/arch/cpu/cpu6502"
	"github.com/retroenv/retrogolib/assert"
)

var ca65Config = []byte(`
  # Start of memory section
MEMORY
{
    BANK_0: start = $8000, size = $4000, type = ro, fill = yes, fillval = $FF;
	RAM1: 
		start $0800
		size $9800;
}

SEGMENTS {
	CODE:   load = BANK_0, type = ro;
	DATA:   load = RAM1, type = rw;
	BSS:    load = RAM1, type = bss, define = yes;
}
`)

func TestConfigReadCa65Config(t *testing.T) {
	reader := bytes.NewReader(ca65Config)
	var cfg Config[*cpu6502.Instruction]
	assert.NoError(t, cfg.ReadCa65Config(reader))
}

func TestConfigReadCa65Config_SegmentOffset(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		input := []byte(`
MEMORY { ROM: start = $8000, size = $4000, type = ro; }
SEGMENTS { CODE: load = ROM, type = ro, offset = $100; }
`)
		var cfg Config[*cpu6502.Instruction]
		assert.NoError(t, cfg.ReadCa65Config(bytes.NewReader(input)))
		assert.Equal(t, uint64(0x100), cfg.Segments["CODE"].Offset)
	})

	t.Run("invalid", func(t *testing.T) {
		input := []byte(`
MEMORY { ROM: start = $8000, size = $4000, type = ro; }
SEGMENTS { CODE: load = ROM, type = ro, offset = xyz; }
`)
		var cfg Config[*cpu6502.Instruction]
		assert.Error(t, cfg.ReadCa65Config(bytes.NewReader(input)))
	})
}

func TestConfigReadCa65Config_SecondReadReplacesSegments(t *testing.T) {
	var cfg Config[*cpu6502.Instruction]
	for range 2 {
		assert.NoError(t, cfg.ReadCa65Config(bytes.NewReader(ca65Config)))
	}

	// The 3 configured segments and the implicit STARTUP segment.
	assert.Len(t, cfg.Segments, 4)
	assert.Len(t, cfg.SegmentsOrdered, 4)
}

func TestConfigReadCa65Config_DefinedStartupSegment(t *testing.T) {
	input := []byte(`
MEMORY { ROM: start = $8000, size = $4000, type = ro; }
SEGMENTS { STARTUP: load = ROM, type = ro; }
`)
	var cfg Config[*cpu6502.Instruction]
	assert.NoError(t, cfg.ReadCa65Config(bytes.NewReader(input)))

	assert.Len(t, cfg.SegmentsOrdered, 1)
	assert.Equal(t, uint64(0x4000), cfg.Segments["STARTUP"].Size)
}

func TestConfigReadCa65ConfigRejectsUnappliedSettings(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		expectedErr string
	}{
		{
			name:        "second memory section",
			input:       "MEMORY { A: start = 0, size = 1; }\nMEMORY { B: start = 1, size = 1; }\nSEGMENTS { CODE: load = A; }\n",
			expectedErr: "more than one MEMORY section",
		},
		{
			name:        "second segments section",
			input:       "MEMORY { A: start = 0, size = 1; }\nSEGMENTS { CODE: load = A; }\nSEGMENTS { DATA: load = A; }\n",
			expectedErr: "more than one SEGMENTS section",
		},
		{
			name:        "run attribute",
			input:       "MEMORY { A: start = 0, size = 1; }\nSEGMENTS { CODE: load = A, run = A; }\n",
			expectedErr: "the run attribute is not supported",
		},
		{
			name:        "start and offset",
			input:       "MEMORY { A: start = 0, size = 8; }\nSEGMENTS { CODE: load = A, start = 1, offset = 1; }\n",
			expectedErr: "cannot set both start and offset",
		},
		{
			name:        "offset outside memory area",
			input:       "MEMORY { A: start = 0, size = 8; }\nSEGMENTS { CODE: load = A, offset = 8; }\n",
			expectedErr: "outside the memory area size",
		},
		{
			name:        "other output file",
			input:       "MEMORY { A: start = 0, size = 1, file = \"other.bin\"; }\nSEGMENTS { CODE: load = A; }\n",
			expectedErr: "output file 'other.bin' is not supported",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cfg Config[*cpu6502.Instruction]
			err := cfg.ReadCa65Config(bytes.NewReader([]byte(tt.input)))
			assert.ErrorContains(t, err, tt.expectedErr)
		})
	}
}

func TestConfigReadCa65ConfigMemoryOrder(t *testing.T) {
	input := "MEMORY { B: start = 1, size = 1; A: start = 0, size = 1, file = \"\"; }\nSEGMENTS { CODE: load = A; }\n"
	var cfg Config[*cpu6502.Instruction]
	assert.NoError(t, cfg.ReadCa65Config(bytes.NewReader([]byte(input))))

	assert.Len(t, cfg.MemoryOrdered, 2)
	assert.Equal(t, "B", cfg.MemoryOrdered[0].Name)
	assert.Equal(t, OutputFile, cfg.MemoryOrdered[0].File)
	assert.Equal(t, "A", cfg.MemoryOrdered[1].Name)
	assert.Equal(t, "", cfg.MemoryOrdered[1].File)
}

func TestConfigReadCa65ConfigAttributeValues(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		expectedErr string
	}{
		{
			name:        "unknown type",
			input:       "MEMORY { A: start = 0, size = 1, type = xx; }\nSEGMENTS { CODE: load = A; }\n",
			expectedErr: "unsupported type value 'xx'",
		},
		{
			name:        "unknown segment key",
			input:       "MEMORY { A: start = 0, size = 1; }\nSEGMENTS { CODE: load = A, color = red; }\n",
			expectedErr: "unsupported segment key 'color'",
		},
		{
			name:        "features section",
			input:       "MEMORY { A: start = 0, size = 1; }\nSEGMENTS { CODE: load = A; }\nFEATURES { }\n",
			expectedErr: "unsupported identifier 'FEATURES'",
		},
		{
			name:  "accepted attributes",
			input: "MEMORY { A: start = 0, size = 1, type = rw; }\nSEGMENTS { CODE: load = A, type = bss, define = yes, optional = yes; }\n",
		},
		{
			name:  "type in upper case",
			input: "MEMORY { A: start = 0, size = 1, type = RO; }\nSEGMENTS { CODE: load = A, type = Rw; }\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cfg Config[*cpu6502.Instruction]
			err := cfg.ReadCa65Config(bytes.NewReader([]byte(tt.input)))
			if tt.expectedErr == "" {
				assert.NoError(t, err)
				return
			}
			assert.ErrorContains(t, err, tt.expectedErr)
		})
	}
}

func TestConfigReadCa65Config_MemoryBank(t *testing.T) {
	input := []byte(`
MEMORY {
	FIXED: start = $8000, size = $4000;
	BANK0: start = $c000, size = $1000, bank = 0;
	BANK1: start = $c000, size = $1000, bank = $11;
}
SEGMENTS { CODE: load = FIXED; COLD0: load = BANK0; COLD1: load = BANK1; }
`)
	var cfg Config[*cpu6502.Instruction]
	assert.NoError(t, cfg.ReadCa65Config(bytes.NewReader(input)))
	assert.False(t, cfg.Segments["CODE"].HasBank)
	assert.True(t, cfg.Segments["COLD0"].HasBank)
	assert.Equal(t, uint64(0), cfg.Segments["COLD0"].Bank)
	assert.True(t, cfg.Segments["COLD1"].HasBank)
	assert.Equal(t, uint64(0x11), cfg.Segments["COLD1"].Bank)

	invalid := []byte("MEMORY { BANK0: start = $c000, size = $1000, bank = x; }\nSEGMENTS { CODE: load = BANK0; }\n")
	assert.Error(t, cfg.ReadCa65Config(bytes.NewReader(invalid)))
}
