// Package manifest は blanc.toml を読み込み、検証する。
//
// 外部依存を持たないよう、blanc.toml に必要な TOML のサブセットだけを解釈する。
//   - [section] 見出し
//   - key = "文字列" / key = 整数 / key = true|false
//   - # から行末までのコメント
package manifest

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// FileName はマニフェストのファイル名。
const FileName = "blanc.toml"

// Manifest は blanc.toml の内容。
type Manifest struct {
	Package Package
	ROM     ROM
}

// Package は [package] セクション。
type Package struct {
	Name    string
	Version string
}

// ROM は [rom] セクション。ROM ヘッダの生成に使う。
type ROM struct {
	Title   string
	Mapping string
	Size    string
	Region  string
}

// SizeBytes は size の値とバイト数の対応。
var SizeBytes = map[string]int{
	"256kbit": 32 * 1024,
	"512kbit": 64 * 1024,
	"1mbit":   128 * 1024,
	"2mbit":   256 * 1024,
	"4mbit":   512 * 1024,
	"8mbit":   1024 * 1024,
	"16mbit":  2 * 1024 * 1024,
	"32mbit":  4 * 1024 * 1024,
}

// MaxTitleLen は ROM ヘッダのタイトル欄の長さ。
const MaxTitleLen = 21

// Error はマニフェストのエラー。
type Error struct {
	File string
	Line int // 0 のときは行を特定しない
	Msg  string
}

func (e *Error) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("%s:%d: %s", e.File, e.Line, e.Msg)
	}
	return fmt.Sprintf("%s: %s", e.File, e.Msg)
}

// Default は blc new / init が作る初期値。
func Default(name string) *Manifest {
	return &Manifest{
		Package: Package{Name: name, Version: "0.1.0"},
		ROM:     ROM{Title: DefaultTitle(name), Mapping: "lorom", Size: "1mbit", Region: "ntsc"},
	}
}

// DefaultTitle はパッケージ名から ROM タイトルの初期値を作る(大文字化して 21 文字に切り詰め)。
func DefaultTitle(name string) string {
	var sb strings.Builder
	for _, r := range strings.ToUpper(name) {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == ' ':
			sb.WriteRune(r)
		case r == '-' || r == '_':
			sb.WriteRune(' ')
		}
	}
	t := sb.String()
	if len(t) > MaxTitleLen {
		t = t[:MaxTitleLen]
	}
	if t == "" {
		t = "BLANC GAME"
	}
	return t
}

// Load はディレクトリ dir の blanc.toml を読み込んで検証する。
func Load(dir string) (*Manifest, error) {
	path := filepath.Join(dir, FileName)
	src, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%s が見つかりません(blc new か blc init でパッケージを作成してください)", FileName)
		}
		return nil, err
	}
	return Parse(path, src)
}

// Parse は blanc.toml の内容を解釈して検証する。
func Parse(file string, src []byte) (*Manifest, error) {
	m := &Manifest{ROM: ROM{Mapping: "lorom", Size: "1mbit", Region: "ntsc"}}
	section := ""
	seen := map[string]int{}
	sc := bufio.NewScanner(bytes.NewReader(src))
	line := 0
	for sc.Scan() {
		line++
		text := strings.TrimSpace(stripComment(sc.Text()))
		if text == "" {
			continue
		}
		if strings.HasPrefix(text, "[") {
			if !strings.HasSuffix(text, "]") {
				return nil, &Error{file, line, "セクション見出しが ] で閉じられていません"}
			}
			section = strings.TrimSpace(text[1 : len(text)-1])
			if section != "package" && section != "rom" {
				return nil, &Error{file, line, fmt.Sprintf("不明なセクション [%s] です", section)}
			}
			continue
		}
		eq := strings.IndexByte(text, '=')
		if eq < 0 {
			return nil, &Error{file, line, "key = value の形で書いてください"}
		}
		key := strings.TrimSpace(text[:eq])
		raw := strings.TrimSpace(text[eq+1:])
		if section == "" {
			return nil, &Error{file, line, fmt.Sprintf("%s がどのセクションにも属していません", key)}
		}
		full := section + "." + key
		if prev, dup := seen[full]; dup {
			return nil, &Error{file, line, fmt.Sprintf("%s が %d 行目と重複しています", full, prev)}
		}
		seen[full] = line
		val, err := parseString(raw)
		if err != nil {
			return nil, &Error{file, line, fmt.Sprintf("%s: %v", full, err)}
		}
		switch full {
		case "package.name":
			m.Package.Name = val
		case "package.version":
			m.Package.Version = val
		case "rom.title":
			m.ROM.Title = val
		case "rom.mapping":
			m.ROM.Mapping = val
		case "rom.size":
			m.ROM.Size = strings.ToLower(val)
		case "rom.region":
			m.ROM.Region = strings.ToLower(val)
		default:
			return nil, &Error{file, line, fmt.Sprintf("不明なキー %s です", full)}
		}
	}
	if err := m.validate(file, seen); err != nil {
		return nil, err
	}
	return m, nil
}

