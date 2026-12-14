// Package project はパッケージ(blanc.toml と src/ 以下の .blc)の読み込みと、
// blc new / blc init による雛形作成を扱う。
package project

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/check"
	"github.com/rimsky-yamatov/blanc/internal/manifest"
	"github.com/rimsky-yamatov/blanc/internal/parser"
	"github.com/rimsky-yamatov/blanc/internal/token"
)

// StdModules は標準モジュールの名前。use でファイルを探さずに読み込まれる。
var StdModules = map[string]bool{"ppu": true, "dma": true, "joy": true}

// SourceExt はソースファイルの拡張子。
const SourceExt = ".blc"

// Package は読み込んだパッケージ。
type Package struct {
	Dir      string
	Manifest *manifest.Manifest
	Modules  map[string]*ast.File // モジュール名(ファイル名から拡張子を除いたもの) → 構文木

	broken map[string]bool // 構文エラーのあったモジュール
}

// SrcDir はソースディレクトリのパス。
func (p *Package) SrcDir() string { return filepath.Join(p.Dir, "src") }

// AssetsDir は埋め込みファイルを置くディレクトリのパス。
func (p *Package) AssetsDir() string { return filepath.Join(p.Dir, "assets") }

// OutputPath は blc build が出力する ROM のパス。
func (p *Package) OutputPath() string {
	return filepath.Join(p.Dir, "build", p.Manifest.Package.Name+".sfc")
}

// ModuleNames はモジュール名を名前順で返す。
func (p *Package) ModuleNames() []string {
	names := make([]string, 0, len(p.Modules))
	for n := range p.Modules {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// posError はソース位置付きのエラー。
type posError struct {
	pos token.Pos
	msg string
}

func (e *posError) Error() string { return fmt.Sprintf("%s: %s", e.pos, e.msg) }

// Load は dir のパッケージを読み込み、構文解析とモジュール構成の検査を行う。
// エラーがあっても、読み込めた分の Package を返す。
func Load(dir string) (*Package, []error) {
	m, err := manifest.Load(dir)
	if err != nil {
		return nil, []error{err}
	}
	pkg := &Package{Dir: dir, Manifest: m, Modules: map[string]*ast.File{}, broken: map[string]bool{}}

	entries, err := os.ReadDir(pkg.SrcDir())
	if err != nil {
		return pkg, []error{fmt.Errorf("src ディレクトリを読めません: %v", err)}
	}
	var errs []error
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), SourceExt) {
			continue
		}
		name := strings.TrimSuffix(e.Name(), SourceExt)
		path := filepath.Join(pkg.SrcDir(), e.Name())
		rel := filepath.ToSlash(filepath.Join("src", e.Name()))
		if msg := checkModuleName(name); msg != "" {
			errs = append(errs, fmt.Errorf("%s: %s", rel, msg))
			continue
		}
		src, err := os.ReadFile(path)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		f, perrs := parser.ParseFile(rel, src)
		errs = append(errs, perrs...)
		pkg.Modules[name] = f
		if len(perrs) > 0 {
			pkg.broken[name] = true
		}
	}
	if _, ok := pkg.Modules["main"]; !ok {
		errs = append(errs, fmt.Errorf("src/main.blc がありません(エントリポイントが必要です)"))
		return pkg, errs
	}
	errs = append(errs, pkg.checkUses()...)
	errs = append(errs, pkg.checkMain()...)
	return pkg, errs
}

// checkModuleName はファイル名がモジュール名として使えるかを調べ、使えなければ理由を返す。
func checkModuleName(name string) string {
	if name == "" {
		return "ファイル名が空です"
	}
	for i, c := range name {
		ok := c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (i > 0 && c >= '0' && c <= '9')
		if !ok {
			return fmt.Sprintf("ファイル名 %q はモジュール名として使えません(英字・数字・_ のみ、先頭は英字か _)", name)
		}
	}
	if k := token.Lookup(name); k != token.IDENT || name == "asm" {
		return fmt.Sprintf("ファイル名 %q は予約語なのでモジュール名に使えません", name)
	}
	if StdModules[name] {
		return fmt.Sprintf("ファイル名 %q は標準モジュールと同じ名前なので使えません", name)
	}
	return ""
}

// checkUses は use で指定されたモジュールが存在するかを調べる。
func (p *Package) checkUses() []error {
	var errs []error
	for _, name := range p.ModuleNames() {
		f := p.Modules[name]
		seen := map[string]bool{}
		for _, d := range f.Decls {
			u, ok := d.(*ast.UseDecl)
			if !ok {
				continue
			}
			for _, id := range u.Names {
				switch {
				case seen[id.Name]:
					errs = append(errs, &posError{id.P, fmt.Sprintf("モジュール %s を重複して use しています", id.Name)})
				case id.Name == name:
					errs = append(errs, &posError{id.P, "自分自身は use できません"})
				case id.Name == "main":
					errs = append(errs, &posError{id.P, "main モジュールは use できません"})
				case StdModules[id.Name]:
				case p.Modules[id.Name] != nil:
				default:
					errs = append(errs, &posError{id.P, fmt.Sprintf("モジュール %s が見つかりません(src/%s.blc がありません)", id.Name, id.Name)})
				}
				seen[id.Name] = true
			}
		}
	}
	return errs
}

// checkMain は main モジュールに引数・戻り値のない fn main があるかを調べる。
func (p *Package) checkMain() []error {
	f := p.Modules["main"]
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "main" {
			continue
		}
		if len(fn.Params) > 0 || fn.Result != nil || fn.Rec {
			return []error{&posError{fn.P, "main は引数・戻り値・rec のない fn main() として定義してください"}}
		}
		return nil
	}
	if p.broken["main"] {
		// 構文エラーで fn main が読めなかった可能性があるので、重ねて報告しない。
		return nil
	}
	return []error{fmt.Errorf("src/main.blc に fn main() がありません")}
}

// Check はパッケージ全体を型検査する。Load が成功した後に呼ぶ。
func (p *Package) Check() (*check.Info, []error) {
	return check.Check(p.Modules, check.Config{
		EmbedSize: p.embedSize,
		ROMBanks:  p.Manifest.ROM.SizeInBytes() / check.ROMBankSize,
	})
}

// ReadAsset は assets/ 以下のファイルの内容を返す(embed 用)。assets/ の外は参照できない。
func (p *Package) ReadAsset(path string) ([]byte, error) {
	if _, err := p.embedSize(path); err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(p.AssetsDir(), filepath.Clean(filepath.FromSlash(path))))
}

// embedSize は assets/ 以下のファイルの大きさを返す。assets/ の外は参照できない。
func (p *Package) embedSize(path string) (int, error) {
	clean := filepath.Clean(filepath.FromSlash(path))
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return 0, fmt.Errorf("assets/ の外のファイルは埋め込めません")
	}
	st, err := os.Stat(filepath.Join(p.AssetsDir(), clean))
	if err != nil {
		return 0, fmt.Errorf("assets/%s が見つかりません", filepath.ToSlash(clean))
	}
	if st.IsDir() {
		return 0, fmt.Errorf("assets/%s はディレクトリです", filepath.ToSlash(clean))
	}
	return int(st.Size()), nil
}
