/*
 * snestest: LakeSnes(MIT)のエミュレータコアで ROM を指定フレーム数だけ実行し、
 * メモリの内容をファイルに書き出す、テスト用のコマンドラインツール。
 *
 * 使い方:
 *   snestest <rom.sfc> <出力ディレクトリ> <フレーム数> [joy1=0xMASK@FRAME ...]
 *
 * joy1=0x0080@10 は、10 フレーム目からコントローラ 1 の A ボタン(joy.A = 0x0080)を押す、の意味。
 * MASK は Blanc の joy モジュールの定数と同じビット配置(B=0x8000 ... R=0x0010)。
 * 0 を指定すると、そのフレームからすべてのボタンを離す。
 *
 * 出力: wram.bin(128KB) vram.bin(64KB) cgram.bin(512B) oam.bin(544B)、
 *       frame.bin(最後に描画された画面。512x480、1 ピクセル 4 バイトの XRGB)と、標準出力に cpu の状態。
 */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <stdint.h>

#include "snes.h"

#define MAX_EVENTS 64

typedef struct {
  int frame;
  int mask;
} JoyEvent;

static uint8_t* readFile(const char* path, int* length) {
  FILE* f = fopen(path, "rb");
  if (!f) return NULL;
  fseek(f, 0, SEEK_END);
  *length = (int)ftell(f);
  fseek(f, 0, SEEK_SET);
  uint8_t* data = malloc(*length);
  if (fread(data, 1, *length, f) != (size_t)*length) {
    free(data);
    fclose(f);
    return NULL;
  }
  fclose(f);
  return data;
}

static int writeFile(const char* dir, const char* name, const void* data, size_t n) {
  char path[1024];
  snprintf(path, sizeof path, "%s/%s", dir, name);
  FILE* f = fopen(path, "wb");
  if (!f) return 0;
  fwrite(data, 1, n, f);
  fclose(f);
  return 1;
}

/* Blanc の joy 定数(B=0x8000 が最上位)を、エミュレータのシリアル順(bit0 = B)に直す */
static uint16_t toState(int mask) {
  uint16_t state = 0;
  for (int i = 0; i < 12; i++) {
    if (mask & (0x8000 >> i)) state |= 1 << i;
  }
  return state;
}

int main(int argc, char** argv) {
  if (argc < 4) {
    fprintf(stderr, "使い方: %s <rom.sfc> <出力ディレクトリ> <フレーム数> [joy1=0xMASK@FRAME ...]\n", argv[0]);
    return 2;
  }
  int length = 0;
  uint8_t* rom = readFile(argv[1], &length);
  if (!rom) {
    fprintf(stderr, "ROM を読めません: %s\n", argv[1]);
    return 2;
  }
  int frames = atoi(argv[3]);

  JoyEvent events[MAX_EVENTS];
  int nevents = 0;
  for (int i = 4; i < argc && nevents < MAX_EVENTS; i++) {
    int mask, frame;
    if (sscanf(argv[i], "joy1=%i@%d", &mask, &frame) == 2) {
      events[nevents].mask = mask;
      events[nevents].frame = frame;
      nevents++;
    } else {
      fprintf(stderr, "引数を解釈できません: %s\n", argv[i]);
      return 2;
    }
  }

  Snes* snes = snes_init();
  if (!snes_loadRom(snes, rom, length)) {
    fprintf(stderr, "ROM を読み込めません\n");
    return 1;
  }
  snes_reset(snes, true);

  /* 描画とサンプルの出力先(使わないが、コアが書き込むので用意する) */
  static uint8_t pixels[512 * 480 * 4];
  static int16_t samples[2 * 800];
  snes_setPixelFormat(snes, pixelFormatXRGB);
  snes_setPixels(snes, pixels);
  snes_setSamples(snes, samples, 800);

  for (int f = 0; f < frames; f++) {
    for (int e = 0; e < nevents; e++) {
      if (events[e].frame == f) snes->input1->currentState = toState(events[e].mask);
    }
    snes_runFrame(snes);
  }

  uint16_t vram[0x8000];
  memcpy(vram, snes->ppu->vram, sizeof vram);
  int ok = 1;
  ok &= writeFile(argv[2], "wram.bin", snes->ram, 0x20000);
  ok &= writeFile(argv[2], "vram.bin", vram, sizeof vram);
  ok &= writeFile(argv[2], "cgram.bin", snes->ppu->cgram, 0x200);
  ok &= writeFile(argv[2], "oam.bin", snes->ppu->oam, sizeof snes->ppu->oam);
  snes_setPixels(snes, pixels); /* 現在の画面を pixels に書き出す */
  ok &= writeFile(argv[2], "frame.bin", pixels, sizeof pixels);
  if (!ok) {
    fprintf(stderr, "出力ディレクトリに書き込めません: %s\n", argv[2]);
    return 1;
  }
  printf("frames=%d pc=%02X:%04X a=%04X x=%04X y=%04X sp=%04X\n", frames,
         snes->cpu->k, snes->cpu->pc, snes->cpu->a, snes->cpu->x, snes->cpu->y, snes->cpu->sp);
  snes_free(snes);
  free(rom);
  return 0;
}
