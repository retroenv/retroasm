package number

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
)

// Sentinel errors for number parsing operations.
var (
	ErrInvalidNumberBaseCombination = errors.New("invalid number base combination")
	ErrInvalidBinaryChar            = errors.New("invalid binary character")
	ErrInvalidHexChar               = errors.New("invalid hex character")
	ErrInvalidNumberChar            = errors.New("invalid number character")
	ErrNumberExceedsWidth           = errors.New("number exceeds data width")
	ErrUnsupportedDataWidth         = errors.New("unsupported data width")
	ErrUnsupportedByteOrder         = errors.New("unsupported byte order")
	ErrParseNumber                  = errors.New("failed to parse number")
)

const (
	unsupportedDataWidthMsg = "unsupported data byte width %d"
	numberExceedsMsg        = "number %d exceeds %d byte"
)

// Parse parses a number string and returns it as uint64.
// Supports multiple formats: decimal (123), hex ($FF, 0xFF), binary (%1010, 1010b), immediate (#123).
func Parse(value string) (uint64, error) {
	// The immediate prefix is not part of the number. Remove it first, so
	// that the indexes below refer to the number text only.
	value = strings.TrimPrefix(value, "#")

	var base int
	if len(value) > 1 && value[0] == '0' && (value[1] == 'x' || value[1] == 'X') {
		base = 16
		value = value[2:]
	}

	builder := &strings.Builder{}
	builder.Grow(len(value)) // Pre-allocate for performance

	for idx := range len(value) {
		c := unicode.ToLower(rune(value[idx]))

		if err := parseCharacter(c, idx, &base, value, builder); err != nil {
			return 0, err
		}
	}

	// A number without a base indicator is decimal. A leading zero does not
	// select the octal base.
	if base == 0 {
		base = 10
	}

	s := builder.String()
	i, err := strconv.ParseUint(s, base, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: decoding string '%s': %w", ErrParseNumber, s, err)
	}

	return i, nil
}

// ParseToBytes parses a number string to a byte buffer of specific byte width.
// This is useful for parsing a word string into a byte array of 2 bytes.
func ParseToBytes(value string, dataWidth int) ([]byte, error) {
	i, err := Parse(value)
	if err != nil {
		return nil, err
	}

	if err := CheckDataWidth(i, dataWidth); err != nil {
		return nil, err
	}

	return WriteToBytes(i, dataWidth)
}

// CheckDataWidth verifies that the given int fits into the expected data byte width.
func CheckDataWidth(i uint64, dataWidth int) error {
	switch dataWidth {
	case 1:
		if i > math.MaxUint8 {
			return fmt.Errorf("%w: "+numberExceedsMsg, ErrNumberExceedsWidth, i, 1)
		}

	case 2:
		if i > math.MaxUint16 {
			return fmt.Errorf("%w: "+numberExceedsMsg, ErrNumberExceedsWidth, i, 2)
		}

	case 3:
		if i > 0xffffff {
			return fmt.Errorf("%w: "+numberExceedsMsg, ErrNumberExceedsWidth, i, 3)
		}

	case 4:
		if i > math.MaxUint32 {
			return fmt.Errorf("%w: "+numberExceedsMsg, ErrNumberExceedsWidth, i, 4)
		}

	case 8:

	default:
		return fmt.Errorf("%w: "+unsupportedDataWidthMsg, ErrUnsupportedDataWidth, dataWidth)
	}

	return nil
}

// WriteToBytes writes a number to a byte buffer of specific data byte width.
func WriteToBytes(i uint64, dataWidth int) ([]byte, error) {
	return WriteToBytesWithOrder(i, dataWidth, binary.LittleEndian)
}

// WriteToBytesWithOrder writes a number with a specific byte order.
func WriteToBytesWithOrder(i uint64, dataWidth int, order binary.ByteOrder) ([]byte, error) {
	if order != binary.LittleEndian && order != binary.BigEndian {
		return nil, ErrUnsupportedByteOrder
	}

	switch dataWidth {
	case 1:
		return []byte{uint8(i)}, nil

	case 2:
		data := make([]byte, 2)
		order.PutUint16(data, uint16(i))
		return data, nil

	case 3:
		if order == binary.BigEndian {
			return []byte{byte(i >> 16), byte(i >> 8), byte(i)}, nil
		}
		return []byte{byte(i), byte(i >> 8), byte(i >> 16)}, nil

	case 4:
		data := make([]byte, 4)
		order.PutUint32(data, uint32(i))
		return data, nil

	case 8:
		data := make([]byte, 8)
		order.PutUint64(data, i)
		return data, nil

	default:
		return nil, fmt.Errorf("%w: "+unsupportedDataWidthMsg, ErrUnsupportedDataWidth, dataWidth)
	}
}

func parseCharacter(r rune, idx int, base *int, value string, builder *strings.Builder) error {
	if handled, err := parseBaseIndicator(r, idx, base, value); handled || err != nil {
		return err
	}

	return parseDigit(r, *base, builder)
}

// parseBaseIndicator handles base prefix and suffix detection for number parsing.
// The index idx is the position of the rune r in value.
// Returns true if the rune was consumed as a base indicator.
func parseBaseIndicator(r rune, idx int, base *int, value string) (bool, error) {
	switch {
	case r == '%':
		if *base > 0 {
			return false, ErrInvalidNumberBaseCombination
		}
		*base = 2
		return true, nil

	case r == 'b' && *base == 0 && idx+1 == len(value):
		*base = 2
		return true, nil

	case r == '$':
		if *base > 0 {
			return false, ErrInvalidNumberBaseCombination
		}
		*base = 16
		return true, nil

	default:
		return false, nil
	}
}

func parseDigit(r rune, base int, builder *strings.Builder) error {
	switch {
	case unicode.IsDigit(r):
		if base == 2 && r > '1' {
			return fmt.Errorf("%w: '%c'", ErrInvalidBinaryChar, r)
		}
		builder.WriteRune(r)

	case r >= 'a' && r <= 'f':
		if base != 0 && base != 16 {
			return fmt.Errorf("%w: '%c'", ErrInvalidHexChar, r)
		}
		builder.WriteRune(r)

	default:
		return fmt.Errorf("%w: '%c'", ErrInvalidNumberChar, r)
	}

	return nil
}
