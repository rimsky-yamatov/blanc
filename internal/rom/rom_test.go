package rom

import (
	"strings"
	"testing"
)

func build(t *testing.T, size int) *Image {
	t.Helper()
	im, err := New(size)
	if err != nil {
		t.Fatal(err)
	}
	return im
}

func TestNewSizes(t *testing.T) {
	for _, size := range []int{0x8000, 0x10000, 0x20000, 0x400000} {
		if _, err := New(size); err != nil {
			t.Errorf("%d: %v", size, err)
		}
	}
	for _, size := range []int{0, 1000, 0x8001, 0x18000, 0x4000} {
		if _, err := New(size); err == nil {
			t.Errorf("%d が通りました", size)
		}
	}
}

func TestWriteAndBounds(t *testing.T) {
	im := build(t, 0x20000)
	if im.NumBanks() != 4 {
		t.Fatalf("バンク数: %d", im.NumBanks())
	}
	if err := im.Write(1, 0x8000, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	data := im.Finalize()
	if data[0x8000] != 1 || data[0x8002] != 3 {
		t.Errorf("書き込み位置が違います: % X", data[0x8000:0x8003])
	}
	cases := []struct {
		bank int
		addr uint16
		n    int
		want string
	}{
		{4, 0x8000, 1, "範囲外"},
		{-1, 0x8000, 1, "範囲外"},
		{0, 0x7FFF, 1, "LoROM のバンク内"},
		{1, 0xFFFF, 2, "バンクの終わり"},
		{1, 0x8001, 1, "既に使われています"}, // 上で書いた領域
		{0, 0xFFC0, 1, "既に使われています"}, // ヘッダ領域
		{0, 0xFFBF, 2, "既に使われています"}, // ヘッダ領域にまたがる
	}
	for _, c := range cases {
		err := im.Write(c.bank, c.addr, make([]byte, c.n))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("Write(%d, %04X, %d): err = %v, want %q", c.bank, c.addr, c.n, err, c.want)
		}
	}
	// 失敗した書き込みは何も変えない
	if im.Finalize()[0x8001] != 2 {
		t.Error("失敗した書き込みが内容を壊しました")
	}
}

func TestFree(t *testing.T) {
	im := build(t, 0x8000)
	if got := im.Free(0); got != 0x8000-0x40 {
		t.Errorf("空き: %d", got)
	}
	im.Write(0, 0x9000, make([]byte, 0x100))
	// 最大の空きは $9100-$FFBF
	if got := im.Free(0); got != 0xFFC0-0x9100 {
		t.Errorf("空き: %X", got)
	}
}

func TestHeader(t *testing.T) {
	im := build(t, 0x20000)
	if err := im.SetHeader(Header{Title: "HELLO", Region: NTSC}); err != nil {
		t.Fatal(err)
	}
	d := im.Finalize()
	h := d[0x7FC0:]
	if string(h[:21]) != "HELLO                " {
		t.Errorf("タイトル: %q", h[:21])
	}
	if h[0x15] != 0x20 || h[0x16] != 0 || h[0x18] != 0 || h[0x19] != 0x01 {
		t.Errorf("ヘッダ: 地図 %02X 種類 %02X SRAM %02X 仕向地 %02X", h[0x15], h[0x16], h[0x18], h[0x19])
	}
	if h[0x17] != 7 { // 128KB = 2^7 KB
		t.Errorf("ROM サイズ欄: %d", h[0x17])
	}
}

func TestHeaderVariants(t *testing.T) {
	im := build(t, 0x8000)
	im.SetHeader(Header{Title: "X", Fast: true, Region: PAL})
	h := im.Finalize()[0x7FC0:]
	if h[0x15] != 0x30 || h[0x19] != 0x02 || h[0x17] != 5 { // 32KB = 2^5
		t.Errorf("FastROM/PAL: %02X %02X %d", h[0x15], h[0x19], h[0x17])
	}
	for _, bad := range []string{strings.Repeat("A", 22), "日本語", "tab\there"} {
		if err := im.SetHeader(Header{Title: bad}); err == nil {
			t.Errorf("タイトル %q が通りました", bad)
		}
	}
	for size, code := range map[int]byte{0x8000: 5, 0x10000: 6, 0x20000: 7, 0x40000: 8, 0x100000: 10, 0x400000: 12} {
		if got := romSizeCode(size); got != code {
			t.Errorf("romSizeCode(%d) = %d, want %d", size, got, code)
		}
	}
}

func TestVectors(t *testing.T) {
	im := build(t, 0x8000)
	im.SetVectors(Vectors{Reset: 0x8000, NMI: 0x8100, IRQ: 0x8200, COP: 0x8300, BRK: 0x8400, Abort: 0x8500})
	d := im.Finalize()
	word := func(addr int) uint16 { return uint16(d[addr-0x8000]) | uint16(d[addr-0x8000+1])<<8 }
	checks := map[int]uint16{
		0xFFFC: 0x8000, // エミュレーションの RESET
		0xFFFA: 0x8100, // エミュレーションの NMI
		0xFFEA: 0x8100, // ネイティブの NMI
		0xFFEE: 0x8200, 0xFFFE: 0x8200,
		0xFFE4: 0x8300, 0xFFF4: 0x8300,
		0xFFE6: 0x8400,
		0xFFE8: 0x8500, 0xFFF8: 0x8500,
	}
	for addr, want := range checks {
		if got := word(addr); got != want {
			t.Errorf("$%04X = %04X, want %04X", addr, got, want)
		}
	}
}

func TestChecksum(t *testing.T) {
	im := build(t, 0x20000)
	im.SetHeader(Header{Title: "SUM"})
	im.Write(0, 0x8000, []byte{0x12, 0x34, 0x56, 0x78})
	im.Write(3, 0xFFF0, []byte{0xAB, 0xCD})
	d := im.Finalize()
	h := d[0x7FC0:]
	comp := uint16(h[0x1C]) | uint16(h[0x1D])<<8
	sum := uint16(h[0x1E]) | uint16(h[0x1F])<<8
	if comp^sum != 0xFFFF {
		t.Errorf("補数 %04X とチェックサム %04X が補い合っていません", comp, sum)
	}
	// 完成したイメージ全体の合計が、ヘッダのチェックサムと一致する(SNES の規約)
	if got := Checksum(d); got != sum {
		t.Errorf("イメージ全体の合計 %04X がチェックサム %04X と違います", got, sum)
	}
	// Finalize を繰り返しても同じ結果
	d2 := im.Finalize()
	if string(d) != string(d2) {
		t.Error("Finalize が冪等ではありません")
	}
}
