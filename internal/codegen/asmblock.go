package codegen

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/rimsky-yamatov/blanc/internal/asm"
	"github.com/rimsky-yamatov/blanc/internal/ast"
)

// asm { ... } の本文は 65816 アセンブリ。1 行に 1 命令(ラベル定義と同じ行でもよい)。
//
//	; コメント              ; から行末まで
//	@loop:                 ラベルの定義(ブロックの中だけで有効。@ は省略してもよい)
//	lda #$12               即値  ($nn / 0xnn / %bbbb / 10 進 / 'c')
//	sta $2100              絶対アドレス(16 進の桁数か値の大きさで dp / abs / long を選ぶ)
//	lda $20,x   lda ($20),y   lda [$20],y   lda 3,s   lda (3,s),y   jmp ($1234)   mvn 1,2
//	bne @loop              ラベルへの分岐・ジャンプ(@loop+2 のように数を足せる)
//	lda #<@t  lda #>@t  lda #^@t    ラベルのアドレスの下位バイト / 上位バイト / バンク
//	lda.b #1   lda.w #1    即値や番地の幅を指定する(.b = 1 バイト、.w = 2 バイト、.l = 3 バイト)
//	.byte 1, 2   .word @t   .long @t    データ
//
// ブロックの入口では M・X はどちらも 16 ビット。rep / sep で変えると、ブロックの中の即値の幅は
// それに従う(xce・plp などのあとは不明になるので、.b / .w を付ける)。
// ブロックの出口では、コンパイラが rep #$30 を出して 16 ビットに戻す。
// スタックはブロックの前後でつり合わせること(rec 関数の中では、スタック相対の参照がずれる)。
type asmState struct {
	g      *gen
	s      *ast.AsmStmt
	prefix string
	line   int
	m, x   int // 1 = 16 ビット、0 = 8 ビット、-1 = 不明
}

func (g *gen) asmBlock(s *ast.AsmStmt) {
	g.canon()
	st := &asmState{g: g, s: s, prefix: g.label("asm") + "_", m: 1, x: 1}
	for i, raw := range strings.Split(s.Text, "\n") {
		st.line = i + 1
		st.parseLine(raw)
	}
	g.emit("REP", asm.I8(0x30))
	g.m16 = true
}

func (st *asmState) errorf(format string, args ...any) {
	st.g.errs = append(st.g.errs, fmt.Errorf("%s: asm の %d 行目: %s", st.s.P, st.line, fmt.Sprintf(format, args...)))
}

func (st *asmState) parseLine(raw string) {
	if i := strings.IndexByte(raw, ';'); i >= 0 {
		raw = raw[:i]
	}
	line := strings.TrimSpace(raw)
	for line != "" {
		// 先頭のラベル定義
		f := strings.Fields(line)[0]
		if strings.HasSuffix(f, ":") && len(f) > 1 {
			name := strings.TrimPrefix(strings.TrimSuffix(f, ":"), "@")
			st.g.a.Label(st.prefix + name)
			line = strings.TrimSpace(line[len(f):])
			continue
		}
		break
	}
	if line == "" {
		return
	}
	head, rest := line, ""
	if i := strings.IndexAny(line, " \t"); i >= 0 {
		head, rest = line[:i], strings.TrimSpace(line[i:])
	}
	if strings.HasPrefix(head, ".") {
		st.directive(strings.ToLower(head), rest)
		return
	}
	st.instruction(head, rest)
}

// value は数値か、ラベル(+ 数)。digits は 16 進で書かれたときの桁数(それ以外は 0)。
type asmValue struct {
	n      int
	label  string
	digits int
	pick   byte // 0 = そのまま、'<' = 下位バイト、'>' = 上位バイト、'^' = バンク
}

