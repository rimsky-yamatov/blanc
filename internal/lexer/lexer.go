// Package lexer は Blanc のソースコードをトークン列に分解する。
//
// 文は改行で区切られる。ただし次の場合の改行は文の継続とみなし、NEWLINE を出さない。
//   - 直前のトークンが二項演算子・代入演算子・`,`・`(`・`[`・`{`・`.`・`..`・`->`・`@` のとき
//   - `(` または `[` の内側にいるとき
//   - 直前のトークンが NEWLINE のとき(連続する改行は 1 つにまとめる)
package lexer

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/rimsky-yamatov/blanc/internal/token"
)

// Error は字句解析エラー。
type Error struct {
	Pos token.Pos
	Msg string
}

func (e *Error) Error() string { return fmt.Sprintf("%s: %s", e.Pos, e.Msg) }

// Lexer は 1 ファイル分の字句解析器。
type Lexer struct {
	file string
	src  []byte

	off  int // 現在の読み取り位置(バイト)
	line int
	col  int // 文字(rune)単位の桁

	depth int // ( と [ の入れ子の深さ
	last  token.Kind
	toks  []token.Token
	errs  []*Error
}

// Tokenize はソース全体をトークン列に変換する。末尾は必ず EOF。
func Tokenize(file string, src []byte) ([]token.Token, []*Error) {
	lx := &Lexer{file: file, src: src, line: 1, col: 1, last: token.NEWLINE}
	lx.run()
	return lx.toks, lx.errs
}

func (lx *Lexer) pos() token.Pos { return token.Pos{File: lx.file, Line: lx.line, Col: lx.col} }

func (lx *Lexer) errorf(p token.Pos, format string, args ...any) {
	lx.errs = append(lx.errs, &Error{Pos: p, Msg: fmt.Sprintf(format, args...)})
}

func (lx *Lexer) peek(n int) byte {
	if lx.off+n < len(lx.src) {
		return lx.src[lx.off+n]
	}
	return 0
}

func (lx *Lexer) eof() bool { return lx.off >= len(lx.src) }

// advance は 1 バイト進める。改行と UTF-8 の継続バイトを考慮して行・桁を更新する。
func (lx *Lexer) advance() byte {
	c := lx.src[lx.off]
	lx.off++
	if c == '\n' {
		lx.line++
		lx.col = 1
	} else if c&0xC0 != 0x80 {
		lx.col++
	}
	return c
}

func (lx *Lexer) emit(k token.Kind, lit string, p token.Pos) {
	lx.toks = append(lx.toks, token.Token{Kind: k, Lit: lit, Pos: p})
	lx.last = k
}

// continuesLine は、直前のトークンがこの種類のとき改行を文の継続とみなすかを返す。
func continuesLine(k token.Kind) bool {
	switch k {
	case token.NEWLINE,
		token.PLUS, token.MINUS, token.STAR, token.SLASH, token.PERCENT,
		token.AMP, token.PIPE, token.CARET, token.TILDE, token.BANG,
		token.SHL, token.SHR, token.LAND, token.LOR,
		token.EQ, token.NEQ, token.LT, token.GT, token.LTE, token.GTE,
		token.ASSIGN, token.PLUS_ASSIGN, token.MINUS_ASSIGN, token.STAR_ASSIGN,
		token.SLASH_ASSIGN, token.PERCENT_ASSIGN, token.AMP_ASSIGN,
		token.PIPE_ASSIGN, token.CARET_ASSIGN, token.SHL_ASSIGN, token.SHR_ASSIGN,
		token.COMMA, token.LPAREN, token.LBRACK, token.LBRACE,
		token.DOT, token.DOTDOT, token.ARROW, token.AT:
		return true
	}
	return false
}

func (lx *Lexer) newline(p token.Pos) {
	if lx.depth > 0 || continuesLine(lx.last) {
		return
	}
	lx.emit(token.NEWLINE, "", p)
}

func (lx *Lexer) run() {
	for !lx.eof() {
		c := lx.peek(0)
		p := lx.pos()
		switch {
		case c == '\n':
			lx.advance()
			lx.newline(p)
		case c == ' ' || c == '\t' || c == '\r':
			lx.advance()
		case c == '/' && lx.peek(1) == '/':
			for !lx.eof() && lx.peek(0) != '\n' {
				lx.advance()
			}
		case c == '/' && lx.peek(1) == '*':
			lx.blockComment(p)
		case isLetter(c):
			lx.word(p)
		case isDigit(c):
			lx.number(p)
		case c == '\'':
			lx.char(p)
		case c == '"':
			lx.string(p)
		default:
			lx.operator(p)
		}
	}
	// ファイル末尾は改行があったものとして扱う。
	p := lx.pos()
	if lx.depth == 0 && lx.last != token.NEWLINE {
		lx.emit(token.NEWLINE, "", p)
	}
	lx.emit(token.EOF, "", p)
}

