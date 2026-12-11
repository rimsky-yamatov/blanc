package stdlib

// FontTiles は組み込みフォントのタイル数。ASCII コード 0x00〜0x7F がそのままタイル番号になる。
const FontTiles = 128

// FontTileBytes は 2bpp の 8x8 タイル 1 枚のバイト数。
const FontTileBytes = 16

// Font2BPP は組み込みフォントを SNES の 2bpp タイルデータに変換して返す(2048 バイト)。
//
// 2bpp のタイルは、1 行ごとに「ビットプレーン 0 のバイト、ビットプレーン 1 のバイト」を並べて 16 バイトになる。
// どちらも最上位ビット(bit 7)が左端のピクセル。font8x8 は最下位ビットが左端なので、ビットを反転する。
// 文字のピクセルはプレーン 0 だけを立てて値 1 にする(パレットの色 1 = 文字の色、色 0 = 背景)。
func Font2BPP() []byte {
	out := make([]byte, 0, FontTiles*FontTileBytes)
	for _, glyph := range font8x8 {
		for _, row := range glyph {
			out = append(out, reverseBits(row), 0)
		}
	}
	return out
}

func reverseBits(b byte) byte {
	var r byte
	for i := 0; i < 8; i++ {
		r = r<<1 | b&1
		b >>= 1
	}
	return r
}
