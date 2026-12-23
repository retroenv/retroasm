// Package config provides the assembler configuration.
package config

import (
	"github.com/retroenv/retroasm/pkg/arch"
)

// Config defines an assembler config.
type Config[T any] struct {
	Arch              arch.Architecture[T]
	CompatibilityMode CompatibilityMode
	Segments          map[string]*Segment
	SegmentsOrdered   []*Segment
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
	// File is OutputFile or empty. The reader rejects all other names.
	File string

	Fill      bool
	FillValue byte
}

// Segment contains the extended configuration for a memory segment.
type Segment struct {
	Memory

	SegmentName  string
	SegmentStart uint64

	Offset uint64 // TODO: support
	Align  uint64 // TODO: support

	// Optional is the optional attribute. The assembler accepts a segment
	// that the source does not use also if it is not optional.
	Optional bool
}
