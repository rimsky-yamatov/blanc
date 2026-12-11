package manifest

import (
	"strings"
	"testing"
)

func TestParseFull(t *testing.T) {
	src := `
# コメント
[package]
name    = "my-game"
version = "0.2.0"

[rom]
title   = "MY GAME #1"   # 文字列中の # はコメントではない
mapping = "lorom"
size    = "2MBIT"
region  = "pal"
`
	m, err := Parse("blanc.toml", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if m.Package.Name != "my-game" || m.Package.Version != "0.2.0" {
		t.Errorf("package: %+v", m.Package)
	}
	if m.ROM.Title != "MY GAME #1" || m.ROM.Size != "2mbit" || m.ROM.Region != "pal" {
		t.Errorf("rom: %+v", m.ROM)
	}
	if m.ROM.SizeInBytes() != 256*1024 {
		t.Errorf("サイズ: %d", m.ROM.SizeInBytes())
	}
}

func TestDefaultsApplied(t *testing.T) {
	m, err := Parse("blanc.toml", []byte("[package]\nname = \"hello_world\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if m.ROM.Title != "HELLO WORLD" || m.ROM.Mapping != "lorom" || m.ROM.Size != "1mbit" || m.ROM.Region != "ntsc" {
		t.Errorf("既定値: %+v", m.ROM)
	}
}

func TestEncodeRoundTrip(t *testing.T) {
	m := Default("roundtrip")
	m2, err := Parse("blanc.toml", []byte(m.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	if *m != *m2 {
		t.Errorf("往復で値が変わりました\n %+v\n %+v", m, m2)
	}
}

func TestDefaultTitle(t *testing.T) {
	cases := map[string]string{
		"hello":                      "HELLO",
		"my-game_2":                  "MY GAME 2",
		"abcdefghijklmnopqrstuvwxyz": "ABCDEFGHIJKLMNOPQRSTU",
		"日本語":                        "BLANC GAME",
	}
	for in, want := range cases {
		if got := DefaultTitle(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestErrors(t *testing.T) {
	cases := []struct{ src, want string }{
		{"[rom]\ntitle = \"X\"\n", "package.name"},
		{"[package]\nname = \"Bad Name\"\n", "英小文字"},
		{"[package]\nname = \"1abc\"\n", "英小文字"},
		{"[package]\nname = \"a\"\n[rom]\ntitle = \"ABCDEFGHIJKLMNOPQRSTUVWXYZ\"\n", "21 文字まで"},
		{"[package]\nname = \"a\"\n[rom]\ntitle = \"ゲーム\"\n", "ASCII"},
		{"[package]\nname = \"a\"\n[rom]\nmapping = \"hirom\"\n", "lorom のみ"},
		{"[package]\nname = \"a\"\n[rom]\nsize = \"3mbit\"\n", "2 のべき乗"},
		{"[package]\nname = \"a\"\n[rom]\nregion = \"jp\"\n", "ntsc か pal"},
		{"[package]\nname = a\n", "囲んだ文字列"},
		{"[package]\nname = \"a\"\nname = \"b\"\n", "重複"},
		{"[deps]\n", "不明なセクション"},
		{"[package]\nfoo = \"x\"\n", "不明なキー"},
		{"name = \"a\"\n", "どのセクションにも"},
		{"[package\n", "閉じられていません"},
		{"[package]\nname\n", "key = value"},
	}
	for _, c := range cases {
		_, err := Parse("blanc.toml", []byte(c.src))
		if err == nil {
			t.Errorf("%q: エラーになりませんでした", c.src)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q:\n got:  %v\n want: %q を含む", c.src, err, c.want)
		}
	}
}

func TestErrorHasLineNumber(t *testing.T) {
	_, err := Parse("blanc.toml", []byte("[package]\nname = \"a\"\n\n[rom]\nsize = \"9mbit\"\n"))
	if err == nil || !strings.HasPrefix(err.Error(), "blanc.toml:5:") {
		t.Errorf("行番号: %v", err)
	}
}
