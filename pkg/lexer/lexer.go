package lexer

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/retroenv/retroasm/pkg/lexer/token"
)

// Sentinel errors for lexer operations.
var (
	ErrReadRune    = errors.New("failed to read rune")
	ErrUnreadRune  = errors.New("failed to unread rune")
	ErrCreateToken = errors.New("failed to create token type")
	ErrUnknownRune = errors.New("unknown rune encountered")
	// ErrUnterminatedString is returned for a string without an end quote on its line.
	ErrUnterminatedString = errors.New("string has no end quote")
)

const (
	readLoopLimit = 1000000

	// maxSuffixLookahead is the number of bytes that the lexer reads ahead to
	// find a number base suffix after an immediate prefix.
	maxSuffixLookahead = 32
)

// Lexer is the lexical analyzer.
type Lexer struct {
	cfg    Config
	reader *bufio.Reader
	pos    token.Position

	// previous is the type of the last returned token. adjacent is true if
	// no space came after that token.
	previous token.Type
	adjacent bool
}

// Config contains the lexer configuration.
type Config struct {
	BlockComments   []BlockComment // for example .comment ... .end for x816
	CommentPrefixes []string       // for example // and ; for assembly
	DecimalPrefix   rune           // for example # for assembly
}

// BlockComment defines a comment block that can have many lines. The lexer
// does not make tokens for the text from the start word through the end word.
// The text in the block can have all characters, also characters that are not
// valid tokens and quotes without an end quote. If the end word is missing,
// the block continues to the end of the input. The words are not case
// sensitive. A word must not have an identifier character immediately before
// or after it. The start word must begin with a character that does not start
// a number, an identifier, or a string, for example a dot.
type BlockComment struct {
	Start string // for example .comment
	End   string // for example .end
}

// New returns a new lexer.
func New(cfg Config, reader io.Reader) *Lexer {
	return &Lexer{
		cfg:    cfg,
		reader: bufio.NewReader(reader),
		pos: token.Position{
			Line:   1,
			Column: 0,
		},
	}
}

// NextToken returns the next token or an EOF token if there are no more tokens available.
func (l *Lexer) NextToken() (token.Token, error) {
	for {
		r, _, err := l.reader.ReadRune()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return l.newToken(token.EOF), nil
			}

			return token.Token{}, fmt.Errorf("%w: %w", ErrReadRune, err)
		}

		l.pos.Column++

		t, ok, err := l.processRune(r)
		if err != nil {
			return token.Token{}, fmt.Errorf("processing rune: %w", err)
		}
		if !ok {
			l.adjacent = false
			continue
		}

		l.previous = t.Type
		l.adjacent = true

		return t, nil
	}
}

// processRune processes the read rune and returns the token and a flag
// whether the token is valid.
//
//nolint:cyclop // switch with one case per rune category
func (l *Lexer) processRune(r rune) (token.Token, bool, error) {
	switch {
	case r == '\n':
		l.pos.NextLine()
		return l.newToken(token.EOL), true, nil

	case unicode.IsSpace(r):
		return token.Token{}, false, nil

	case r == '%' && l.followsOperand():
		// 17%10 is a modulo operation, %10 after a space is a binary number.
		return l.newTokenPosition(token.Percent, "%", l.pos), true, nil

	case unicode.IsDigit(r) || r == '$' || r == '%' ||
		(l.cfg.DecimalPrefix != 0 && r == l.cfg.DecimalPrefix):
		tok, err := l.readNumber(r)
		if err != nil {
			return token.Token{}, false, err
		}
		return tok, true, nil

	case unicode.IsLetter(r) || r == '_' || r == '@':
		tok, err := l.readLiteral(r)
		if err != nil {
			return token.Token{}, false, err
		}
		return tok, true, nil

	case r == '"':
		tok, err := l.readString(r)
		if err != nil {
			return token.Token{}, false, err
		}
		return tok, true, nil
	}

	blockFound, err := l.skipBlockComment(r)
	if err != nil {
		return token.Token{}, false, err
	}
	if blockFound {
		return token.Token{}, false, nil
	}

	tok, commentFound, err := l.checkCommentPrefixes(r)
	if err != nil {
		return token.Token{}, false, err
	}
	if commentFound {
		return tok, true, nil
	}

	typ, err := token.NewType(r)
	if err != nil {
		return token.Token{}, false, fmt.Errorf("%w: %w", ErrCreateToken, err)
	}

	return l.newToken(typ), true, nil
}