func (lx *Lexer) blockComment(p token.Pos) {
	lx.advance()
	lx.advance()
	for !lx.eof() {
		if lx.peek(0) == '*' && lx.peek(1) == '/' {
			lx.advance()
			lx.advance()
			return
		}
		// コメント内の改行も文の区切りとして扱う。
		if lx.peek(0) == '\n' {
			np := lx.pos()
			lx.advance()
			lx.newline(np)
			continue
		}
		lx.advance()
	}
	lx.errorf(p, "コメント /* が閉じられていません")
}

func (lx *Lexer) word(p token.Pos) {
	start := lx.off
	for !lx.eof() && (isLetter(lx.peek(0)) || isDigit(lx.peek(0))) {
		lx.advance()
	}
	w := string(lx.src[start:lx.off])
	if w == "asm" {
		lx.asmBlock(p)
		return
	}
	lx.emit(token.Lookup(w), w, p)
}

// asmBlock は asm { ... } の本文を生テキストとして読む。
// 本文は 65816 の命令をそのまま書く場所なので、Blanc の字句規則を適用しない。
func (lx *Lexer) asmBlock(p token.Pos) {
	for !lx.eof() && (lx.peek(0) == ' ' || lx.peek(0) == '\t' || lx.peek(0) == '\r' || lx.peek(0) == '\n') {
		lx.advance()
	}
	if lx.eof() || lx.peek(0) != '{' {
		lx.errorf(p, "asm の後には { が必要です")
		return
	}
	lx.advance()
	start := lx.off
	for !lx.eof() && lx.peek(0) != '}' {
		lx.advance()
	}
	if lx.eof() {
		lx.errorf(p, "asm ブロックが } で閉じられていません")
		return
	}
	body := string(lx.src[start:lx.off])
	lx.advance() // }
	lx.emit(token.ASM, body, p)
}

func (lx *Lexer) number(p token.Pos) {
	start := lx.off
	if lx.peek(0) == '0' && (lx.peek(1) == 'x' || lx.peek(1) == 'X') {
		lx.advance()
		lx.advance()
		n := 0
		for !lx.eof() && isHex(lx.peek(0)) {
			lx.advance()
			n++
		}
		if n == 0 {
			lx.errorf(p, "16 進数の桁がありません")
		}
	} else if lx.peek(0) == '0' && (lx.peek(1) == 'b' || lx.peek(1) == 'B') {
		lx.advance()
		lx.advance()
		n := 0
		for !lx.eof() && (lx.peek(0) == '0' || lx.peek(0) == '1') {
			lx.advance()
			n++
		}
		if n == 0 {
			lx.errorf(p, "2 進数の桁がありません")
		}
	} else {
		for !lx.eof() && isDigit(lx.peek(0)) {
			lx.advance()
		}
		// 1.5 は固定小数点数。0..128 の .. は範囲なので小数点とみなさない。
		if lx.peek(0) == '.' && isDigit(lx.peek(1)) {
			lx.advance()
			for !lx.eof() && isDigit(lx.peek(0)) {
				lx.advance()
			}
			lx.checkNumberEnd(p)
			lx.emit(token.FIXED, string(lx.src[start:lx.off]), p)
			return
		}
	}
	lx.checkNumberEnd(p)
	lx.emit(token.INT, string(lx.src[start:lx.off]), p)
}

// checkNumberEnd は 123abc のように数値の直後に英字が続く誤りを報告する。
func (lx *Lexer) checkNumberEnd(p token.Pos) {
	if !lx.eof() && (isLetter(lx.peek(0)) || isDigit(lx.peek(0))) {
		start := lx.off
		for !lx.eof() && (isLetter(lx.peek(0)) || isDigit(lx.peek(0))) {
			lx.advance()
		}
		lx.errorf(p, "数値の後に不正な文字 %q があります", string(lx.src[start:lx.off]))
	}
}

// escape はバックスラッシュの次の文字を読み、表す 1 バイトを返す。
func (lx *Lexer) escape(quote byte) (byte, bool) {
	p := lx.pos()
	if lx.eof() {
		return 0, false
	}
	c := lx.advance()
	switch c {
	case 'n':
		return '\n', true
	case 't':
		return '\t', true
	case 'r':
		return '\r', true
	case '0':
		return 0, true
	case '\\':
		return '\\', true
	case '\'', '"':
		if c == quote {
			return c, true
		}
	case 'x':
		if isHex(lx.peek(0)) && isHex(lx.peek(1)) {
			hi := hexVal(lx.advance())
			lo := hexVal(lx.advance())
			return hi<<4 | lo, true
		}
		lx.errorf(p, "\\x の後には 16 進数 2 桁が必要です")
		return 0, false
	}
	lx.errorf(p, "不明なエスケープシーケンス \\%c です", c)
	return 0, false
}

