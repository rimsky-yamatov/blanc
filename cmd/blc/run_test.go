package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newRunPackage(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	var so, se strings.Builder
	if err := cmdNew([]string{filepath.Join(dir, "game")}, &so, &se); err != nil {
		t.Fatalf("blc new: %v %s", err, se.String())
	}
	return filepath.Join(dir, "game")
}

func get(t *testing.T, base, path string) (int, string, http.Header) {
	t.Helper()
	resp, err := http.Get(base + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

func TestRunServerServesPageRomAndStatus(t *testing.T) {
	dir := newRunPackage(t)
	s := &runServer{dirArg: dir, dir: dir}
	if !s.rebuild() {
		t.Fatalf("ビルドに失敗: %s", s.errText)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	code, body, _ := get(t, ts.URL, "/")
	if code != 200 || !strings.Contains(body, "app.js") {
		t.Errorf("/ = %d %.60q", code, body)
	}
	for _, p := range []string{"/app.js", "/app.css"} {
		if code, _, _ := get(t, ts.URL, p); code != 200 {
			t.Errorf("%s = %d", p, code)
		}
	}
	code, wasm, h := get(t, ts.URL, "/lakesnes.wasm")
	if code != 200 || !strings.HasPrefix(wasm, "\x00asm") || h.Get("Content-Type") != "application/wasm" {
		t.Errorf("lakesnes.wasm = %d %q", code, h.Get("Content-Type"))
	}
	code, rom, _ := get(t, ts.URL, "/rom.sfc")
	if code != 200 || len(rom) < 0x20000 {
		t.Errorf("rom.sfc = %d (%d バイト)", code, len(rom))
	}
	_, st, _ := get(t, ts.URL, "/status")
	var status statusJSON
	if err := json.Unmarshal([]byte(st), &status); err != nil || !status.OK || status.Name != "game" || status.Version != 1 {
		t.Errorf("status = %s %v", st, err)
	}
}

func TestRunServerReportsBuildErrorsAndKeepsRom(t *testing.T) {
	dir := newRunPackage(t)
	s := &runServer{dirArg: dir, dir: dir, watch: true}
	if !s.rebuild() {
		t.Fatal(s.errText)
	}
	src := filepath.Join(dir, "src", "main.blc")
	good, _ := os.ReadFile(src)
	os.WriteFile(src, []byte("fn main() { x = }\n"), 0o644)
	if s.rebuild() {
		t.Fatal("壊れたソースがビルドできてしまった")
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	_, st, _ := get(t, ts.URL, "/status")
	var status statusJSON
	json.Unmarshal([]byte(st), &status)
	if status.OK || !strings.Contains(status.Errors, "main.blc") || status.Version != 2 {
		t.Errorf("status = %s", st)
	}
	if code, _, _ := get(t, ts.URL, "/rom.sfc"); code != 200 {
		t.Errorf("エラー中も直前の ROM を配るはず: %d", code)
	}
	os.WriteFile(src, good, 0o644)
	if !s.rebuild() {
		t.Fatal(s.errText)
	}
}

func TestRunWatchRebuildsOnSave(t *testing.T) {
	dir := newRunPackage(t)
	s := &runServer{dirArg: dir, dir: dir, watch: true}
	s.rebuild()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out strings.Builder
	go s.watchSources(ctx, 20*time.Millisecond, &out)
	time.Sleep(60 * time.Millisecond)
	src := filepath.Join(dir, "src", "main.blc")
	b, _ := os.ReadFile(src)
	future := time.Now().Add(2 * time.Second)
	os.WriteFile(src, append(b, []byte("\n// 変更\n")...), 0o644)
	os.Chtimes(src, future, future)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		v := s.version
		s.mu.Unlock()
		if v >= 2 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("保存してもリビルドされませんでした")
}

func TestServeRunStopsOnCancel(t *testing.T) {
	dir := newRunPackage(t)
	s := &runServer{dirArg: dir, dir: dir}
	s.rebuild()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serveRun(ctx, s, ln, io.Discard) }()
	base := "http://" + ln.Addr().String()
	if code, _, _ := get(t, base, "/status"); code != 200 {
		t.Errorf("status = %d", code)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serveRun = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("サーバーが止まりません")
	}
}

// ページの JavaScript を Node で動かして、ROM が実行されて画面に描かれることを確かめる。
func TestRunPageExecutesRomInNode(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node がありません")
	}
	dir := newRunPackage(t)
	s := &runServer{dirArg: dir, dir: dir}
	if !s.rebuild() {
		t.Fatal(s.errText)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	script, _ := filepath.Abs("../../internal/webui/testdata/page_test.mjs")
	out, err := exec.Command(node, script, ts.URL+"/").CombinedOutput()
	if err != nil {
		t.Fatalf("ページの実行に失敗: %v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
