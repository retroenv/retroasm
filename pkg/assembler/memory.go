package assembler

import (
	"fmt"

	"github.com/retroenv/retroasm/pkg/assembler/config"
)

// maxMemoryBuffer is the largest output buffer of one memory area. A memory
// area can have a larger size, but the filled part and the written addresses
// must be in this limit.
const maxMemoryBuffer = 64 << 20

// memory is a memory segment of the output file.
type memory struct {
	start uint64
	size  uint64
	data  []byte
	// written has one bit for each byte of data that a write set.
	written []uint64
}

// newMemory creates a new memory instance with the given configuration.
func newMemory(cfg config.Memory) (*memory, error) {
	o := &memory{
		start: cfg.Start,
		size:  cfg.Size,
	}

	if cfg.Fill {
		if cfg.Size > maxMemoryBuffer {
			return nil, fmt.Errorf("filled memory area size %d exceeds the maximum of %d bytes",
				cfg.Size, maxMemoryBuffer)
		}

		o.data = make([]byte, cfg.Size)
		for i := range cfg.Size {
			o.data[i] = cfg.FillValue
		}
	}

	return o, nil
}

// write stores bytes at their address relative to the memory area.
func (o *memory) write(data []byte, address uint64) error {
	if address < o.start || address-o.start > o.size || uint64(len(data)) > o.size-(address-o.start) {
		return fmt.Errorf("write of %d bytes at $%x exceeds memory range $%x with size %d",
			len(data), address, o.start, o.size)
	}
	offset := address - o.start
	if offset+uint64(len(data)) > maxMemoryBuffer {
		return fmt.Errorf("write of %d bytes at $%x exceeds the maximum output size of %d bytes",
			len(data), address, maxMemoryBuffer)
	}
	index := int(offset)
	if err := o.markWritten(index, len(data)); err != nil {
		return fmt.Errorf("write of %d bytes at $%x: %w", len(data), address, err)
	}

	extendBuf := index - len(o.data) + len(data)
	if extendBuf > 0 {
		b := make([]byte, extendBuf)
		o.data = append(o.data, b...)
	}

	copy(o.data[index:index+len(data)], data)

	return nil
}

// markWritten records the bytes from index to index+length as written. It
// returns an error if a byte was written before, for example after a
// backward .org.
func (o *memory) markWritten(index, length int) error {
	end := index + length
	if words := (end + 63) / 64; words > len(o.written) {
		o.written = append(o.written, make([]uint64, words-len(o.written))...)
	}

	for i := index; i < end; i++ {
		bit := uint64(1) << (i % 64)
		if o.written[i/64]&bit != 0 {
			return fmt.Errorf("the byte at offset $%x of the memory area is written twice", i)
		}
	}

	for i := index; i < end; i++ {
		o.written[i/64] |= uint64(1) << (i % 64)
	}

	return nil
}