// stripComment は文字列の外にある # 以降を取り除く。
func stripComment(s string) string {
	inStr := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if inStr {
				i++
			}
		case '"':
			inStr = !inStr
		case '#':
			if !inStr {
				return s[:i]
			}
		}
	}
	return s
}

func parseString(raw string) (string, error) {
	if !strings.HasPrefix(raw, `"`) {
		return "", fmt.Errorf("値は \"...\" で囲んだ文字列で書いてください")
	}
	s, err := strconv.Unquote(raw)
	if err != nil {
		return "", fmt.Errorf("文字列の書き方が正しくありません")
	}
	return s, nil
}

func (m *Manifest) validate(file string, seen map[string]int) error {
	errAt := func(key, msg string) error { return &Error{file, seen[key], msg} }
	if m.Package.Name == "" {
		return errAt("package.name", "package.name を指定してください")
	}
	if !validName(m.Package.Name) {
		return errAt("package.name", fmt.Sprintf("パッケージ名 %q には英小文字・数字・-・_ だけを使ってください", m.Package.Name))
	}
	if m.ROM.Title == "" {
		m.ROM.Title = DefaultTitle(m.Package.Name)
	}
	if len(m.ROM.Title) > MaxTitleLen {
		return errAt("rom.title", fmt.Sprintf("rom.title は %d 文字までです(%d 文字あります)", MaxTitleLen, len(m.ROM.Title)))
	}
	for _, r := range m.ROM.Title {
		if r < 0x20 || r > 0x7E {
			return errAt("rom.title", "rom.title には ASCII の表示可能文字だけを使ってください")
		}
	}
	if m.ROM.Mapping != "lorom" {
		return errAt("rom.mapping", fmt.Sprintf("rom.mapping %q には対応していません(v0.1 は lorom のみ)", m.ROM.Mapping))
	}
	if _, ok := SizeBytes[m.ROM.Size]; !ok {
		return errAt("rom.size", fmt.Sprintf("rom.size %q には対応していません(256kbit〜32mbit の 2 のべき乗)", m.ROM.Size))
	}
	if m.ROM.Region != "ntsc" && m.ROM.Region != "pal" {
		return errAt("rom.region", fmt.Sprintf("rom.region は ntsc か pal です(%q)", m.ROM.Region))
	}
	return nil
}

func validName(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r == '_':
		case (r >= '0' && r <= '9') || r == '-':
			if i == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// Encode は blanc.toml の内容を文字列にする。
func (m *Manifest) Encode() string {
	return fmt.Sprintf(`[package]
name    = %q
version = %q

[rom]
title   = %q   # ROM ヘッダのタイトル(ASCII、21 文字まで)
mapping = %q   # v0.1 は lorom のみ
size    = %q   # 256kbit / 512kbit / 1mbit / ... / 32mbit
region  = %q   # ntsc / pal
`, m.Package.Name, m.Package.Version, m.ROM.Title, m.ROM.Mapping, m.ROM.Size, m.ROM.Region)
}

// SizeInBytes は ROM サイズをバイト数で返す。
func (r ROM) SizeInBytes() int { return SizeBytes[r.Size] }
