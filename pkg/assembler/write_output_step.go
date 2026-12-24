package assembler

import (
	"context"
	"fmt"
	"io"

	"github.com/retroenv/retroasm/pkg/assembler/config"
	"github.com/retroenv/retroasm/pkg/parser/ast"
)

// writeOutputStep writes the filled memory segments to the output stream.
func writeOutputStep[T any](_ context.Context, asm *Assembler[T]) error {
	memories, err := writeSegmentsToMemory(asm.cfg.SegmentsOrdered, asm.segments)
	if err != nil {
		return fmt.Errorf("writing segments to memory: %w", err)
	}

	if len(asm.cfg.MemoryOrdered) > 0 {
		return writeMemoriesInOrder(asm.writer, asm.cfg.MemoryOrdered, memories)
	}

	for _, segOrdered := range asm.cfg.SegmentsOrdered {
		seg, ok := asm.segments[segOrdered.SegmentName]
		if !ok {
			continue
		}

		memName := seg.config.Memory.Name
		mem, ok := memories[memName]
		if !ok {
			// has already been processed due to reference from another segment
			continue
		}

		_, err = asm.writer.Write(mem.data)
		if err != nil {
			return fmt.Errorf("writing fill data to output: %w", err)
		}

		delete(memories, memName)
	}

	return nil
}

// writeMemoriesInOrder writes the memory areas in the order of the
// configuration. A memory area that no used segment has is written only if
// it is filled. A memory area that is not in the output file is not written.
func writeMemoriesInOrder(writer io.Writer, ordered []*config.Memory, memories map[string]*memory) error {
	for _, cfg := range ordered {
		if cfg.File != config.OutputFile {
			continue
		}

		mem, ok := memories[cfg.Name]
		if !ok {
			if !cfg.Fill {
				continue
			}

			var err error
			mem, err = newMemory(*cfg)
			if err != nil {
				return fmt.Errorf("memory %q: %w", cfg.Name, err)
			}
		}

		if _, err := writer.Write(mem.data); err != nil {
			return fmt.Errorf("writing memory %q to output: %w", cfg.Name, err)
		}
	}

	return nil
}

func writeSegmentsToMemory(configSegmentsOrdered []*config.Segment,
	segments map[string]*segment) (map[string]*memory, error) {

	memories := map[string]*memory{}

	for _, segOrdered := range configSegmentsOrdered {
		seg, ok := segments[segOrdered.SegmentName]
		if !ok {
			continue
		}

		memName := seg.config.Memory.Name
		mem, ok := memories[memName]
		if !ok {
			var err error
			mem, err = newMemory(seg.config.Memory)
			if err != nil {
				return nil, fmt.Errorf("memory %q: %w", memName, err)
			}
			memories[memName] = mem
		}

		if err := writeSegmentNodes(mem, seg.nodes); err != nil {
			return nil, fmt.Errorf("memory %q: %w", memName, err)
		}
	}

	return memories, nil
}

// writeSegmentNodes writes the data and instruction bytes of a segment to the
// memory. An enum block reserves addresses, for example for variables in RAM.
// Its data has no output.
func writeSegmentNodes(mem *memory, nodes []ast.Node) error {
	enumDepth := 0
	for _, node := range nodes {
		switch n := node.(type) {
		case ast.Enum:
			enumDepth++

		case ast.EnumEnd:
			enumDepth--

		case *data:
			if enumDepth > 0 {
				continue
			}

			offset := n.address
			for _, val := range n.values {
				b, ok := val.([]byte)
				if !ok {
					return fmt.Errorf("unsupported node value type %T", val)
				}
				if err := mem.write(b, offset); err != nil {
					return err
				}
				offset += uint64(len(b))
			}

		case *instruction:
			if enumDepth > 0 {
				continue
			}

			if err := mem.write(n.opcodes, n.address); err != nil {
				return err
			}
		}
	}

	return nil
}