func (l *Lexer) checkCommentPrefixes(r rune) (token.Token, bool, error) {
	for _, prefix := range l.cfg.CommentPrefixes {
		if len(prefix) == 1 {
			if r == rune(prefix[0]) {
				tok, err := l.readComment(r)
				if err != nil {
					return token.Token{}, false, err
				}
				return tok, true, nil
			}
			continue
		}

		peek, err := l.reader.Peek(len(prefix) - 1)
		if err != nil {
			continue
		}

		s := string(r) + string(peek)
		if s != prefix {
			continue
		}

		_, _ = l.reader.Discard(len(prefix) - 1)
		tok, err := l.readComment(r)
		if err != nil {
			return token.Token{}, false, err
		}
		return tok, true, nil
	}

	return token.Token{}, false, nil
}

// skipBlockComment checks whether the rune r starts a block comment. If it
// does, the function reads all text through the end word of the block and
// returns true.
func (l *Lexer) skipBlockComment(r rune) (bool, error) {
	if len(l.cfg.BlockComments) == 0 || l.followsOperand() {
		return false, nil
	}

	for _, block := range l.cfg.BlockComments {
		if !l.wordFollows(r, block.Start) {
			continue
		}

		if err := l.skipBlockCommentText(block.End); err != nil {
			return false, err
		}

		return true, nil
	}

	return false, nil
}

// skipBlockCommentText reads all text through the end word or the end of the input.
func (l *Lexer) skipBlockCommentText(end string) error {
	afterIdentifier := false

	for {
		r, _, err := l.reader.ReadRune()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}

			return fmt.Errorf("%w: %w", ErrReadRune, err)
		}

		if r == '\n' {
			l.pos.NextLine()
			afterIdentifier = false
			continue
		}

		l.pos.Column++

		if !afterIdentifier && l.wordFollows(r, end) {
			return nil
		}

		afterIdentifier = unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
	}
}

// wordFollows returns whether the rune r and the input that follows it are
// the word, with no identifier character after the word. The comparison is
// not case sensitive. If the word follows, the function reads the rest of the
// word from the input.
func (l *Lexer) wordFollows(r rune, word string) bool {
	if word == "" || !strings.EqualFold(string(r), word[:1]) {
		return false
	}

	rest := word[1:]
	// The error is not important. Peek returns the bytes that are available.
	peeked, _ := l.reader.Peek(len(rest) + 1)
	if len(peeked) < len(rest) || !strings.EqualFold(string(peeked[:len(rest)]), rest) {
		return false
	}
	if isIdentifierCharacter(string(peeked), len(rest)) {
		return false
	}

	_, _ = l.reader.Discard(len(rest))
	l.pos.Column += len(rest)

	return true
}

// readNumber reads a number token that can be of decimal, hex or binary type.
func (l *Lexer) readNumber(firstCharacter rune) (token.Token, error) {
	literal := &strings.Builder{}
	literal.Grow(32) // Pre-allocate for typical number length

	pos := l.pos
	isBinary := false
	hasPrefix := false // to make sure that only 1 prefix is processed

	if l.cfg.DecimalPrefix != 0 && firstCharacter == l.cfg.DecimalPrefix {
		literal.WriteRune(firstCharacter)
	} else {
		if err := l.reader.UnreadRune(); err != nil {
			return token.Token{}, fmt.Errorf("%w: %w", ErrUnreadRune, err)
		}
		l.pos.Column--
	}

	for i := range readLoopLimit {
		r, _, err := l.reader.ReadRune()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return l.newTokenPosition(token.Number, literal.String(), pos), nil
			}

			return token.Token{}, fmt.Errorf("%w: %w", ErrReadRune, err)
		}

		l.pos.Column++

		characterHandled, characterValid := l.processNumberCharacter(firstCharacter, r, i, &isBinary, &hasPrefix, literal)
		if characterValid {
			continue
		}

		// if the token was not handled, rewind the reader
		if !characterHandled {
			l.pos.Column--
			if err := l.reader.UnreadRune(); err != nil {
				return token.Token{}, fmt.Errorf("%w: %w", ErrUnreadRune, err)
			}
		}

		value := literal.String()
		tokenType := token.Number
		if value == "%" {
			tokenType = token.Percent
		}

		return l.newTokenPosition(tokenType, value, pos), nil
	}

	// This should never be reached due to readLoopLimit, but provide fallback
	return l.newTokenPosition(token.Number, literal.String(), pos), nil
}