func (st *asmState) parseValue(text string) (asmValue, bool) {
	text = strings.TrimSpace(text)
	var v asmValue
	if text != "" && strings.ContainsRune("<>^", rune(text[0])) {
		v.pick = text[0]
		text = strings.TrimSpace(text[1:])
	}
	if text == "" {
		st.errorf("値がありません")
		return v, false
	}
	// ラベル(+ または - の数)
	if text[0] == '@' || isIdentStart(text[0]) {
		name, off := text, ""
		if i := strings.IndexAny(text, "+-"); i > 0 {
			name, off = text[:i], text[i:]
		}
		v.label = st.prefix + strings.TrimPrefix(strings.TrimSpace(name), "@")
		if off != "" {
			n, _, ok := parseNumber(strings.ReplaceAll(off, " ", "")[1:])
			if !ok {
				st.errorf("数が読めません: %q", off)
				return v, false
			}
			if off[0] == '-' {
				n = -n
			}
			v.n = n
		}
		return v, true
	}
	n, digits, ok := parseNumber(text)
	if !ok {
		st.errorf("値が読めません: %q", text)
		return v, false
	}
	v.n, v.digits = n, digits
	return v, true
}

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func parseNumber(t string) (n, digits int, ok bool) {
	t = strings.TrimSpace(t)
	neg := false
	if strings.HasPrefix(t, "-") {
		neg, t = true, strings.TrimSpace(t[1:])
	}
	var v int64
	var err error
	switch {
	case strings.HasPrefix(t, "$"):
		v, err = strconv.ParseInt(t[1:], 16, 64)
		digits = len(t) - 1
	case strings.HasPrefix(t, "0x"), strings.HasPrefix(t, "0X"):
		v, err = strconv.ParseInt(t[2:], 16, 64)
		digits = len(t) - 2
	case strings.HasPrefix(t, "%"):
		v, err = strconv.ParseInt(t[1:], 2, 64)
	case len(t) == 3 && t[0] == '\'' && t[2] == '\'':
		v = int64(t[1])
	default:
		v, err = strconv.ParseInt(t, 10, 64)
	}
	if err != nil {
		return 0, 0, false
	}
	if neg {
		v = -v
	}
	return int(v), digits, true
}

func (st *asmState) directive(d, rest string) {
	size := map[string]int{".byte": 1, ".db": 1, ".word": 2, ".dw": 2, ".long": 3, ".dl": 3}[d]
	if size == 0 {
		st.errorf("不明な指示 %s(.byte / .word / .long が使えます)", d)
		return
	}
	for _, part := range strings.Split(rest, ",") {
		v, ok := st.parseValue(part)
		if !ok {
			return
		}
		switch {
		case v.label != "" && size == 2:
			st.g.a.WordLabel(v.label, v.n)
		case v.label != "":
			st.errorf("ラベルは .word のデータにだけ使えます")
			return
		default:
			for i := 0; i < size; i++ {
				st.g.a.Byte(byte(v.n >> (8 * uint(i))))
			}
		}
	}
}

var (
	mDependent = map[string]bool{"ADC": true, "AND": true, "BIT": true, "CMP": true, "EOR": true, "LDA": true, "ORA": true, "SBC": true}
	xDependent = map[string]bool{"CPX": true, "CPY": true, "LDX": true, "LDY": true}
)

func supports(mn string, m asm.Mode) bool {
	_, ok := asm.Opcode(mn, m)
	return ok
}

func (st *asmState) instruction(head, rest string) {
	mn := strings.ToUpper(head)
	force := 0 // 1 / 2 / 3 バイト
	if i := strings.IndexByte(mn, '.'); i > 0 {
		switch mn[i:] {
		case ".B":
			force = 1
		case ".W":
			force = 2
		case ".L":
			force = 3
		default:
			st.errorf("不明な幅の指定 %q", head[i:])
			return
		}
		mn = mn[:i]
	}
	if len(asm.Modes(mn)) == 0 {
		st.errorf("不明な命令 %q", head)
		return
	}
	op, ok := st.operand(mn, rest, force)
	if !ok {
		return
	}
	st.g.emit(mn, op)
	st.track(mn, op)
}

// track は rep / sep による M・X の変化を追う。
func (st *asmState) track(mn string, op asm.Operand) {
	switch mn {
	case "REP", "SEP":
		bit := 1
		if mn == "SEP" {
			bit = 0
		}
		if op.Label != "" {
			st.m, st.x = -1, -1
			return
		}
		if op.Value&0x20 != 0 {
			st.m = bit
		}
		if op.Value&0x10 != 0 {
			st.x = bit
		}
	case "XCE", "PLP", "RTI":
		st.m, st.x = -1, -1
	}
}

