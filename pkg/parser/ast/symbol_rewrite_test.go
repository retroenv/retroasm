package ast

import (
	"strings"
	"testing"

	"github.com/retroenv/retroasm/pkg/lexer/token"
	"github.com/retroenv/retrogolib/assert"
)

func TestRewriteNodeSymbolsSkipsStringsAndKeywordOperators(t *testing.T) {
	node := NewExpression(
		token.Token{
			Type:  token.Identifier,
			Value: "first",
		},
		token.Token{
			Type:  token.Identifier,
			Value: "AND",
		},
		token.Token{
			Type:  token.Identifier,
			Value: `"text"`,
		},
		token.Token{
			Type:  token.Identifier,
			Value: "second",
		},
	)

	var renamed []string
	rewritten, err := RewriteNodeSymbols(node, func(name string) string {
		renamed = append(renamed, name)
		return strings.ToUpper(name)
	})
	assert.NoError(t, err)
	assert.Equal(t, []string{"first", "second"}, renamed)

	expression, ok := rewritten.(Expression)
	assert.True(t, ok)
	values := make([]string, 0, len(expression.Value.Tokens()))
	for _, tok := range expression.Value.Tokens() {
		values = append(values, tok.Value)
	}
	assert.Equal(t, []string{"FIRST", "AND", `"text"`, "SECOND"}, values)
}

func TestRewriteNodeSymbolsRenamesMacroCallArguments(t *testing.T) {
	call := NewIdentifier("macro")
	call.Arguments = []token.Token{
		{
			Type:  token.Identifier,
			Value: "label",
		},
		{
			Type:  token.Number,
			Value: "1",
		},
	}

	rewritten, err := RewriteNodeSymbols(call, func(name string) string {
		return "new_" + name
	})
	assert.NoError(t, err)

	identifier, ok := rewritten.(Identifier)
	assert.True(t, ok)
	assert.Equal(t, "new_macro", identifier.Name)
	assert.Equal(t, "new_label", identifier.Arguments[0].Value)
	assert.Equal(t, "1", identifier.Arguments[1].Value)
	assert.Equal(t, "label", call.Arguments[0].Value)
}

func TestRewriteNodeSymbolsKeepsErrorAndInclude(t *testing.T) {
	for _, node := range []Node{NewError("message"), NewInclude("file.asm", false, 0, 0)} {
		rewritten, err := RewriteNodeSymbols(node, func(name string) string {
			return name
		})
		assert.NoError(t, err)
		assert.NotNil(t, rewritten)
	}
}

func TestCopyOfZeroValueNodes(t *testing.T) {
	for _, node := range []Node{If{}, ElseIf{}, Base{}, Enum{}, Rept{}, Alias{}} {
		assert.NotNil(t, node.Copy())
	}
}
