// Package rom は LoROM の ROM イメージ(.sfc)を組み立てる。
//
// バンク n はファイル内の n*0x8000 から 32KB で、CPU からは $n:8000-$n:FFFF に見える。
// バンク 0 の末尾($00:FFC0-$00:FFFF)は、内部ヘッダと割り込みベクタのために予約される。
package rom

import (
	"fmt"
	"strings"
)

const (
	// BankSize は LoROM の 1 バンクの大きさ。
	BankSize = 0x8000
	// BankBase はバンク内のアドレスの先頭($8000)。
	BankBase = 0x8000

	// HeaderAddr は内部ヘッダの先頭アドレス($00:FFC0)。
	HeaderAddr = 0xFFC0
	// ReservedStart はバンク 0 で、ヘッダとベクタのために予約された領域の先頭。
	ReservedStart = HeaderAddr

	// TitleLen はタイトル欄の長さ。
	TitleLen = 21
)

// Region は仕向地。
type Region int

const (
	NTSC Region = iota
	PAL
)

// Header は内部ヘッダの内容。
type Header struct {
	Title  string // ASCII 21 文字まで。足りない分は空白で埋める
	Fast   bool   // FastROM(ROM の読み出しを 3.58MHz にする)の宣言
	Region Region
}

// Vectors は割り込みベクタ(すべて $00 バンクの 16 ビットアドレス)。
type Vectors struct {
	Reset uint16 // エミュレーションモードのリセット(電源投入時に使われる)
	NMI   uint16 // ネイティブモードの NMI
	IRQ   uint16 // ネイティブモードの IRQ
	COP   uint16
	BRK   uint16
	// Abort は未使用。
	Abort uint16
}

// Image は組み立て中の ROM イメージ。
type Image struct {
	data []byte
	used []bool // バイトごとに、書き込み済みかどうか(重なりの検出用)
}

// New は size バイトの空のイメージを作る。size は 32KB 以上の 2 のべき乗。
func New(size int) (*Image, error) {
	if size < BankSize || size&(size-1) != 0 {
		return nil, fmt.Errorf("ROM サイズ %d バイトは 32KB 以上の 2 のべき乗にしてください", size)
	}
	im := &Image{data: make([]byte, size), used: make([]bool, size)}
	for i := ReservedStart - BankBase; i < BankSize; i++ {
		im.used[i] = true // ヘッダとベクタの領域は、コードやデータを置けない
	}
	return im, nil
}

// NumBanks はバンク数。
func (im *Image) NumBanks() int { return len(im.data) / BankSize }

// Size は ROM 全体のバイト数。
func (im *Image) Size() int { return len(im.data) }

// offset は (バンク, アドレス) をファイル内の位置にする。
func (im *Image) offset(bank int, addr uint16) (int, error) {
	if bank < 0 || bank >= im.NumBanks() {
		return 0, fmt.Errorf("バンク %d は ROM の範囲外です(0〜%d)", bank, im.NumBanks()-1)
	}
	if addr < BankBase {
		return 0, fmt.Errorf("アドレス $%04X は LoROM のバンク内($8000〜$FFFF)にありません", addr)
	}
	return bank*BankSize + int(addr-BankBase), nil
}

// Write は $bank:addr から data を書き込む。範囲外や、書き込み済みの領域との重なりはエラー。
func (im *Image) Write(bank int, addr uint16, data []byte) error {
	off, err := im.offset(bank, addr)
	if err != nil {
		return err
	}
	if int(addr-BankBase)+len(data) > BankSize {
		return fmt.Errorf("$%02X:%04X から %d バイトはバンクの終わりを超えます", bank, addr, len(data))
	}
	for i := range data {
		if im.used[off+i] {
			return fmt.Errorf("$%02X:%04X は既に使われています(ヘッダ・ベクタ、または別のデータと重なっています)", bank, int(addr)+i)
		}
	}
	copy(im.data[off:], data)
	for i := range data {
		im.used[off+i] = true
	}
	return nil
}

