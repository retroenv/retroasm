package cpu6502_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	asm6502 "github.com/retroenv/retroasm/pkg/arch/cpu6502"
	"github.com/retroenv/retroasm/pkg/assembler"
	"github.com/retroenv/retroasm/pkg/assembler/config"
	"github.com/retroenv/retrogolib/arch/cpu/cpu6502"
	"github.com/retroenv/retrogolib/assert"
)

// ca65Origin is the load address of the code for both assemblers.
const ca65Origin = 0x0800

// TestOfficialFormsMatchCA65 assembles each official 6502 opcode form with
// retroasm and with ca65 and ld65, and compares the bytes. The test skips
// when ca65 or ld65 is not on PATH.
func TestOfficialFormsMatchCA65(t *testing.T) {
	t.Parallel()
	for _, tool := range []string{"ca65", "ld65"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
	}

	source, forms := officialFormSource(t)
	assert.Equal(t, 151, forms)

	got, err := assembleRetroasm(t, source)
	assert.NoError(t, err)
	want := assembleCA65(t, source)
	assert.Equal(t, want, got)
}

// officialFormSource returns one line for each official opcode form and the
// number of forms. A branch is written once forward and once backward.
func officialFormSource(t *testing.T) (string, int) {
	t.Helper()

	var source strings.Builder
	forms := 0
	for code, opcode := range cpu6502.Opcodes {
		instruction := opcode.Instruction
		if instruction == nil || instruction.Unofficial {
			continue
		}
		forms++
		name := instruction.Name
		switch opcode.Addressing {
		case cpu6502.ImpliedAddressing:
			fmt.Fprintf(&source, "%s\n", name)
		case cpu6502.AccumulatorAddressing:
			fmt.Fprintf(&source, "%s a\n", name)
		case cpu6502.ImmediateAddressing:
			fmt.Fprintf(&source, "%s #$5a\n", name)
		case cpu6502.ZeroPageAddressing:
			fmt.Fprintf(&source, "%s $12\n", name)
		case cpu6502.ZeroPageXAddressing:
			fmt.Fprintf(&source, "%s $12,x\n", name)
		case cpu6502.ZeroPageYAddressing:
			fmt.Fprintf(&source, "%s $12,y\n", name)
		case cpu6502.AbsoluteAddressing:
			fmt.Fprintf(&source, "%s $1234\n", name)
		case cpu6502.AbsoluteXAddressing:
			fmt.Fprintf(&source, "%s $1234,x\n", name)
		case cpu6502.AbsoluteYAddressing:
			fmt.Fprintf(&source, "%s $1234,y\n", name)
		case cpu6502.IndirectAddressing:
			fmt.Fprintf(&source, "%s ($1234)\n", name)
		case cpu6502.IndirectXAddressing:
			fmt.Fprintf(&source, "%s ($12,x)\n", name)
		case cpu6502.IndirectYAddressing:
			fmt.Fprintf(&source, "%s ($12),y\n", name)

		case cpu6502.RelativeAddressing:
			fmt.Fprintf(&source, "back%02x:\nnop\n%s back%02x\n%s ahead%02x\nnop\nahead%02x:\n",
				code, name, code, name, code, code)

		default:
			t.Fatalf("opcode $%02x has addressing mode %d with no test operand", code, opcode.Addressing)
		}
	}

	return source.String(), forms
}

func assembleRetroasm(t *testing.T, source string) ([]byte, error) {
	t.Helper()

	cfg := asm6502.New()
	segment := &config.Segment{
		Memory: config.Memory{
			Name:  "CODE",
			Start: ca65Origin,
			Size:  0x10000 - ca65Origin,
		},
		SegmentName:  "CODE",
		SegmentStart: ca65Origin,
	}
	cfg.Segments = map[string]*config.Segment{"CODE": segment}
	cfg.SegmentsOrdered = []*config.Segment{segment}

	var binary bytes.Buffer
	asm := assembler.New(cfg, &binary)
	if err := asm.Process(t.Context(), strings.NewReader(".segment \"CODE\"\n"+source)); err != nil {
		return nil, err //nolint:wrapcheck // test helper returns the assembler error
	}

	return binary.Bytes(), nil
}

func assembleCA65(t *testing.T, source string) []byte {
	t.Helper()

	folder := t.TempDir()
	asmPath := filepath.Join(folder, "forms.s")
	objPath := filepath.Join(folder, "forms.o")
	cfgPath := filepath.Join(folder, "forms.cfg")
	binPath := filepath.Join(folder, "forms.bin")
	linkerConfig := fmt.Sprintf("MEMORY { RAM: start = $%04X, size = $%04X, file = %%O; }\n"+
		"SEGMENTS { CODE: load = RAM, type = rw; }\n", ca65Origin, 0x10000-ca65Origin)
	assert.NoError(t, os.WriteFile(asmPath, []byte(".setcpu \"6502\"\n.segment \"CODE\"\n"+source), 0o600))
	assert.NoError(t, os.WriteFile(cfgPath, []byte(linkerConfig), 0o600))

	output, err := exec.CommandContext(t.Context(), "ca65", "-o", objPath, asmPath).CombinedOutput()
	assert.NoError(t, err, "%s", output)
	output, err = exec.CommandContext(t.Context(), "ld65", "-C", cfgPath, "-o", binPath, objPath).CombinedOutput()
	assert.NoError(t, err, "%s", output)
	binary, err := os.ReadFile(binPath)
	assert.NoError(t, err)

	return binary
}
