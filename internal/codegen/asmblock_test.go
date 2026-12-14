package codegen

import "testing"

func TestInlineAsm(t *testing.T) {
	r := runProgram(t, `
wram u8 b1
wram u8 b2
zp u8 z
fn main() {
  z = 0
  asm {
    sep #$30         ; 8 ビット
    ldx #$00
    lda #0
  @loop:
    inc
    inx
    cpx #$05
    bne @loop
    sta $20          ; zp の先頭 = z
    rep #$30
    lda #$1234
    sta $7e3000
    lda #$00FF
    clc
    adc #1
    sta $7e3002
    ldx #2
    lda #$BEEF
    sta $7e3004,x    ; long,X
    lda.w #@tbl
    ldy #0
    bra @after
  @tbl: .byte 1, 2, 3
  @after:
    lda @tbl         ; abs のラベル参照(DBR = 0)
    sta $7e3008
    lda ($20)        ; (dp) 間接
  }
  b1 = z + 1
  asm { lda #7 }
  b2 = 9
  loop { wait_vblank() }
}
`, 3)
	w := func(a int) int { return int(r.em.WRAM[a]) | int(r.em.WRAM[a+1])<<8 }
	if got := w(0x3000); got != 0x1234 {
		t.Errorf("$7E:3000 = %04X", got)
	}
	if got := w(0x3002); got != 0x100 {
		t.Errorf("$7E:3002 = %04X", got)
	}
	if got := w(0x3006); got != 0xBEEF {
		t.Errorf("$7E:3006 = %04X", got)
	}
	if got := w(0x3008); got&0xFF != 1 {
		t.Errorf("ラベル参照 = %04X", got)
	}
	r.expectVars(map[string]int{"z": 5, "b1": 6, "b2": 9})
}

func TestInlineAsmErrors(t *testing.T) {
	for _, c := range []struct{ name, body string }{
		{"mnemonic", "foo $20"},
		{"label", "bra @nowhere"},
		{"mode", "sta #1"},
		{"width", "xce\n lda #1"},
		{"value", "lda #$12345"},
	} {
		_, errs := compile(t, "fn main() { asm { "+c.body+" } }\n")
		if len(errs) == 0 {
			t.Errorf("%s: エラーになりませんでした", c.name)
		}
	}
}
