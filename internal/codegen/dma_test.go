package codegen

import "testing"

func TestDMA(t *testing.T) {
	r := runProgram(t, `
use dma
rom u8[] TILES = [0x11,0x11, 0x22,0x22, 0x33,0x33, 0x44,0x44, 0x55,0x55]
rom u8[] COLORS = [0x00,0x7C, 0xE0,0x03, 0x1F,0x00]
wram u8[544] oam_buf
wram u8[8] wbuf
fn main() {
  u16 i
  for i in 0..544 { oam_buf[i] = u8(i * 3) }
  for i in 0..8 { wbuf[i] = 0xAA + (u8(i) >> 1) * 0x11 }
  dma.vram(0x1000, &TILES[0], 10)
  dma.vram(0x2000, far *u8(&wbuf[0]), 8)
  dma.vram(0x3000, &TILES[0], 0)
  dma.cgram(5, &COLORS[0], 6)
  dma.oam(far *u8(&oam_buf[0]))
  loop { wait_vblank() }
}
`, 6)
	for i, w := range []uint16{0x1111, 0x2222, 0x3333, 0x4444, 0x5555} {
		if got := r.em.VRAMWord(0x1000 + i); got != w {
			t.Errorf("VRAM[%04X] = %04X, want %04X", 0x1000+i, got, w)
		}
	}
	for i, w := range []uint16{0xAAAA, 0xBBBB, 0xCCCC, 0xDDDD} {
		if got := r.em.VRAMWord(0x2000 + i); got != w {
			t.Errorf("VRAM[%04X] = %04X, want %04X", 0x2000+i, got, w)
		}
	}
	if got := r.em.VRAMWord(0x3000); got != 0 {
		t.Errorf("長さ 0 の転送で VRAM が書かれた: %04X", got)
	}
	for i, w := range []uint16{0x7C00, 0x03E0, 0x001F} {
		if got := r.em.CGRAMColor(5 + i); got != w {
			t.Errorf("CGRAM[%d] = %04X, want %04X", 5+i, got, w)
		}
	}
	for i := 0; i < 512; i++ { // エミュレータの取得できる OAM は下位テーブルの 512 バイトまで
		if got := r.em.OAM[i]; got != byte(i*3) {
			t.Fatalf("OAM[%d] = %02X, want %02X", i, got, byte(i*3))
		}
	}
}