func (st *asmState) build(mode asm.Mode, v asmValue) asm.Operand {
	if v.label == "" {
		return asm.Operand{Mode: mode, Value: v.n}
	}
	switch v.pick {
	case '<':
		return asm.Imm8Low(v.label, v.n)
	case '>':
		return asm.Imm8High(v.label, v.n)
	case '^':
		return asm.Imm8Bank(v.label, v.n)
	}
	return asm.Operand{Mode: mode, Label: v.label, Value: v.n}
}

// choose は候補のモード(小さい順)から、必要な大きさ以上で、命令が取れるものを選ぶ。
func (st *asmState) choose(mn string, cands []asm.Mode, v asmValue, force int, what string) (asm.Mode, bool) {
	want := 2
	if v.label == "" {
		switch {
		case v.digits > 0 && v.digits <= 2, v.digits == 0 && v.n >= -128 && v.n < 256:
			want = 1
		case v.digits > 4, v.digits == 0 && (v.n > 0xFFFF || v.n < -0x8000):
			want = 3
		}
	}
	if force != 0 {
		want = force
	}
	for _, m := range cands {
		if m.OperandSize() >= want && supports(mn, m) {
			if force != 0 && m.OperandSize() != force {
				continue
			}
			return m, true
		}
	}
	st.errorf("%s は %s の形で使えません", mn, what)
	return 0, false
}

func (st *asmState) operand(mn, text string, force int) (asm.Operand, bool) {
	text = strings.TrimSpace(text)
	lower := strings.ToLower(text)
	switch {
	case text == "":
		if supports(mn, asm.Imp) {
			return asm.Operand{Mode: asm.Imp}, true
		}
		if supports(mn, asm.Acc) {
			return asm.Operand{Mode: asm.Acc}, true
		}
		st.errorf("%s にはオペランドが必要です", mn)
		return asm.Operand{}, false
	case lower == "a" && supports(mn, asm.Acc):
		return asm.Operand{Mode: asm.Acc}, true
	case text[0] == '#':
		return st.immediate(mn, text[1:], force)
	case text[0] == '(':
		return st.indirect(mn, text, force)
	case text[0] == '[':
		return st.longIndirect(mn, text, force)
	}
	// 分岐
	if supports(mn, asm.Rel8) || supports(mn, asm.Rel16) {
		v, ok := st.parseValue(text)
		if !ok {
			return asm.Operand{}, false
		}
		if v.label == "" {
			st.errorf("%s の行き先はラベルで書いてください(例: %s @loop)", mn, strings.ToLower(mn))
			return asm.Operand{}, false
		}
		mode := asm.Rel8
		if !supports(mn, asm.Rel8) {
			mode = asm.Rel16
		}
		return st.build(mode, v), true
	}
	parts := strings.Split(text, ",")
	if len(parts) == 2 {
		suffix := strings.ToLower(strings.TrimSpace(parts[1]))
		var cands []asm.Mode
		what := ""
		switch suffix {
		case "x":
			cands, what = []asm.Mode{asm.DpX, asm.AbsX, asm.LongX}, "アドレス,X"
		case "y":
			cands, what = []asm.Mode{asm.DpY, asm.AbsY}, "アドレス,Y"
		case "s":
			cands, what = []asm.Mode{asm.SR}, "オフセット,S"
		default:
			if supports(mn, asm.Block) {
				a, ok1 := st.parseValue(parts[0])
				b, ok2 := st.parseValue(parts[1])
				if !ok1 || !ok2 {
					return asm.Operand{}, false
				}
				return asm.Operand{Mode: asm.Block, Value: a.n, Value2: b.n}, true
			}
			st.errorf("オペランドが読めません: %q", text)
			return asm.Operand{}, false
		}
		v, ok := st.parseValue(parts[0])
		if !ok {
			return asm.Operand{}, false
		}
		m, ok := st.choose(mn, cands, v, force, what)
		if !ok {
			return asm.Operand{}, false
		}
		return st.build(m, v), true
	}
	if len(parts) != 1 {
		st.errorf("オペランドが読めません: %q", text)
		return asm.Operand{}, false
	}
	v, ok := st.parseValue(text)
	if !ok {
		return asm.Operand{}, false
	}
	m, ok := st.choose(mn, []asm.Mode{asm.Dp, asm.Abs, asm.Long}, v, force, "アドレス")
	if !ok {
		return asm.Operand{}, false
	}
	return st.build(m, v), true
}