// processNumberCharacter processes a character as part of a number
// and detects common prefixes and suffixes of number bases.
// It returns whether the character was handled and the character was valid.
//
//nolint:cyclop // switch with one case per number format
func (l *Lexer) processNumberCharacter(firstCharacter, r rune, i int, isBinary, hasPrefix *bool,
	literal *strings.Builder) (bool, bool) {

	switch {
	case *isBinary && r != '0' && r != '1':
		// in case the % operator is used and the following character
		// is not a 0 or 1, the meaning of % at this point will not be
		// the binary prefix but the % modulo operator
		return false, false

	case unicode.IsDigit(r):
		literal.WriteRune(r)
		return false, true

	case r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F':
		// handle immediate numbers like #$12 and #%10001000,
		// asm6 supports .hex c0 which has no prefix for the number.
		// the character b is ambiguous here as it can also be part of
		// a binary indicator suffix.
		//
		// If the decimal prefix (#) was used without an explicit hex prefix ($, 0x),
		// the hex letter is likely part of an identifier name (e.g. #FIRST_SOLID).
		// A number suffix after digits, as in #1010b or #0Ah, is part of the number.
		if !*hasPrefix && l.cfg.DecimalPrefix != 0 && firstCharacter == l.cfg.DecimalPrefix {
			if literal.Len() < 2 || !l.numberSuffixFollows(r, literal.String()[1:]) {
				return false, false
			}
		}

		literal.WriteRune(r)
		return false, true

	case i == 0 && r == '$': // hex prefix
		// do not convert it to 0x prefix as it can also be used as reference
		// to the current program counter
		literal.WriteRune(r)
		*hasPrefix = true
		return false, true

	case i == 1 && (r == 'x' || r == 'X') &&
		(firstCharacter == '0' ||
			firstCharacter == l.cfg.DecimalPrefix && literal.String() == string(l.cfg.DecimalPrefix)+"0"): // hex prefix
		literal.WriteRune(r)
		*hasPrefix = true
		return false, true

	case i == 0 && r == '%': // binary prefix
		literal.WriteRune(r)
		*hasPrefix = true
		*isBinary = true

		return false, true

	case !*hasPrefix &&
		(r == 'h' || r == 'H') &&
		(firstCharacter != l.cfg.DecimalPrefix || literal.Len() > 1): // hex suffix

		l.addHexPrefix(literal)
		return true, false

	default:
		return false, false
	}
}

// numberSuffixFollows returns whether the letter r and the input that follows it
// complete a number with a base suffix. The digits argument is the number text
// before r, without a prefix. The function accepts hex digits that end with an
// h suffix, for example 0Ah, and binary digits that end with a b suffix, for
// example 1010b. An identifier character after the suffix rejects the number.
func (l *Lexer) numberSuffixFollows(r rune, digits string) bool {
	// Peek prevents a later UnreadRune call. Put r back before the peek and
	// read it again after the peek, so that the caller can still unread r.
	if err := l.reader.UnreadRune(); err != nil {
		return false
	}
	// The error is not important. Peek returns the bytes that are available.
	peeked, _ := l.reader.Peek(maxSuffixLookahead)
	text := string(peeked)
	if _, _, err := l.reader.ReadRune(); err != nil {
		return false
	}

	for i := range len(text) {
		c := rune(text[i])
		if isHexDigit(c) {
			continue
		}
		if c == 'h' || c == 'H' {
			return !isIdentifierCharacter(text, i+1)
		}
		break
	}

	if r != 'b' && r != 'B' {
		return false
	}
	if strings.Trim(digits, "01") != "" {
		return false
	}

	return !isIdentifierCharacter(text, 1)
}

// addHexPrefix adds a 0x hex number prefix, to allow Go to parse the number.
// This is used for numbers declared with a suffix like h.
func (l *Lexer) addHexPrefix(builder *strings.Builder) {
	literal := builder.String()
	builder.Reset()

	numberStart := 0
	if len(literal) > 0 {
		firstCharacter := rune(literal[0])
		if l.cfg.DecimalPrefix != 0 && firstCharacter == l.cfg.DecimalPrefix {
			builder.WriteRune(firstCharacter)
			numberStart = 1
		}
	}

	builder.WriteString("0x") // prepend hex prefix
	builder.WriteString(literal[numberStart:])
}

