/*
 * blanc_emu: LakeSnes(MIT)のコアを、ブラウザ(WebAssembly)から使うための薄い入口。
 * blc run が配るページ(internal/webui)が、このモジュールの関数を呼ぶ。
 *
 *   blanc_alloc(n)              n バイトの領域(ROM の受け渡し用)
 *   blanc_load(rom, len)        ROM を読み込んでリセットする。成功なら 1
 *   blanc_frame()               1 フレーム進める(約 1/60 秒ぶん)
 *   blanc_pixels()              最後に描いた画面(512x480、1 ピクセル 4 バイトの RGBX)
 *   blanc_set_pad(port, state)  コントローラの状態(bit0 = B, Y, Select, Start, 上, 下, 左, 右, A, X, L, R)
 *   blanc_reset()               リセットする
 *   blanc_wram() / blanc_vram() メモリの先頭(デバッグ用)
 */
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

#include "snes.h"

#define EXPORT __attribute__((visibility("default")))

enum { WIDTH = 512, HEIGHT = 480 };

static Snes* snes;
static uint8_t* rom;
static uint8_t pixels[WIDTH * HEIGHT * 4];
static int16_t samples[2 * 800];

EXPORT uint8_t* blanc_alloc(int n) { return malloc(n); }

EXPORT int blanc_load(uint8_t* data, int length) {
  if (snes) snes_free(snes);
  free(rom);
  rom = malloc(length);
  memcpy(rom, data, length);
  snes = snes_init();
  if (!snes_loadRom(snes, rom, length)) {
    snes_free(snes);
    snes = NULL;
    return 0;
  }
  snes_reset(snes, true);
  snes_setPixelFormat(snes, pixelFormatRGBX);
  snes_setPixels(snes, pixels);
  snes_setSamples(snes, samples, 800);
  return 1;
}

EXPORT void blanc_reset(void) {
  if (snes) snes_reset(snes, true);
}

EXPORT void blanc_frame(void) {
  if (snes) snes_runFrame(snes);
}

EXPORT uint8_t* blanc_pixels(void) {
  if (snes) snes_setPixels(snes, pixels); /* 現在の画面を書き出す */
  return pixels;
}

EXPORT void blanc_set_pad(int port, int state) {
  if (!snes) return;
  if (port == 0) snes->input1->currentState = (uint16_t)state;
  if (port == 1) snes->input2->currentState = (uint16_t)state;
}

EXPORT uint8_t* blanc_wram(void) { return snes ? snes->ram : NULL; }
EXPORT uint8_t* blanc_vram(void) { return snes ? (uint8_t*)snes->ppu->vram : NULL; }
