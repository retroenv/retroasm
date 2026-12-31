package ast

// RebuildSymbols atomically derives symbol metadata from stream entries.
func (stm *Stream) RebuildSymbols() error {
	if stm == nil {
		return ErrInvalidStream
	}

	currentSegment := ""
	symbols := make([]Symbol, 0)
	for index, entry := range stm.entries {
		if segment, ok := entry.Node.(Segment); ok {
			currentSegment = segment.Name
			continue
		}

		symbol, ok := symbolFromEntry(index, currentSegment, entry)
		if ok {
			symbols = append(symbols, symbol)
		}
	}

	if err := validateSymbols(symbols, stm.entries); err != nil {
		return err
	}

	stm.symbols = symbols
	stm.revision = &streamRevision{}

	return nil
}

func symbolFromEntry(entryIndex int, segment string, entry Entry) (Symbol, bool) {
	symbol := Symbol{
		EntryIndex: entryIndex,
		Segment:    segment,
		Position:   entry.Position,
	}

	switch node := entry.Node.(type) {
	case Alias:
		return symbolFromAlias(symbol, node), true

	case Label:
		symbol.Kind = LabelSymbol
		symbol.Name = node.Name

	case Function:
		symbol.Kind = FunctionSymbol
		symbol.Name = node.Name

	default:
		return Symbol{}, false
	}

	symbol.Expression = NewLocationSymbolExpression()

	return symbol, true
}

func symbolFromAlias(symbol Symbol, alias Alias) Symbol {
	symbol.Kind = EquSymbol
	if alias.SymbolReusable {
		symbol.Kind = AliasSymbol
	}

	symbol.Name = alias.Name
	symbol.Expression = NewDefinitionSymbolExpression(alias.Expression)

	return symbol
}