// readLiteral reads an identifier token.
func (l *Lexer) readLiteral(r rune) (token.Token, error) {
	var literal strings.Builder
	literal.Grow(64) // Pre-allocate for typical identifier length
	literal.WriteRune(r)
	pos := l.pos

	for {
		r, _, err := l.reader.ReadRune()
		if err != nil {
			if errors.Is(err, io.EOF) {
				// return the current identifier, the next read will fail and be EOF
				return l.newTokenPosition(token.Identifier, literal.String(), pos), nil
			}

			return token.Token{}, fmt.Errorf("%w: %w", ErrReadRune, err)
		}

		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '$' || r == '_' || r == '"' || r == '\'' {
			l.pos.Column++
			literal.WriteRune(r)
			continue
		}

		if err := l.reader.UnreadRune(); err != nil {
			return token.Token{}, fmt.Errorf("%w: %w", ErrUnreadRune, err)
		}
		return l.newTokenPosition(token.Identifier, literal.String(), pos), nil
	}
}

// readString reads an escaped string token.
func (l *Lexer) readString(quote rune) (token.Token, error) {
	var literal strings.Builder
	literal.Grow(128) // Pre-allocate for typical string length
	pos := l.pos
	literal.WriteRune(quote)
	escaped := false

	for {
		r, _, err := l.reader.ReadRune()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return token.Token{}, fmt.Errorf("%w: line %d column %d", ErrUnterminatedString, pos.Line, pos.Column)
			}

			return token.Token{}, fmt.Errorf("%w: %w", ErrReadRune, err)
		}

		if r == '\n' {
			return token.Token{}, fmt.Errorf("%w: line %d column %d", ErrUnterminatedString, pos.Line, pos.Column)
		}

		l.pos.Column++
		literal.WriteRune(r)

		// A backslash escapes the next character, also a backslash.
		switch {
		case escaped:
			escaped = false
		case r == '\\':
			escaped = true
		case r == quote:
			return l.newTokenPosition(token.Identifier, literal.String(), pos), nil
		}
	}
}

// readComment reads until the end of the comment/line or file.
func (l *Lexer) readComment(prefix rune) (token.Token, error) {
	pos := l.pos
	var literal strings.Builder
	literal.Grow(128)
	skipPrefixes := true

	for {
		r, _, err := l.reader.ReadRune()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return l.newTokenPosition(token.Comment, strings.TrimSpace(literal.String()), pos), nil
			}

			return token.Token{}, fmt.Errorf("%w: %w", ErrReadRune, err)
		}

		// The line end is not part of the comment. The next token is the EOL
		// token, thus a comment on the next line is a separate line.
		if r == '\n' {
			if err := l.reader.UnreadRune(); err != nil {
				return token.Token{}, fmt.Errorf("%w: %w", ErrUnreadRune, err)
			}
			return l.newTokenPosition(token.Comment, strings.TrimSpace(literal.String()), pos), nil
		}

		l.pos.Column++

		// skip multiple prefixes at the beginning of a comment for example when using //
		if skipPrefixes {
			if r == prefix {
				continue
			}

			skipPrefixes = false
		}

		literal.WriteRune(r)
	}
}

// newToken returns a new token with the current position and an empty value.
func (l *Lexer) newToken(tokenType token.Type) token.Token {
	return token.Token{
		Position: l.pos,
		Type:     tokenType,
		Value:    "",
	}
}

// followsOperand returns whether the current rune directly follows a number,
// an identifier, or a right parenthesis, without a space between them.
func (l *Lexer) followsOperand() bool {
	if !l.adjacent {
		return false
	}

	switch l.previous {
	case token.Number, token.Identifier, token.RightParentheses:
		return true
	default:
		return false
	}
}

// newTokenPosition returns a new token with the passed position and literal.
func (l *Lexer) newTokenPosition(tokenType token.Type, literal string, pos token.Position) token.Token {
	return token.Token{
		Position: pos,
		Type:     tokenType,
		Value:    literal,
	}
}

// isHexDigit returns whether r is a hexadecimal digit.
func isHexDigit(r rune) bool {
	return unicode.IsDigit(r) || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F'
}

// isIdentifierCharacter returns whether text has a letter, a digit, or an
// underscore at the index. An index after the end of text returns false.
func isIdentifierCharacter(text string, index int) bool {
	if index >= len(text) {
		return false
	}

	c := rune(text[index])

	return unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_'
}
