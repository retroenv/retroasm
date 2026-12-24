package assembler

import (
	"slices"

	"github.com/retroenv/retroasm/pkg/assembler/config"
	"github.com/retroenv/retroasm/pkg/parser/ast"
)

// layoutOrder returns the used segments in configuration order. The segments
// of one memory area follow each other in this order. A segment that is not
// in the configuration comes last, in source order.
func (asm *Assembler[T]) layoutOrder() []*segment {
	ordered := make([]*segment, 0, len(asm.segmentsOrder))
	for _, configured := range asm.cfg.SegmentsOrdered {
		if seg, ok := asm.segments[configured.SegmentName]; ok && seg.config == configured {
			ordered = append(ordered, seg)
		}
	}

	for _, seg := range asm.segmentsOrder {
		if !slices.Contains(ordered, seg) {
			ordered = append(ordered, seg)
		}
	}

	return ordered
}

// segment represents a memory segment containing AST nodes.
type segment struct {
	config *config.Segment
	nodes  []ast.Node
}

func (seg *segment) addNode(node ast.Node) {
	seg.nodes = append(seg.nodes, node)
}
