package lexer

import (
	"fmt"
	"strings"
	"testing"

	"github.com/retroenv/retroasm/pkg/lexer/token"
	"github.com/retroenv/retrogolib/assert"
)

//nolint:funlen // table-driven test with many cases
func TestLexer(t *testing.T) {
	tests := []struct {
		input    string
		expected []token.Token
	}{
		{`"test"`, []token.Token{
			{Type: token.Identifier, Value: `"test"`},
		}},
		{`"he said \"hi\""`, []token.Token{
			{Type: token.Identifier, Value: `"he said \"hi\""`},
		}},
		{`"a\"b\"c"`, []token.Token{
			{Type: token.Identifier, Value: `"a\"b\"c"`},
		}},
		{`"escaped \\"`, []token.Token{
			{Type: token.Identifier, Value: `"escaped \\"`},
		}},
		{"", nil},
		{"rti", []token.Token{
			{Type: token.Identifier, Value: "rti"},
		}},
		{"label:", []token.Token{
			{Type: token.Identifier, Value: "label"},
			{Type: token.Colon},
		}},
		{"bcc  label", []token.Token{
			{Type: token.Identifier, Value: "bcc"},
			{Type: token.Identifier, Value: "label"},
		}},
		{" // comment", []token.Token{
			{Type: token.Comment, Value: "comment"},
		}},
		{" ;comment", []token.Token{
			{Type: token.Comment, Value: "comment"},
		}},
		{" var_a = 1", []token.Token{
			{Type: token.Identifier, Value: "var_a"},
			{Type: token.Assign},
			{Type: token.Number, Value: "1"},
		}},
		{".word func_a", []token.Token{
			{Type: token.Dot},
			{Type: token.Identifier, Value: "word"},
			{Type: token.Identifier, Value: "func_a"},
		}},
		{"lda (123),y", []token.Token{
			{Type: token.Identifier, Value: "lda"},
			{Type: token.LeftParentheses},
			{Type: token.Number, Value: "123"},
			{Type: token.RightParentheses},
			{Type: token.Comma},
			{Type: token.Identifier, Value: "y"},
		}},
		{"sta z:var_1", []token.Token{
			{Type: token.Identifier, Value: "sta"},
			{Type: token.Identifier, Value: "z"},
			{Type: token.Colon},
			{Type: token.Identifier, Value: "var_1"},
		}},
		{".byte $12, $00", []token.Token{
			{Type: token.Dot},
			{Type: token.Identifier, Value: "byte"},
			{Type: token.Number, Value: "$12"},
			{Type: token.Comma},
			{Type: token.Number, Value: "$00"},
		}},
		{"lda #$4C", []token.Token{
			{Type: token.Identifier, Value: "lda"},
			{Type: token.Number, Value: "#$4C"},
		}},
		{"lda #%10001000", []token.Token{
			{Type: token.Identifier, Value: "lda"},
			{Type: token.Number, Value: "#%10001000"},
		}},
		{"3c", []token.Token{
			{Type: token.Number, Value: "3c"},
		}},
		// decimal prefix without hex prefix stops at hex letters (identifier, not number)
		{"lda #FIRST_SOLID", []token.Token{
			{Type: token.Identifier, Value: "lda"},
			{Type: token.Number, Value: "#"},
			{Type: token.Identifier, Value: "FIRST_SOLID"},
		}},
		{"lda #FADE", []token.Token{
			{Type: token.Identifier, Value: "lda"},
			{Type: token.Number, Value: "#"},
			{Type: token.Identifier, Value: "FADE"},
		}},
		{"cmp #HammerBro", []token.Token{
			{Type: token.Identifier, Value: "cmp"},
			{Type: token.Number, Value: "#"},
			{Type: token.Identifier, Value: "HammerBro"},
		}},
		{".db TopStatusBarLine-GameText", []token.Token{
			{Type: token.Dot},
			{Type: token.Identifier, Value: "db"},
			{Type: token.Identifier, Value: "TopStatusBarLine"},
			{Type: token.Minus},
			{Type: token.Identifier, Value: "GameText"},
		}},
		// decimal prefix with hex prefix still consumes hex letters
		{"lda #$FF", []token.Token{
			{Type: token.Identifier, Value: "lda"},
			{Type: token.Number, Value: "#$FF"},
		}},
		// % directly after an operand is the modulo operator.
		{"17%10", []token.Token{
			{Type: token.Number, Value: "17"},
			{Type: token.Percent, Value: "%"},
			{Type: token.Number, Value: "10"},
		}},
		{"x%10", []token.Token{
			{Type: token.Identifier, Value: "x"},
			{Type: token.Percent, Value: "%"},
			{Type: token.Number, Value: "10"},
		}},
		{"(x)%10", []token.Token{
			{Type: token.LeftParentheses},
			{Type: token.Identifier, Value: "x"},
			{Type: token.RightParentheses},
			{Type: token.Percent, Value: "%"},
			{Type: token.Number, Value: "10"},
		}},
		// % after a space is a binary prefix.
		{"and %1010", []token.Token{
			{Type: token.Identifier, Value: "and"},
			{Type: token.Number, Value: "%1010"},
		}},
		{"17 %10", []token.Token{
			{Type: token.Number, Value: "17"},
			{Type: token.Number, Value: "%10"},
		}},
		// decimal prefix with digit followed by hex letter stops at the letter
		{"lda #1F", []token.Token{
			{Type: token.Identifier, Value: "lda"},
			{Type: token.Number, Value: "#1"},
			{Type: token.Identifier, Value: "F"},
		}},
	}

	cfg := Config{
		CommentPrefixes: []string{"//", ";"},
		DecimalPrefix:   '#',
	}

	for _, tt := range tests {
		l := New(cfg, strings.NewReader(tt.input))

		for _, expected := range tt.expected {
			tok, err := l.NextToken()
			assert.NoError(t, err)
			assert.Equal(t, expected.Type, tok.Type, "input: "+tt.input)
			assert.Equal(t, expected.Value, tok.Value, "input: "+tt.input)
		}

		tok, err := l.NextToken()
		assert.NoError(t, err)
		assert.Equal(t, token.EOF, tok.Type, tt.input)
	}
}

