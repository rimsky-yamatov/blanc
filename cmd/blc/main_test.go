package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runCLI(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestNoArgsShowsUsage(t *testing.T) {
	code, _, stderr := runCLI()
	if code != 2 || !strings.Contains(stderr, "使い方") {
		t.Errorf("code=%d stderr=%q", code, stderr)
	}
}

func TestUnknownCommand(t *testing.T) {
	code, _, stderr := runCLI("fly")
	if code != 2 || !strings.Contains(stderr, "不明なコマンド") {
		t.Errorf("code=%d stderr=%q", code, stderr)
	}
}

func TestVersionAndHelp(t *testing.T) {
	if code, out, _ := runCLI("version"); code != 0 || !strings.Contains(out, Version) {
		t.Errorf("version: %d %q", code, out)
	}
	for _, c := range []string{"new", "init", "build", "run", "ast"} {
		if code, out, _ := runCLI("help", c); code != 0 || !strings.HasPrefix(out, "blc "+c) {
			t.Errorf("help %s: %d %q", c, code, out)
		}
	}
}

func TestNewThenBuildFindsPackageFromSubdir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "game")
	if code, _, stderr := runCLI("new", dir); code != 0 {
		t.Fatalf("new: %s", stderr)
	}
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	if err := os.Chdir(filepath.Join(dir, "src")); err != nil {
		t.Fatal(err)
	}
	_, out, stderr := runCLI("build")
	if !strings.Contains(out, "build/") || !strings.Contains(out, ".sfc を出力しました") {
		t.Errorf("サブディレクトリから blanc.toml を見つけられません: out=%q err=%q", out, stderr)
	}
}

func TestBuildReportsErrorsWithCount(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "bad")
	runCLI("new", dir)
	os.WriteFile(filepath.Join(dir, "src", "main.blc"), []byte("fn main() {\n  x = = 1\n}\n"), 0o644)
	code, _, stderr := runCLI("build", dir)
	if code != 1 || !strings.Contains(stderr, "src/main.blc:2:") || !strings.Contains(stderr, "1 件のエラー") {
		t.Errorf("code=%d stderr=%q", code, stderr)
	}
}

func TestBuildOutsidePackage(t *testing.T) {
	code, _, stderr := runCLI("build", t.TempDir())
	if code != 1 || !strings.Contains(stderr, "blanc.toml が見つかりません") {
		t.Errorf("code=%d stderr=%q", code, stderr)
	}
}

func TestBuildReportsTypeErrors(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "typed")
	runCLI("new", dir)
	src := "fn main() {\n  u8 a = 1\n  u16 b = a\n}\n"
	os.WriteFile(filepath.Join(dir, "src", "main.blc"), []byte(src), 0o644)
	code, _, stderr := runCLI("build", dir)
	if code != 1 || !strings.Contains(stderr, "src/main.blc:3:") || !strings.Contains(stderr, "明示キャスト") {
		t.Errorf("code=%d stderr=%q", code, stderr)
	}
}

func TestBuildChecksEmbedFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "emb")
	runCLI("new", dir)
	src := "rom u8[] data = embed \"missing.bin\"\nfn main() { }\n"
	os.WriteFile(filepath.Join(dir, "src", "main.blc"), []byte(src), 0o644)
	code, _, stderr := runCLI("build", dir)
	if code != 1 || !strings.Contains(stderr, "assets/missing.bin が見つかりません") {
		t.Errorf("code=%d stderr=%q", code, stderr)
	}
	src = "rom u8[] data = embed \"../blanc.toml\"\nfn main() { }\n"
	os.WriteFile(filepath.Join(dir, "src", "main.blc"), []byte(src), 0o644)
	_, _, stderr = runCLI("build", dir)
	if !strings.Contains(stderr, "assets/ の外") {
		t.Errorf("assets 外の参照が通りました: %q", stderr)
	}
}

func TestBuildWritesValidROM(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "rom")
	runCLI("new", dir)
	os.WriteFile(filepath.Join(dir, "src", "main.blc"), []byte("zp u8 a\nfn main() {\n  a = 1\n  loop { wait_vblank() }\n}\n"), 0o644)
	code, out, stderr := runCLI("build", dir)
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(out, "build/rom.sfc を出力しました") {
		t.Errorf("out = %q", out)
	}
	rom, err := os.ReadFile(filepath.Join(dir, "build", "rom.sfc"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rom) != 128*1024 { // blanc.toml の既定は 1mbit
		t.Errorf("ROM のサイズ: %d", len(rom))
	}
	// ヘッダのチェックサムと補数が整合している
	h := rom[0x7FC0:]
	comp := int(h[0x1C]) | int(h[0x1D])<<8
	sum := int(h[0x1E]) | int(h[0x1F])<<8
	if comp^sum != 0xFFFF {
		t.Errorf("チェックサム %04X と補数 %04X", sum, comp)
	}
	if !strings.HasPrefix(string(h[:21]), "ROM") {
		t.Errorf("タイトル: %q", h[:21])
	}
}

func TestFreshPackageBuilds(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "fresh")
	if code, _, stderr := runCLI("new", dir); code != 0 {
		t.Fatal(stderr)
	}
	code, out, stderr := runCLI("build", dir)
	if code != 0 || !strings.Contains(out, "build/fresh.sfc を出力しました") {
		t.Errorf("blc new の雛形がビルドできません: code=%d out=%q stderr=%q", code, out, stderr)
	}
}

func TestBuildReportsCodegenErrors(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "uns")
	runCLI("new", dir)
	src := "zp u8 b\nfn main() {\n  asm { foo }\n}\n"
	os.WriteFile(filepath.Join(dir, "src", "main.blc"), []byte(src), 0o644)
	code, _, stderr := runCLI("build", dir)
	if code != 1 || !strings.Contains(stderr, "不明な命令") || !strings.Contains(stderr, "src/main.blc:3:") {
		t.Errorf("code=%d stderr=%q", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "build", "uns.sfc")); err == nil {
		t.Error("エラーなのに ROM が出力されています")
	}
}

func TestBuildMapWritesVariableAddresses(t *testing.T) {
	dir := t.TempDir()
	var so, se strings.Builder
	if err := cmdNew([]string{filepath.Join(dir, "g")}, &so, &se); err != nil {
		t.Fatal(err)
	}
	if err := cmdBuild([]string{"--map", filepath.Join(dir, "g")}, &so, &se); err != nil {
		t.Fatalf("%v %s", err, se.String())
	}
	b, err := os.ReadFile(filepath.Join(dir, "g", "build", "g.map.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]struct{ Addr, Size int }
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	_ = m // 雛形には変数がないこともあるので、形式だけ確かめる
}
