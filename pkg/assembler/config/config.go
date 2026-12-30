// Package config provides the assembler configuration.
package config

import (
	"github.com/retroenv/retroasm/pkg/arch"
)

// Config defines an assembler config.
type Config[T any] struct {
	Arch              arch.Architecture[T]
	CompatibilityMode CompatibilityMode

	Segments        map[string]*Segment
	SegmentsOrdered []*Segment
	// MemoryOrdered has the memory areas in the order of the configuration.
	// The output has the memory areas in this order. If it is empty, the
	// output has the memory areas in the order of the segments.
	MemoryOrdered []*Memory
}

// OutputFile is the file name of a memory area that is in the output file.
const OutputFile = "%O"

// Memory contains the basic configuration for a memory segment.
type Memory struct {
	Name string

	Start uint64
	Size  uint64

	// Typ is the type attribute: ro, rw, bss, or zp. It does not change the
	// output.
	Typ string
	// File is OutputFile for a memory area in the output file. An empty name
	// means that the memory area is not in an output file, for example RAM.
	File string

	Fill      bool
	FillValue byte

	// Bank is the value of the ca65 bank attribute. HasBank is false when the
	// area has no bank attribute.
	Bank    uint64
	HasBank bool
}

// Segment contains the extended configuration for a memory segment.
type Segment struct {
	Memory

	SegmentName  string
	SegmentStart uint64
	// StartFixed is true if the configuration sets the segment start. A segment
	// without a fixed start follows the previous segment of its memory area.
	StartFixed bool

	// Offset is the start of the segment relative to the start of its memory
	// area. The configuration sets the start from it.
	Offset uint64
	// Align is the alignment of the segment start. A value of 0 or 1 does
	// not align.
	Align uint64

	// Optional is the optional attribute. The assembler accepts a segment
	// that the source does not use also if it is not optional.
	Optional bool
}