func (st *asmState) immediate(mn, text string, force int) (asm.Operand, bool) {
	v, ok := st.parseValue(text)
	if !ok {
		return asm.Operand{}, false
	}
	m8, m16 := supports(mn, asm.Imm8), supports(mn, asm.Imm16)
	mode := asm.Imm8
	switch {
	case force == 1:
		mode = asm.Imm8
	case force == 2:
		mode = asm.Imm16
	case m8 && !m16:
	case m16 && !m8:
		mode = asm.Imm16
	case m8 && m16:
		flag := -1
		switch {
		case mDependent[mn]:
			flag = st.m
		case xDependent[mn]:
			flag = st.x
		}
		if flag < 0 {
			st.errorf("%s の即値の幅が不明です(.b か .w を付けてください。例: %s.w #1)", mn, strings.ToLower(mn))
			return asm.Operand{}, false
		}
		if flag == 1 {
			mode = asm.Imm16
		}
	default:
		st.errorf("%s は即値を取れません", mn)
		return asm.Operand{}, false
	}
	if !supports(mn, mode) {
		st.errorf("%s は %s で使えません", mn, mode)
		return asm.Operand{}, false
	}
	if v.label != "" && v.pick == 0 && mode == asm.Imm16 {
		return asm.Imm16Label(v.label, v.n), true
	}
	if v.label != "" && v.pick == 0 {
		return asm.Imm8Low(v.label, v.n), true
	}
	return st.build(mode, v), true
}

func (st *asmState) indirect(mn, text string, force int) (asm.Operand, bool) {
	end := strings.LastIndexByte(text, ')')
	if end < 0 {
		st.errorf("( が閉じていません")
		return asm.Operand{}, false
	}
	inner, tail := text[1:end], strings.ToLower(strings.ReplaceAll(text[end+1:], " ", ""))
	parts := strings.Split(inner, ",")
	var cands []asm.Mode
	what := ""
	switch {
	case len(parts) == 2 && strings.EqualFold(strings.TrimSpace(parts[1]), "s") && tail == ",y":
		cands, what = []asm.Mode{asm.SRIndY}, "(オフセット,S),Y"
	case len(parts) == 2 && strings.EqualFold(strings.TrimSpace(parts[1]), "x") && tail == "":
		cands, what = []asm.Mode{asm.DpIndX, asm.IndX}, "(アドレス,X)"
	case len(parts) == 1 && tail == ",y":
		cands, what = []asm.Mode{asm.DpIndY}, "(アドレス),Y"
	case len(parts) == 1 && tail == "":
		cands, what = []asm.Mode{asm.DpInd, asm.Ind}, "(アドレス)"
	default:
		st.errorf("間接アドレスが読めません: %q", text)
		return asm.Operand{}, false
	}
	v, ok := st.parseValue(parts[0])
	if !ok {
		return asm.Operand{}, false
	}
	m, ok := st.choose(mn, cands, v, force, what)
	if !ok {
		return asm.Operand{}, false
	}
	return st.build(m, v), true
}

func (st *asmState) longIndirect(mn, text string, force int) (asm.Operand, bool) {
	end := strings.LastIndexByte(text, ']')
	if end < 0 {
		st.errorf("[ が閉じていません")
		return asm.Operand{}, false
	}
	tail := strings.ToLower(strings.ReplaceAll(text[end+1:], " ", ""))
	cands, what := []asm.Mode{asm.DpIndL, asm.IndL}, "[アドレス]"
	if tail == ",y" {
		cands, what = []asm.Mode{asm.DpIndLY}, "[アドレス],Y"
	} else if tail != "" {
		st.errorf("間接アドレスが読めません: %q", text)
		return asm.Operand{}, false
	}
	v, ok := st.parseValue(text[1:end])
	if !ok {
		return asm.Operand{}, false
	}
	m, ok := st.choose(mn, cands, v, force, what)
	if !ok {
		return asm.Operand{}, false
	}
	return st.build(m, v), true
}
