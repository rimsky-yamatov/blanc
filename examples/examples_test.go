// Package examples はサンプルがすべて読み込めて型検査を通ることを確かめるテストだけを持つ。
package examples

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rimsky-yamatov/blanc/internal/project"
)

func TestAllExamplesLoad(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(e.Name(), "blanc.toml")); err != nil {
			continue
		}
		n++
		t.Run(e.Name(), func(t *testing.T) {
			pkg, errs := project.Load(e.Name())
			for _, err := range errs {
				t.Error(err)
			}
			if pkg == nil || len(errs) > 0 {
				return
			}
			if pkg.Manifest.Package.Name != e.Name() {
				t.Errorf("パッケージ名 %q がディレクトリ名と違います", pkg.Manifest.Package.Name)
			}
			// 構文だけでなく、型検査も通ること
			if _, cerrs := pkg.Check(); len(cerrs) > 0 {
				for _, err := range cerrs {
					t.Error(err)
				}
			}
		})
	}
	if n < 10 {
		t.Errorf("サンプルが %d 個しかありません", n)
	}
}

// TestEmbedFilesExist は embed で参照しているファイルが assets/ にあることを確かめる。
func TestEmbedFilesExist(t *testing.T) {
	matches, _ := filepath.Glob("*/blanc.toml")
	for _, m := range matches {
		dir := filepath.Dir(m)
		pkg, errs := project.Load(dir)
		if len(errs) > 0 {
			continue // TestAllExamplesLoad で報告される
		}
		for _, path := range embedPaths(pkg) {
			if _, err := os.Stat(filepath.Join(pkg.AssetsDir(), path)); err != nil {
				t.Errorf("%s: embed %q のファイルが assets/ にありません", dir, path)
			}
		}
	}
}