// Free はバンク内で、まだ書き込まれていない連続領域のうち最大のものの大きさを返す(配置の診断用)。
func (im *Image) Free(bank int) int {
	best, run := 0, 0
	for i := 0; i < BankSize; i++ {
		if im.used[bank*BankSize+i] {
			run = 0
			continue
		}
		run++
		if run > best {
			best = run
		}
	}
	return best
}

// SetHeader は内部ヘッダを書き込む(チェックサムは Finalize で計算する)。
func (im *Image) SetHeader(h Header) error {
	if len(h.Title) > TitleLen {
		return fmt.Errorf("タイトルは %d 文字までです(%d 文字)", TitleLen, len(h.Title))
	}
	for _, r := range h.Title {
		if r < 0x20 || r > 0x7E {
			return fmt.Errorf("タイトルには ASCII の表示可能文字だけを使ってください")
		}
	}
	base := HeaderAddr - BankBase
	title := h.Title + strings.Repeat(" ", TitleLen-len(h.Title))
	copy(im.data[base:], title)

	mapMode := byte(0x20) // LoROM
	if h.Fast {
		mapMode |= 0x10
	}
	im.data[base+0x15] = mapMode
	im.data[base+0x16] = 0x00 // カートリッジの種類:ROM のみ
	im.data[base+0x17] = romSizeCode(len(im.data))
	im.data[base+0x18] = 0x00 // SRAM なし
	if h.Region == PAL {
		im.data[base+0x19] = 0x02 // ヨーロッパ
	} else {
		im.data[base+0x19] = 0x01 // 北米(NTSC)
	}
	im.data[base+0x1A] = 0x00 // 開発者 ID(拡張ヘッダなし)
	im.data[base+0x1B] = 0x00 // バージョン
	return nil
}

// romSizeCode はヘッダの ROM サイズ欄の値(2^n キロバイトの n)。
func romSizeCode(size int) byte {
	n := byte(0)
	for 1<<n < size/1024 {
		n++
	}
	return n
}

// SetVectors は割り込みベクタを書き込む。
func (im *Image) SetVectors(v Vectors) {
	base := 0xFFE0 - BankBase
	put := func(addr int, val uint16) {
		im.data[base+addr-0xFFE0] = byte(val)
		im.data[base+addr-0xFFE0+1] = byte(val >> 8)
	}
	// ネイティブモード
	put(0xFFE4, v.COP)
	put(0xFFE6, v.BRK)
	put(0xFFE8, v.Abort)
	put(0xFFEA, v.NMI)
	put(0xFFEE, v.IRQ)
	// エミュレーションモード(電源投入時はこちらで動き出す)
	put(0xFFF4, v.COP)
	put(0xFFF8, v.Abort)
	put(0xFFFA, v.NMI)
	put(0xFFFC, v.Reset)
	put(0xFFFE, v.IRQ)
}

// Finalize はチェックサムを計算してヘッダに書き込み、完成したイメージを返す。
func (im *Image) Finalize() []byte {
	base := HeaderAddr - BankBase
	// 計算中は補数 = 0xFFFF、チェックサム = 0x0000 として合計する。
	im.data[base+0x1C], im.data[base+0x1D] = 0xFF, 0xFF
	im.data[base+0x1E], im.data[base+0x1F] = 0x00, 0x00
	sum := Checksum(im.data)
	comp := sum ^ 0xFFFF
	im.data[base+0x1C], im.data[base+0x1D] = byte(comp), byte(comp>>8)
	im.data[base+0x1E], im.data[base+0x1F] = byte(sum), byte(sum>>8)
	out := make([]byte, len(im.data))
	copy(out, im.data)
	return out
}

// Checksum は全バイトの合計の下位 16 ビット。
func Checksum(data []byte) uint16 {
	var s uint32
	for _, b := range data {
		s += uint32(b)
	}
	return uint16(s)
}
