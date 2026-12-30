package config

import (
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"

	"github.com/retroenv/retroasm/pkg/lexer"
	"github.com/retroenv/retroasm/pkg/lexer/token"
	"github.com/retroenv/retroasm/pkg/number"
	"github.com/retroenv/retrogolib/set"
)

// The FEATURES and SYMBOLS areas of an ld65 configuration are not supported.
// A configuration with them gives an error.
// https://cc65.github.io/doc/ld65.html#toc5

// memoryTypes are the accepted values of the type attribute. The type does
// not change the output; the file attribute selects the output.
var memoryTypes = set.NewFromSlice([]string{"ro", "rw", "bss", "zp"})

// memoryKeys are the area keys that parseCa65MemoryArea reads.
var memoryKeys = set.NewFromSlice([]string{"start", "size", "file", "type", "fillval", "fill"})

const (
	yes = "yes"
	no  = "no"

	startupSegmentName = "STARTUP"
)

// ReadCa65Config reads a ca65 configuration.
func (c *Config[T]) ReadCa65Config(reader io.Reader) error {
	lexerCfg := lexer.Config{
		CommentPrefixes: []string{"#"},
		DecimalPrefix:   0,
	}

	lex := lexer.New(lexerCfg, reader)
	return c.readCa65Config(lex)
}

// readCa65Config reads a ca65 config from the given lexer.
func (c *Config[T]) readCa65Config(lex *lexer.Lexer) error {
	var memory, segments []*ca65Area

	for eof := false; !eof; {
		tok, err := lex.NextToken()
		if err != nil {
			return fmt.Errorf("reading next token: %w", err)
		}

		switch tok.Type {
		case token.EOF:
			eof = true
			continue

		case token.EOL, token.Comment:
			continue

		case token.Identifier:
			identifier := strings.ToLower(tok.Value)
			switch identifier {
			case "memory":
				if memory != nil {
					return errors.New("the configuration has more than one MEMORY section")
				}
				memory, err = readCa65ConfigSection(lex)
				if err != nil {
					return fmt.Errorf("reading memory section: %w", err)
				}

			case "segments":
				if segments != nil {
					return errors.New("the configuration has more than one SEGMENTS section")
				}
				segments, err = readCa65ConfigSection(lex)
				if err != nil {
					return fmt.Errorf("reading segments section: %w", err)
				}

			default:
				return fmt.Errorf("unsupported identifier '%s' found at line %d column %d",
					tok.Value, tok.Position.Line, tok.Position.Column)
			}

		default:
			return fmt.Errorf("unsupported identifier '%s' found at line %d column %d",
				tok.Value, tok.Position.Line, tok.Position.Column)
		}
	}

	if err := c.readFromCa65Areas(memory, segments); err != nil {
		return fmt.Errorf("reading areas: %w", err)
	}
	return nil
}

// readFromCa65Areas reads the configuration from the ca65 config areas.
func (c *Config[T]) readFromCa65Areas(memories, segments []*ca65Area) error {
	memoryNames := map[string]*Memory{}
	c.MemoryOrdered = nil
	for _, m := range memories {
		memory, err := convertCa65MemoryArea(m)
		if err != nil {
			return fmt.Errorf("processing memory area '%s': %w", m.name, err)
		}

		memoryNames[m.name] = memory
		c.MemoryOrdered = append(c.MemoryOrdered, memory)
	}

	// The STARTUP segment is implicit if the configuration does not define it.
	hasStartup := slices.ContainsFunc(segments, func(area *ca65Area) bool {
		return area.name == startupSegmentName
	})
	if !hasStartup {
		startup := &ca65Area{
			name: startupSegmentName,
		}
		segments = append(segments, startup)
	}

	// A second read replaces the segments of the first read.
	c.Segments = map[string]*Segment{}
	c.SegmentsOrdered = nil
	for _, seg := range segments {
		segment, err := convertCa65SegmentArea(seg, memoryNames)
		if err != nil {
			return fmt.Errorf("processing segment area '%s': %w", seg.name, err)
		}
		segment.SegmentName = seg.name

		c.Segments[seg.name] = segment
		c.SegmentsOrdered = append(c.SegmentsOrdered, segment)
	}

	return nil
}

