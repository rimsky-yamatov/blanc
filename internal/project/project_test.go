package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestNewCreatesLoadablePackage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mygame")
	if err := New(dir, "mygame"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"blanc.toml", "src/main.blc", "assets/.gitkeep", ".gitignore"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("%s がありません", p)
		}
	}
	pkg, errs := Load(dir)
	if len(errs) > 0 {
		t.Fatalf("雛形が読み込めません: %v", errs)
	}
	if pkg.Manifest.ROM.Title != "MYGAME" {
		t.Errorf("タイトル: %q", pkg.Manifest.ROM.Title)
	}
	if !strings.HasSuffix(filepath.ToSlash(pkg.OutputPath()), "mygame/build/mygame.sfc") {
		t.Errorf("出力先: %s", pkg.OutputPath())
	}
}

func TestNewRefusesNonEmptyDir(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "x.txt"), "x")
	if err := New(dir, "abc"); err == nil || !strings.Contains(err.Error(), "空ではありません") {
		t.Errorf("err = %v", err)
	}
}

func TestNewRejectsBadName(t *testing.T) {
	if err := New(filepath.Join(t.TempDir(), "x"), "Bad Name"); err == nil {
		t.Error("不正な名前が通りました")
	}
}

func TestInitKeepsExistingFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "src", "main.blc"), "fn main() { }\n")
	write(t, filepath.Join(dir, ".gitignore"), "*.tmp")
	if err := Init(dir, "existing"); err != nil {
		t.Fatal(err)
	}
	src, _ := os.ReadFile(filepath.Join(dir, "src", "main.blc"))
	if string(src) != "fn main() { }\n" {
		t.Error("既存の main.blc が上書きされました")
	}
	gi, _ := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if string(gi) != "*.tmp\nbuild/\n" {
		t.Errorf(".gitignore: %q", gi)
	}
	if err := Init(dir, "existing"); err == nil {
		t.Error("2 回目の init がエラーになりません")
	}
}

func makePkg(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "blanc.toml"), "[package]\nname = \"t\"\n")
	for name, src := range files {
		write(t, filepath.Join(dir, "src", name), src)
	}
	return dir
}

func TestLoadModules(t *testing.T) {
	dir := makePkg(t, map[string]string{
		"main.blc":   "use ppu, player\nfn main() {\n  player.update()\n}\n",
		"player.blc": "use util\nfn update() { }\n",
		"util.blc":   "fn clamp(u8 v) -> u8 { return v }\n",
		"notes.txt":  "無視される",
	})
	pkg, errs := Load(dir)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if got := strings.Join(pkg.ModuleNames(), ","); got != "main,player,util" {
		t.Errorf("モジュール: %s", got)
	}
}

func TestLoadErrors(t *testing.T) {
	cases := []struct {
		files map[string]string
		want  string
	}{
		{map[string]string{"other.blc": "fn f() { }\n"}, "src/main.blc がありません"},
		{map[string]string{"main.blc": "fn start() { }\n"}, "fn main() がありません"},
		{map[string]string{"main.blc": "fn main(u8 a) { }\n"}, "引数・戻り値"},
		{map[string]string{"main.blc": "use enemy\nfn main() { }\n"}, "src/enemy.blc がありません"},
		{map[string]string{"main.blc": "use main\nfn main() { }\n"}, "自分自身"},
		{map[string]string{"main.blc": "use ppu, ppu\nfn main() { }\n"}, "重複"},
		{map[string]string{"main.blc": "fn main() { }\n", "a.blc": "use main\n"}, "main モジュールは use できません"},
		{map[string]string{"main.blc": "fn main() { }\n", "ppu.blc": ""}, "標準モジュール"},
		{map[string]string{"main.blc": "fn main() { }\n", "loop.blc": ""}, "予約語"},
		{map[string]string{"main.blc": "fn main() { }\n", "my-mod.blc": ""}, "モジュール名として使えません"},
	}
	for _, c := range cases {
		_, errs := Load(makePkg(t, c.files))
		found := false
		for _, e := range errs {
			if strings.Contains(e.Error(), c.want) {
				found = true
			}
		}
		if !found {
			t.Errorf("%v: %q を含むエラーがありません: %v", c.files, c.want, errs)
		}
	}
}

func TestSyntaxErrorInMainDoesNotAddMissingMain(t *testing.T) {
	dir := makePkg(t, map[string]string{"main.blc": "fn main() {\n  x = = 1\n}\n"})
	_, errs := Load(dir)
	if len(errs) != 1 {
		t.Fatalf("エラーは構文エラー 1 件だけのはず: %v", errs)
	}
	if !strings.Contains(errs[0].Error(), "src/main.blc:2:") {
		t.Errorf("位置: %v", errs[0])
	}
}

func TestLoadWithoutManifest(t *testing.T) {
	_, errs := Load(t.TempDir())
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "blanc.toml が見つかりません") {
		t.Errorf("%v", errs)
	}
}