func TestLexerReadNumber(t *testing.T) {
	tests := []struct {
		input    string
		expected token.Token
	}{
		{"0ABCDh/4", token.Token{
			Type:  token.Number,
			Value: "0x0ABCD",
		}},
		{"0ABCDh", token.Token{
			Type:  token.Number,
			Value: "0x0ABCD",
		}},
		{"0ABCDH", token.Token{
			Type:  token.Number,
			Value: "0x0ABCD",
		}},
		{"$ABCD", token.Token{
			Type:  token.Number,
			Value: "$ABCD",
		}},
		{"12345", token.Token{
			Type:  token.Number,
			Value: "12345",
		}},
		{"%01010101", token.Token{
			Type:  token.Number,
			Value: "%01010101",
		}},
		{"01010101b", token.Token{
			Type:  token.Number,
			Value: "01010101b",
		}},
		{"#%10001000", token.Token{
			Type:  token.Number,
			Value: "#%10001000",
		}},
		{"#0x3c", token.Token{
			Type:  token.Number,
			Value: "#0x3c",
		}},
		{"0x3c", token.Token{
			Type:  token.Number,
			Value: "0x3c",
		}},
	}

	cfg := Config{
		CommentPrefixes: []string{"//", ";"},
		DecimalPrefix:   '#',
	}

	for _, tt := range tests {
		l := New(cfg, strings.NewReader(tt.input))
		tok, err := l.NextToken()
		assert.NoError(t, err)
		assert.Equal(t, tt.expected.Type, tok.Type, tt.input)
		assert.Equal(t, tt.expected.Value, tok.Value, tt.input)
	}
}

func TestLexerReadNumberSuffixAfterImmediatePrefix(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{input: "#1010b", expected: "#1010b"},
		{input: "#1010B,x", expected: "#1010B"},
		{input: "#0Ah", expected: "#0x0A"},
		{input: "#1bh ; comment", expected: "#0x1b"},
		{input: "#12b", expected: "#12"},
		{input: "#1010bx", expected: "#1010"},
		{input: "#0Ahx", expected: "#0"},
	}

	cfg := Config{
		CommentPrefixes: []string{"//", ";"},
		DecimalPrefix:   '#',
	}

	for _, tt := range tests {
		l := New(cfg, strings.NewReader(tt.input))
		tok, err := l.NextToken()
		assert.NoError(t, err)
		assert.Equal(t, token.Number, tok.Type, tt.input)
		assert.Equal(t, tt.expected, tok.Value, tt.input)
	}
}

func TestLexerUnterminatedString(t *testing.T) {
	cfg := Config{
		CommentPrefixes: []string{";"},
	}

	for _, input := range []string{`"unterminated`, "\"line\nnext\"", `"escaped end\"`} {
		l := New(cfg, strings.NewReader(input))
		_, err := l.NextToken()
		assert.ErrorIs(t, err, ErrUnterminatedString, input)
	}
}

//nolint:funlen // table-driven test with many cases
func TestLexerBlockComment(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected []string
	}{
		{
			name:  "text with invalid characters",
			input: ".comment\nhello! world \"open 'quote\n.end\nnop\n",
			expected: []string{
				"4:0 EOL ",
				"4:1 Identifier nop",
				"5:0 EOL ",
			},
		},
		{
			name:  "upper case words and text after end",
			input: ".COMMENT ~ text .END nop",
			expected: []string{
				"1:22 Identifier nop",
			},
		},
		{
			name:  "longer words do not match",
			input: ".comment .endif x.end .ending\n.end\n",
			expected: []string{
				"3:0 EOL ",
			},
		},
		{
			name:     "missing end word",
			input:    ".comment\nhello! world\n",
			expected: nil,
		},
		{
			name:  "longer start word is not a block",
			input: ".comments",
			expected: []string{
				"1:1 . ",
				"1:2 Identifier comments",
			},
		},
	}

	cfg := Config{
		BlockComments: []BlockComment{
			{
				Start: ".comment",
				End:   ".end",
			},
		},
		CommentPrefixes: []string{";"},
		DecimalPrefix:   '#',
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := New(cfg, strings.NewReader(tt.input))

			var tokens []string
			for {
				tok, err := l.NextToken()
				assert.NoError(t, err)
				if tok.Type == token.EOF {
					break
				}

				tokens = append(tokens, fmt.Sprintf("%d:%d %s %s",
					tok.Position.Line, tok.Position.Column, tok.Type, tok.Value))
			}

			assert.Equal(t, tt.expected, tokens)
		})
	}
}

func TestLexerBlockCommentNotConfigured(t *testing.T) {
	cfg := Config{
		CommentPrefixes: []string{";"},
	}
	l := New(cfg, strings.NewReader(".comment\nhello! world\n.end\n"))

	var err error
	for range 10 {
		var tok token.Token
		tok, err = l.NextToken()
		if err != nil || tok.Type == token.EOF {
			break
		}
	}

	assert.ErrorIs(t, err, ErrCreateToken)
}