type ca65Area struct {
	name       string
	attributes map[string]string
}

var errNoStartingBlock = errors.New("no { starting block found")

// readCa65ConfigSection reads a config section, this can either be MEMORY or SEGMENTS.
func readCa65ConfigSection(lex *lexer.Lexer) ([]*ca65Area, error) {
	leftBraceFound := false          // flag to detect multiple left braces
	identifiers := set.New[string]() // area identifiers set to detect duplicates
	var areas []*ca65Area            // all read areas to return
	var ar *ca65Area                 // current area to be read

	for {
		tok, err := lex.NextToken()
		if err != nil {
			return nil, fmt.Errorf("reading next token: %w", err)
		}

		switch tok.Type {
		case token.EOL, token.Comment,
			token.Colon, // after area name
			token.Comma: // setting separator

		case token.LeftBrace:
			if leftBraceFound {
				return nil, errors.New("multiple { starting blocks found")
			}
			leftBraceFound = true

		case token.RightBrace:
			if !leftBraceFound {
				return nil, errNoStartingBlock
			}
			return areas, nil

		case token.Semicolon:
			ar = nil

		case token.Identifier:
			if !leftBraceFound {
				return nil, errNoStartingBlock
			}

			if ar != nil { // inside an area?
				if err := readCa65ConfigAttribute(lex, ar, tok.Value); err != nil {
					return nil, fmt.Errorf("reading attribute '%s': %w", tok.Value, err)
				}
				continue
			}

			// identifiers are case-sensitive
			if identifiers.Contains(tok.Value) {
				return nil, fmt.Errorf("multiple areas named '%s' found", tok.Value)
			}
			identifiers.Add(tok.Value)

			ar = &ca65Area{
				name:       tok.Value,
				attributes: map[string]string{},
			}
			areas = append(areas, ar)

		default:
			return nil, fmt.Errorf("unexpected token type found: '%s'", tok.Type.String())
		}
	}
}

// readCa65ConfigAttribute reads an attribute for an area, it supports the 2 styles:
// start = $8000, size = $4000
// and:
// start $0800
// size = $4000.
func readCa65ConfigAttribute(lex *lexer.Lexer, ar *ca65Area, attribute string) error {
	tok, err := lex.NextToken()
	if err != nil {
		return fmt.Errorf("reading next token: %w", err)
	}

	if tok.Type == token.Assign { // assign is optional
		tok, err = lex.NextToken()
		if err != nil {
			return fmt.Errorf("reading next token: %w", err)
		}
	}

	if tok.Value == "%" { // support %O references
		tok, err = lex.NextToken()
		if err != nil {
			return fmt.Errorf("reading next token: %w", err)
		}
		tok.Value = "%" + tok.Value
	}

	if tok.Type != token.Identifier && tok.Type != token.Number {
		return fmt.Errorf("unexpected token type found: '%s'", tok.Type.String())
	}

	ar.attributes[strings.ToLower(attribute)] = tok.Value

	return nil
}

// convertCa65MemoryArea converts a MEMORY area of the ca65 configuration to a memory type instance.
func convertCa65MemoryArea(ar *ca65Area) (*Memory, error) {
	mem := &Memory{
		Name: ar.name,
		File: OutputFile,
	}
	if err := parseCa65MemoryArea(ar, mem, false); err != nil {
		return nil, fmt.Errorf("parsing memory area: %w", err)
	}
	if mem.File != OutputFile && mem.File != "" {
		return nil, fmt.Errorf("output file '%s' is not supported, only %s and \"\"", mem.File, OutputFile)
	}
	return mem, nil
}

