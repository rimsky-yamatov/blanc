// blc は Blanc 言語のコマンドラインツール。
//
//	blc new <名前>     新しいパッケージのディレクトリを作る
//	blc init [名前]    カレントディレクトリをパッケージにする
//	blc build          src/ をコンパイルして build/<名前>.sfc を出力する
//	blc run            ビルドしてブラウザのエミュレータで実行する
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/check"
	"github.com/rimsky-yamatov/blanc/internal/codegen"
	"github.com/rimsky-yamatov/blanc/internal/manifest"
	"github.com/rimsky-yamatov/blanc/internal/parser"
	"github.com/rimsky-yamatov/blanc/internal/project"
)

// Version は blc のバージョン。
const Version = "0.1.0-dev"

const usage = `blc - Blanc 言語ツール ` + Version + `

使い方:
  blc new <名前>         新しいパッケージのディレクトリを作る
  blc init [名前]        カレントディレクトリをパッケージにする
  blc build [オプション] src/ をコンパイルして build/<名前>.sfc を出力する
  blc run [オプション]   ビルドしてブラウザのエミュレータで実行する
  blc version            バージョンを表示する
  blc help <コマンド>    コマンドの詳しい説明を表示する

開発用:
  blc ast <ファイル>     .blc ファイルの構文木を表示する
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// exitError は終了コード付きのエラー。
type exitError struct{ code int }

func (e exitError) Error() string { return fmt.Sprintf("exit %d", e.code) }

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	cmd, rest := args[0], args[1:]
	var err error
	switch cmd {
	case "new":
		err = cmdNew(rest, stdout, stderr)
	case "init":
		err = cmdInit(rest, stdout, stderr)
	case "build":
		err = cmdBuild(rest, stdout, stderr)
	case "run":
		err = cmdRun(rest, stdout, stderr)
	case "ast":
		err = cmdAST(rest, stdout, stderr)
	case "version", "--version", "-v":
		fmt.Fprintln(stdout, "blc", Version)
	case "help", "--help", "-h":
		return cmdHelp(rest, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "blc: 不明なコマンド %q です\n\n%s", cmd, usage)
		return 2
	}
	var ee exitError
	if errors.As(err, &ee) {
		return ee.code
	}
	if err != nil {
		fmt.Fprintln(stderr, "blc:", err)
		return 1
	}
	return 0
}

var helps = map[string]string{
	"new": `blc new <名前>

<名前> ディレクトリを作り、パッケージの雛形を生成します。
  <名前>/blanc.toml      マニフェスト
  <名前>/src/main.blc    エントリポイント
  <名前>/assets/         埋め込むファイルの置き場所
`,
	"init": `blc init [名前]

カレントディレクトリをパッケージにします。名前を省略するとディレクトリ名を使います。
既にある src/main.blc は上書きしません。
`,
	"build": `blc build [--release] [--map] [--listing] [ディレクトリ]

パッケージをコンパイルして build/<名前>.sfc を出力します。
ディレクトリを省略すると、カレントディレクトリから上へ blanc.toml を探します。
  --release   最適化を有効にする(将来用に予約)
  --map       変数のアドレス表 build/<名前>.map.json も出力する(デバッグ・自動テスト用)
  --listing   生成した命令の一覧 build/<名前>.lst も出力する(コード生成の確認用)
`,
	"run": `blc run [--port 番号] [--no-open] [--watch] [ディレクトリ]

ビルドしてローカル HTTP サーバー(127.0.0.1)を起動し、同梱のエミュレータ(LakeSnes)でブラウザ実行します。
操作: 方向キー / Z = B / X = A / A = Y / S = X / Q = L / W = R / Enter = Start / Shift = Select
      P = 一時停止、R = リセット、F = 全画面(ゲームパッドも使えます)
  --port      サーバーのポート番号(既定 8080)
  --no-open   ブラウザを自動で開かない
  --watch     ソースの保存時に自動でリビルドしてページを再読み込みする(ビルドエラーはページに表示)
`,
	"ast": `blc ast <ファイル>

