package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/rimsky-yamatov/blanc/internal/manifest"
)

// MainTemplate は blc new / init が作る src/main.blc。
const MainTemplate = `// Blanc へようこそ。
// blc build で build/ に .sfc を作り、blc run でブラウザ上で動かせます。

use ppu

fn main() {
  ppu.mode(0)
  ppu.print(2, 2, "HELLO, BLANC!")
  ppu.screen_on()
  loop {
    wait_vblank()
  }
}
`

const gitignoreLine = "build/"

// ValidateName はパッケージ名として使えるかを調べる。
func ValidateName(name string) error {
	m := manifest.Default(name)
	_, err := manifest.Parse(manifest.FileName, []byte(m.Encode()))
	if err != nil {
		var me *manifest.Error
		if errors.As(err, &me) {
			return errors.New(me.Msg)
		}
		return err
	}
	return nil
}

// New は dir に新しいパッケージを作る(blc new)。dir は存在しないか空でなければならない。
func New(dir, name string) error {
	if err := ValidateName(name); err != nil {
		return err
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return fmt.Errorf("%s は既に存在し、空ではありません(既存のディレクトリには blc init を使ってください)", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return scaffold(dir, name)
}

// Init は既存のディレクトリ dir をパッケージにする(blc init)。
// 既にある src/main.blc は上書きしない。
func Init(dir, name string) error {
	if err := ValidateName(name); err != nil {
		return fmt.Errorf("%v(ディレクトリ名 %q をパッケージ名に使えないので、blc init <名前> で指定してください)", err, name)
	}
	if _, err := os.Stat(filepath.Join(dir, manifest.FileName)); err == nil {
		return fmt.Errorf("%s は既にあります", manifest.FileName)
	}
	return scaffold(dir, name)
}

func scaffold(dir, name string) error {
	m := manifest.Default(name)
	if err := os.WriteFile(filepath.Join(dir, manifest.FileName), []byte(m.Encode()), 0o644); err != nil {
		return err
	}
	for _, sub := range []string{"src", "assets"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return err
		}
	}
	keep := filepath.Join(dir, "assets", ".gitkeep")
	if _, err := os.Stat(keep); os.IsNotExist(err) {
		if err := os.WriteFile(keep, nil, 0o644); err != nil {
			return err
		}
	}
	mainPath := filepath.Join(dir, "src", "main.blc")
	if _, err := os.Stat(mainPath); os.IsNotExist(err) {
		if err := os.WriteFile(mainPath, []byte(MainTemplate), 0o644); err != nil {
			return err
		}
	}
	return ensureGitignore(filepath.Join(dir, ".gitignore"))
}

// ensureGitignore は .gitignore に build/ を追加する(既にあれば何もしない)。
func ensureGitignore(path string) error {
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == gitignoreLine || strings.TrimSpace(line) == "/"+gitignoreLine {
			return nil
		}
	}
	text := string(data)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	text += gitignoreLine + "\n"
	return os.WriteFile(path, []byte(text), 0o644)
}