//nolint:cyclop // attribute switch with one case per config key
func parseCa65MemoryArea(ar *ca65Area, mem *Memory, ignoreUnknownKeys bool) error {
	var err error

	for key, value := range ar.attributes {
		switch key {
		case "start":
			mem.Start, err = number.Parse(value)
			if err != nil {
				return fmt.Errorf("parsing number '%s': %w", value, err)
			}

		case "size":
			mem.Size, err = number.Parse(value)
			if err != nil {
				return fmt.Errorf("parsing number '%s': %w", value, err)
			}

		case "file":
			mem.File = strings.Trim(value, "\"'") // unescape string

		case "type":
			// ld65 does not use the letter case of the type.
			typ := strings.ToLower(value)
			if !memoryTypes.Contains(typ) {
				return fmt.Errorf("unsupported type value '%s'", value)
			}
			mem.Typ = typ

		case "fillval":
			i, err := number.Parse(value)
			if err != nil {
				return fmt.Errorf("parsing number '%s': %w", value, err)
			}
			if i > math.MaxUint8 {
				return fmt.Errorf("fill value '%s' exceeds byte", value)
			}
			mem.FillValue = byte(i)

		case "bank":
			if err := parseCa65MemoryBank(mem, value); err != nil {
				return err
			}

		case "fill":
			switch value {
			case yes:
				mem.Fill = true
			case no:
			default:
				return fmt.Errorf("unsupported fill value '%s'", value)
			}

		default:
			if !ignoreUnknownKeys {
				return fmt.Errorf("unsupported area key '%s'", key)
			}
		}
	}

	return nil
}

// parseCa65MemoryBank sets the bank number of a memory area.
func parseCa65MemoryBank(mem *Memory, value string) error {
	bank, err := number.Parse(value)
	if err != nil {
		return fmt.Errorf("parsing number '%s': %w", value, err)
	}
	mem.Bank = bank
	mem.HasBank = true

	return nil
}

// convertCa65SegmentArea converts a SEGMENTS area of the ca65 configuration to a segment type instance.
//
//nolint:cyclop,funlen // attribute switch with one case per config key
func convertCa65SegmentArea(ar *ca65Area, memoryNames map[string]*Memory) (*Segment, error) {
	seg := &Segment{}
	var err error

	// load specified memory area and set as default values
	memoryName, ok := ar.attributes["load"]
	if ok {
		mem, ok := memoryNames[memoryName]
		if !ok {
			return nil, fmt.Errorf("memory area '%s' not found", memoryName)
		}
		seg.Memory = *mem
	}

	memoryStart := seg.Memory.Start

	// overload all specified memory related keys
	if err := parseCa65MemoryArea(ar, &seg.Memory, true); err != nil {
		return nil, fmt.Errorf("parsing memory area keys: %w", err)
	}

	seg.SegmentStart = seg.Start
	_, seg.StartFixed = ar.attributes["start"]
	// The start key sets the segment start, not the start of the memory area.
	seg.Start = memoryStart

	// parse all segment specific keys
	for key, value := range ar.attributes {
		switch key {
		case "align":
			seg.Align, err = number.Parse(value)
			if err != nil {
				return nil, fmt.Errorf("parsing number '%s': %w", value, err)
			}

		case "offset":
			seg.Offset, err = number.Parse(value)
			if err != nil {
				return nil, fmt.Errorf("parsing number '%s': %w", value, err)
			}

		case "define":
			// The assembler does not define the __NAME_LOAD__, __NAME_RUN__,
			// and __NAME_SIZE__ symbols. A reference to them gives a symbol
			// error.
			switch value {
			case yes, no:
			default:
				return nil, fmt.Errorf("unsupported define value '%s'", value)
			}

		case "optional":
			switch value {
			case yes:
				seg.Optional = true
			case no:
			default:
				return nil, fmt.Errorf("unsupported optional value '%s'", value)
			}

		case "run":
			return nil, errors.New("the run attribute is not supported")

		case "load":

		default:
			if !memoryKeys.Contains(key) {
				return nil, fmt.Errorf("unsupported segment key '%s'", key)
			}
		}
	}

	if _, ok := ar.attributes["offset"]; ok {
		if seg.StartFixed {
			return nil, errors.New("a segment cannot set both start and offset")
		}
		if seg.Size > 0 && seg.Offset >= seg.Size {
			return nil, fmt.Errorf("offset $%x is outside the memory area size $%x", seg.Offset, seg.Size)
		}
		seg.SegmentStart = seg.Start + seg.Offset
		seg.StartFixed = true
	}

	return seg, nil
}
