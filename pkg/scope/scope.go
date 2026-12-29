package scope

import "fmt"

// Scope defines a scope that contains symbols, on a global, file or function level.
// It supports embedding child scopes by a parent relationship.
type Scope struct {
	parent *Scope

	symbols map[string]*Symbol

	operatorRules OperatorRules // used only in the root scope
}

// OperatorRules selects the priority table of the binary operators in the
// expressions that use a scope.
type OperatorRules int

const (
	// OperatorRulesC uses the priorities of C and asm6.
	OperatorRulesC OperatorRules = iota
	// OperatorRulesCa65 uses the priorities of ca65: the bitwise operators and
	// the shifts have the priority of the multiplication, and the bitwise OR
	// has the priority of the addition.
	OperatorRulesCa65
)

// New creates a new scope with given parent that can be nil.
func New(parent *Scope) *Scope {
	return &Scope{
		parent:  parent,
		symbols: map[string]*Symbol{},
	}
}

// AddSymbol adds a symbol to the current scope.
func (sc *Scope) AddSymbol(sym *Symbol) error {
	existing, exists := sc.symbols[sym.name]
	if exists && (existing.typ != AliasType || sym.typ != AliasType) {
		return fmt.Errorf("symbol '%s' already exists and can not be overwritten", sym.name)
	}

	sc.symbols[sym.name] = sym

	return nil
}

// GetSymbol gets a symbol of the current scope, if it is not found in the current scope
// it traverses all parents to receive it.
func (sc *Scope) GetSymbol(name string) (*Symbol, error) {
	for lookup := sc; lookup != nil; lookup = lookup.parent {
		sym, ok := lookup.symbols[name]
		if ok {
			return sym, nil
		}
	}

	return nil, fmt.Errorf("symbol '%s' not found in scope", name)
}

// OperatorRules returns the operator rules of the root scope.
func (sc *Scope) OperatorRules() OperatorRules {
	if sc == nil {
		return OperatorRulesC
	}

	root := sc
	for root.parent != nil {
		root = root.parent
	}

	return root.operatorRules
}

// SetOperatorRules sets the operator rules of the root scope.
func (sc *Scope) SetOperatorRules(rules OperatorRules) {
	root := sc
	for root.parent != nil {
		root = root.parent
	}

	root.operatorRules = rules
}

// Parent returns the parent scope.
func (sc *Scope) Parent() *Scope {
	return sc.parent
}

// AllLabels returns the resolved address of every label-type symbol in this scope.
// Only this scope is searched (parent scopes are not included).
// Symbols whose addresses have not been assigned yet have address 0.
func (sc *Scope) AllLabels() map[string]uint64 {
	result := make(map[string]uint64, len(sc.symbols))
	for name, sym := range sc.symbols {
		if sym.typ == LabelType || sym.typ == FunctionType {
			result[name] = sym.address
		}
	}

	return result
}