func (lx *Lexer) char(p token.Pos) {
	lx.advance() // '
	var val []byte
	for !lx.eof() && lx.peek(0) != '\'' && lx.peek(0) != '\n' {
		if lx.peek(0) == '\\' {
			lx.advance()
			if b, ok := lx.escape('\''); ok {
				val = append(val, b)
			}
			continue
		}
		val = append(val, lx.advance())
	}
	if lx.eof() || lx.peek(0) != '\'' {
		lx.errorf(p, "文字リテラルが ' で閉じられていません")
		return
	}
	lx.advance()
	if len(val) != 1 {
		if utf8.RuneCount(val) == 1 && len(val) > 1 {
			lx.errorf(p, "文字リテラルには 1 バイトの文字(ASCII)しか書けません")
		} else {
			lx.errorf(p, "文字リテラルには文字をちょうど 1 つ書いてください")
		}
		lx.emit(token.CHAR, "?", p)
		return
	}
	lx.emit(token.CHAR, string(val), p)
}

func (lx *Lexer) string(p token.Pos) {
	lx.advance() // "
	var sb strings.Builder
	for !lx.eof() && lx.peek(0) != '"' && lx.peek(0) != '\n' {
		if lx.peek(0) == '\\' {
			lx.advance()
			if b, ok := lx.escape('"'); ok {
				sb.WriteByte(b)
			}
			continue
		}
		sb.WriteByte(lx.advance())
	}
	if lx.eof() || lx.peek(0) != '"' {
		lx.errorf(p, "文字列が \" で閉じられていません")
		return
	}
	lx.advance()
	lx.emit(token.STRING, sb.String(), p)
}

type opDef struct {
	text string
	kind token.Kind
}

// 長いものから順に照合する。
var operators = []opDef{
	{"<<=", token.SHL_ASSIGN}, {">>=", token.SHR_ASSIGN},
	{"<<", token.SHL}, {">>", token.SHR}, {"&&", token.LAND}, {"||", token.LOR},
	{"==", token.EQ}, {"!=", token.NEQ}, {"<=", token.LTE}, {">=", token.GTE},
	{"+=", token.PLUS_ASSIGN}, {"-=", token.MINUS_ASSIGN}, {"*=", token.STAR_ASSIGN},
	{"/=", token.SLASH_ASSIGN}, {"%=", token.PERCENT_ASSIGN}, {"&=", token.AMP_ASSIGN},
	{"|=", token.PIPE_ASSIGN}, {"^=", token.CARET_ASSIGN},
	{"->", token.ARROW}, {"..", token.DOTDOT},
	{"+", token.PLUS}, {"-", token.MINUS}, {"*", token.STAR}, {"/", token.SLASH},
	{"%", token.PERCENT}, {"&", token.AMP}, {"|", token.PIPE}, {"^", token.CARET},
	{"~", token.TILDE}, {"!", token.BANG}, {"<", token.LT}, {">", token.GT},
	{"=", token.ASSIGN}, {"(", token.LPAREN}, {")", token.RPAREN},
	{"[", token.LBRACK}, {"]", token.RBRACK}, {"{", token.LBRACE}, {"}", token.RBRACE},
	{",", token.COMMA}, {".", token.DOT}, {"@", token.AT},
}

func (lx *Lexer) operator(p token.Pos) {
	rest := lx.src[lx.off:]
	for _, op := range operators {
		if len(rest) >= len(op.text) && string(rest[:len(op.text)]) == op.text {
			for range op.text {
				lx.advance()
			}
			switch op.kind {
			case token.LPAREN, token.LBRACK:
				lx.depth++
			case token.RPAREN, token.RBRACK:
				if lx.depth > 0 {
					lx.depth--
				}
			}
			lx.emit(op.kind, op.text, p)
			return
		}
	}
	r, size := utf8.DecodeRune(rest)
	for i := 0; i < size; i++ {
		lx.advance()
	}
	lx.errorf(p, "不正な文字 %q です", r)
}

func isLetter(c byte) bool { return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }
func isDigit(c byte) bool  { return c >= '0' && c <= '9' }
func isHex(c byte) bool {
	return isDigit(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func hexVal(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	default:
		return c - 'A' + 10
	}
}
