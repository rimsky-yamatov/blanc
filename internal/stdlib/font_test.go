package stdlib

import "testing"

func TestFontSize(t *testing.T) {
	if got := len(Font2BPP()); got != FontTiles*FontTileBytes {
		t.Errorf("サイズ: %d", got)
	}
}

func TestGlyphAConversion(t *testing.T) {
	// font8x8 の 'A' は 0C 1E 33 33 3F 33 33 00(最下位ビットが左端)。
	// SNES 向けにビットを反転すると 30 78 CC CC FC CC CC 00(最上位ビットが左端)になる。
	want := []byte{0x30, 0x78, 0xCC, 0xCC, 0xFC, 0xCC, 0xCC, 0x00}
	tile := Font2BPP()[int('A')*FontTileBytes:][:FontTileBytes]
	for row, w := range want {
		if tile[row*2] != w {
			t.Errorf("行 %d のプレーン 0: got %02X want %02X", row, tile[row*2], w)
		}
		if tile[row*2+1] != 0 {
			t.Errorf("行 %d のプレーン 1 が 0 ではありません: %02X", row, tile[row*2+1])
		}
	}
}

func TestControlCharactersAreBlank(t *testing.T) {
	f := Font2BPP()
	blank := func(c int) bool {
		for _, b := range f[c*FontTileBytes : (c+1)*FontTileBytes] {
			if b != 0 {
				return false
			}
		}
		return true
	}
	for c := 0; c < 0x20; c++ {
		if !blank(c) {
			t.Errorf("0x%02X が空白ではありません", c)
		}
	}
	if !blank(' ') || !blank(0x7F) {
		t.Error("空白と DEL が空白ではありません")
	}
	for c := 0x21; c < 0x7F; c++ {
		if blank(c) {
			t.Errorf("0x%02X '%c' に字形がありません", c, c)
		}
	}
}

func TestReverseBits(t *testing.T) {
	cases := map[byte]byte{0x00: 0x00, 0x01: 0x80, 0x80: 0x01, 0x0C: 0x30, 0xFF: 0xFF, 0xA5: 0xA5, 0x0F: 0xF0}
	for in, want := range cases {
		if got := reverseBits(in); got != want {
			t.Errorf("reverseBits(%02X) = %02X, want %02X", in, got, want)
		}
	}
}
