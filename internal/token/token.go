// Package token は Blanc の字句(トークン)の種類と位置情報を定義する。
package token

import "fmt"

// Kind はトークンの種類。
type Kind int

const (
	ILLEGAL Kind = iota
	EOF
	NEWLINE // 文の区切り

	// 値を持つトークン
	IDENT    // frame, Sprite
	TYPENAME // u8 i8 u16 i16 u24 bool fx8_8
	INT      // 10 0x1F 0b1010
	FIXED    // 1.5(fx8_8 用)
	CHAR     // 'A'
	STRING   // "HELLO"
	ASM      // asm { ... } の本文(生テキスト)

	// 演算子・区切り記号
	PLUS    // +
	MINUS   // -
	STAR    // *
	SLASH   // /
	PERCENT // %
	AMP     // &
	PIPE    // |
	CARET   // ^
	TILDE   // ~
	BANG    // !
	SHL     // <<
	SHR     // >>
	LAND    // &&
	LOR     // ||

	EQ  // ==
	NEQ // !=
	LT  // <
	GT  // >
	LTE // <=
	GTE // >=

	ASSIGN         // =
	PLUS_ASSIGN    // +=
	MINUS_ASSIGN   // -=
	STAR_ASSIGN    // *=
	SLASH_ASSIGN   // /=
	PERCENT_ASSIGN // %=
	AMP_ASSIGN     // &=
	PIPE_ASSIGN    // |=
	CARET_ASSIGN   // ^=
	SHL_ASSIGN     // <<=
	SHR_ASSIGN     // >>=

	LPAREN // (
	RPAREN // )
	LBRACK // [
	RBRACK // ]
	LBRACE // {
	RBRACE // }
	COMMA  // ,
	DOT    // .
	DOTDOT // ..
	ARROW  // ->
	AT     // @

	// キーワード
	keywordBegin
	FN
	REC
	RETURN
	IF
	ELSE
	WHILE
	LOOP
	FOR
	IN
	BREAK
	CONTINUE
	CONST
	REG
	ZP
	WRAM
	FAR
	ROM
	STRUCT
	USE
	ON
	EMBED
	TRUE
	FALSE
	keywordEnd
)

var names = map[Kind]string{
	ILLEGAL: "ILLEGAL", EOF: "EOF", NEWLINE: "改行",
	IDENT: "識別子", TYPENAME: "型名", INT: "整数", FIXED: "固定小数点数",
	CHAR: "文字", STRING: "文字列", ASM: "asm",
	PLUS: "+", MINUS: "-", STAR: "*", SLASH: "/", PERCENT: "%",
	AMP: "&", PIPE: "|", CARET: "^", TILDE: "~", BANG: "!",
	SHL: "<<", SHR: ">>", LAND: "&&", LOR: "||",
	EQ: "==", NEQ: "!=", LT: "<", GT: ">", LTE: "<=", GTE: ">=",
	ASSIGN: "=", PLUS_ASSIGN: "+=", MINUS_ASSIGN: "-=", STAR_ASSIGN: "*=",
	SLASH_ASSIGN: "/=", PERCENT_ASSIGN: "%=", AMP_ASSIGN: "&=",
	PIPE_ASSIGN: "|=", CARET_ASSIGN: "^=", SHL_ASSIGN: "<<=", SHR_ASSIGN: ">>=",
	LPAREN: "(", RPAREN: ")", LBRACK: "[", RBRACK: "]", LBRACE: "{", RBRACE: "}",
	COMMA: ",", DOT: ".", DOTDOT: "..", ARROW: "->", AT: "@",
	FN: "fn", REC: "rec", RETURN: "return", IF: "if", ELSE: "else",
	WHILE: "while", LOOP: "loop", FOR: "for", IN: "in", BREAK: "break",
	CONTINUE: "continue", CONST: "const", REG: "reg", ZP: "zp", WRAM: "wram",
	FAR: "far", ROM: "rom", STRUCT: "struct", USE: "use", ON: "on",
	EMBED: "embed", TRUE: "true", FALSE: "false",
}

func (k Kind) String() string {
	if s, ok := names[k]; ok {
		return s
	}
	return fmt.Sprintf("Kind(%d)", int(k))
}

// IsKeyword はキーワードかどうかを返す。
func (k Kind) IsKeyword() bool { return k > keywordBegin && k < keywordEnd }

var keywords map[string]Kind

func init() {
	keywords = make(map[string]Kind)
	for k := keywordBegin + 1; k < keywordEnd; k++ {
		keywords[names[k]] = k
	}
	// asm は本文を生テキストとして読むため、字句解析器が個別に扱う。
}

// TypeNames は予約された組み込み型名。
var TypeNames = map[string]bool{
	"u8": true, "i8": true, "u16": true, "i16": true,
	"u24": true, "bool": true, "fx8_8": true,
}

// Lookup は識別子の綴りからキーワード・型名・識別子のいずれかを返す。
func Lookup(s string) Kind {
	if k, ok := keywords[s]; ok {
		return k
	}
	if TypeNames[s] {
		return TYPENAME
	}
	return IDENT
}

// Pos はソース上の位置(1 始まり)。
type Pos struct {
	File string
	Line int
	Col  int
}

func (p Pos) String() string {
	if p.File == "" {
		return fmt.Sprintf("%d:%d", p.Line, p.Col)
	}
	return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Col)
}

// Token は字句解析の結果の 1 単位。
type Token struct {
	Kind Kind
	Lit  string // 識別子名・数値の綴り・文字列の中身(エスケープ解決済み)・asm 本文
	Pos  Pos
}

func (t Token) String() string {
	switch t.Kind {
	case IDENT, TYPENAME, INT, FIXED:
		return fmt.Sprintf("%s(%s)", t.Kind, t.Lit)
	case STRING:
		return fmt.Sprintf("%s(%q)", t.Kind, t.Lit)
	}
	return t.Kind.String()
}