.blc ファイルを構文解析し、構文木を表示します(開発・デバッグ用)。
`,
}

func cmdHelp(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		return 0
	}
	h, ok := helps[args[0]]
	if !ok {
		fmt.Fprintf(stderr, "blc: %q の説明はありません\n", args[0])
		return 2
	}
	fmt.Fprint(stdout, h)
	return 0
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet("blc "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, helps[name]) }
	return fs
}

func cmdNew(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("new", stderr)
	if err := fs.Parse(args); err != nil {
		return exitError{2}
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return exitError{2}
	}
	dir := fs.Arg(0)
	name := filepath.Base(dir)
	if err := project.New(dir, name); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "パッケージ %s を作成しました\n\n  cd %s\n  blc run\n", name, dir)
	return nil
}

func cmdInit(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("init", stderr)
	if err := fs.Parse(args); err != nil {
		return exitError{2}
	}
	if fs.NArg() > 1 {
		fs.Usage()
		return exitError{2}
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	name := filepath.Base(dir)
	if fs.NArg() == 1 {
		name = fs.Arg(0)
	}
	if err := project.Init(dir, name); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "パッケージ %s を初期化しました\n", name)
	return nil
}

// findPackageDir は dir から親へたどって blanc.toml のあるディレクトリを探す。
func findPackageDir(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, manifest.FileName)); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("%s が見つかりません(パッケージの中で実行するか、blc new で作成してください)", manifest.FileName)
		}
		dir = parent
	}
}

// loadPackage はパッケージを読み込み、エラーがあれば表示して exitError を返す。
func loadPackage(dirArg string, stderr io.Writer) (*project.Package, error) {
	start := "."
	if dirArg != "" {
		start = dirArg
	}
	dir, err := findPackageDir(start)
	if err != nil {
		return nil, err
	}
	pkg, errs := project.Load(dir)
	if len(errs) > 0 {
		for _, e := range errs {
			fmt.Fprintln(stderr, e)
		}
		fmt.Fprintf(stderr, "\n%d 件のエラーがあります\n", len(errs))
		return nil, exitError{1}
	}
	return pkg, nil
}

// reportErrors はエラーを表示して exitError を返す。
func reportErrors(errs []error, stderr io.Writer) error {
	for _, e := range errs {
		fmt.Fprintln(stderr, e)
	}
	fmt.Fprintf(stderr, "\n%d 件のエラーがあります\n", len(errs))
	return exitError{1}
}

// checkPackage はパッケージを型検査する。エラーがあれば表示して exitError を返す。
func checkPackage(pkg *project.Package, stderr io.Writer) (*check.Info, error) {
	info, errs := pkg.Check()
	if len(errs) > 0 {
		return nil, reportErrors(errs, stderr)
	}
	return info, nil
}

// buildPackage は型検査とコード生成を行い、build/<名前>.sfc を書き出す。
func buildPackage(pkg *project.Package, stdout, stderr io.Writer) error {
	return buildPackageOpts(pkg, stdout, stderr, false, false)
}

// buildPackageOpts は buildPackage に加えて、writeMap のとき変数のアドレス表を、
// writeListing のとき命令の一覧を書き出す。
func buildPackageOpts(pkg *project.Package, stdout, stderr io.Writer, writeMap, writeListing bool) error {
	info, err := checkPackage(pkg, stderr)
	if err != nil {
		return err
	}
	opts := []codegen.Option{codegen.WithAssets(pkg.ReadAsset)}
	if writeListing {
		opts = append(opts, codegen.WithListing())
	}
	res, errs := codegen.Compile(info, pkg.Manifest, opts...)
	if len(errs) > 0 {
		return reportErrors(errs, stderr)
	}
	out := pkg.OutputPath()
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(out, res.ROM, 0o644); err != nil {
		return err
	}
	if writeListing {
		lst := strings.TrimSuffix(out, filepath.Ext(out)) + ".lst"
		if err := os.WriteFile(lst, []byte(res.Listing), 0o644); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s: 命令の一覧を出力しました\n", lst)
	}
	if writeMap {
		mapPath := strings.TrimSuffix(out, filepath.Ext(out)) + ".map.json"
		if err := writeVarMap(mapPath, res.Vars); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s: 変数のアドレス表を出力しました\n", mapPath)
	}
	rel, relErr := filepath.Rel(pkg.Dir, out)
	if relErr != nil {
		rel = out
	}
	fmt.Fprintf(stdout, "%s: %s を出力しました(コード %d バイト、ROM %d KB)\n",
		pkg.Manifest.Package.Name, filepath.ToSlash(rel), res.CodeSize, len(res.ROM)/1024)
	return nil
}

func cmdBuild(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("build", stderr)
	release := fs.Bool("release", false, "最適化を有効にする(将来用に予約)")
	varMap := fs.Bool("map", false, "変数のアドレス表 build/<名前>.map.json も出力する(デバッグ用)")
	listing := fs.Bool("listing", false, "生成した命令の一覧 build/<名前>.lst も出力する(デバッグ用)")
	if err := fs.Parse(args); err != nil {
		return exitError{2}
	}
	_ = release
	pkg, err := loadPackage(fs.Arg(0), stderr)
	if err != nil {
		return err
	}
	return buildPackageOpts(pkg, stdout, stderr, *varMap, *listing)
}

func cmdAST(args []string, stdout, stderr io.Writer) error {
	if len(args) != 1 {
		fmt.Fprint(stderr, helps["ast"])
		return exitError{2}
	}
	src, err := os.ReadFile(args[0])
	if err != nil {
		return err
	}
	f, errs := parser.ParseFile(args[0], src)
	fmt.Fprint(stdout, ast.Dump(f))
	if len(errs) > 0 {
		for _, e := range errs {
			fmt.Fprintln(stderr, e)
		}
		return exitError{1}
	}
	return nil
}

// writeVarMap は変数のアドレス表を JSON で書く。addr は、zp と下位 WRAM は $00:xxxx、
// wram far は $7E:0000 からの位置(エミュレータの WRAM 先頭からのバイト数)。
func writeVarMap(path string, vars map[string]codegen.VarInfo) error {
	type entry struct {
		Addr int `json:"addr"`
		Size int `json:"size"`
	}
	out := make(map[string]entry, len(vars))
	for k, v := range vars {
		out[k] = entry{v.Addr, v.Size}
	}
	b, err := json.MarshalIndent(out, "", "  ") // encoding/json は map のキーを並べ替える
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}
