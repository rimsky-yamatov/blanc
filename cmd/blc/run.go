package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/rimsky-yamatov/blanc/internal/webui"
)

// runServer は blc run のサーバーの状態。ビルドの結果(ROM かエラー)をページに渡す。
type runServer struct {
	dirArg string // blc run に渡されたディレクトリ(空なら見つけに行く)
	dir    string // パッケージのディレクトリ
	watch  bool

	mu      sync.Mutex
	name    string
	rom     []byte
	ok      bool
	errText string
	version int
}

// rebuild はパッケージを読み直してビルドし、結果を保持する。成功したら true。
func (s *runServer) rebuild() bool {
	var so, se bytes.Buffer
	var rom []byte
	name := ""
	pkg, err := loadPackage(s.dirArg, &se)
	if err == nil {
		name = pkg.Manifest.Package.Name
		if err = buildPackage(pkg, &so, &se); err == nil {
			rom, err = os.ReadFile(pkg.OutputPath())
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.version++
	if name != "" {
		s.name = name
	}
	if err != nil {
		s.ok = false
		s.errText = se.String()
		if s.errText == "" {
			s.errText = err.Error()
		}
		return false
	}
	s.ok, s.errText, s.rom = true, "", rom
	return true
}

type statusJSON struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Errors  string `json:"errors"`
	Version int    `json:"version"`
	Watch   bool   `json:"watch"`
}

func (s *runServer) handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(webui.Files, ".")
	files := http.FileServer(http.FS(static))
	noCache := func(w http.ResponseWriter) { w.Header().Set("Cache-Control", "no-store") }
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		noCache(w)
		if filepath.Ext(r.URL.Path) == ".wasm" {
			w.Header().Set("Content-Type", "application/wasm")
		}
		files.ServeHTTP(w, r)
	})
	mux.HandleFunc("/rom.sfc", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		rom := s.rom
		s.mu.Unlock()
		if rom == nil {
			http.Error(w, "ROM がありません", http.StatusNotFound)
			return
		}
		noCache(w)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(rom)
	})
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		st := statusJSON{Name: s.name, OK: s.ok, Errors: s.errText, Version: s.version, Watch: s.watch}
		s.mu.Unlock()
		noCache(w)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(st)
	})
	return mux
}

// sourceStamp はソース(src/・assets/・blanc.toml)の更新の目印。内容が変わると値が変わる。
func sourceStamp(dir string) string {
	var buf bytes.Buffer
	add := func(path string, info fs.FileInfo) {
		fmt.Fprintf(&buf, "%s|%d|%d\n", path, info.Size(), info.ModTime().UnixNano())
	}
	if info, err := os.Stat(filepath.Join(dir, "blanc.toml")); err == nil {
		add("blanc.toml", info)
	}
	for _, sub := range []string{"src", "assets"} {
		filepath.WalkDir(filepath.Join(dir, sub), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if info, err := d.Info(); err == nil {
				add(path, info)
			}
			return nil
		})
	}
	return buf.String()
}

// watchSources はソースの保存を見つけたらリビルドする。
func (s *runServer) watchSources(ctx context.Context, interval time.Duration, stdout io.Writer) {
	last := sourceStamp(s.dir)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		cur := sourceStamp(s.dir)
		if cur == last {
			continue
		}
		last = cur
		if s.rebuild() {
			fmt.Fprintf(stdout, "%s: 再ビルドしました\n", time.Now().Format("15:04:05"))
		} else {
			s.mu.Lock()
			msg := s.errText
			s.mu.Unlock()
			fmt.Fprintf(stdout, "%s: ビルドエラー\n%s", time.Now().Format("15:04:05"), msg)
		}
	}
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}

// serveRun は listener でページを配る。ctx が終わるまで動く。
func serveRun(ctx context.Context, s *runServer, ln net.Listener, stdout io.Writer) error {
	srv := &http.Server{Handler: s.handler()}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case <-ctx.Done():
	case err := <-done:
		return err
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	srv.Shutdown(shutdown)
	return nil
}

func cmdRun(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("run", stderr)
	port := fs.Int("port", 8080, "サーバーのポート番号")
	noOpen := fs.Bool("no-open", false, "ブラウザを自動で開かない")
	watch := fs.Bool("watch", false, "保存時に自動でリビルドする")
	if err := fs.Parse(args); err != nil {
		return exitError{2}
	}
	start := "."
	if fs.Arg(0) != "" {
		start = fs.Arg(0)
	}
	dir, err := findPackageDir(start)
	if err != nil {
		return err
	}
	s := &runServer{dirArg: fs.Arg(0), dir: dir, watch: *watch}
	if !s.rebuild() {
		s.mu.Lock()
		msg := s.errText
		s.mu.Unlock()
		fmt.Fprint(stderr, msg)
		if !*watch {
			return exitError{1}
		}
		fmt.Fprintln(stderr, "\n(--watch: ソースを直すと自動で再ビルドします)")
	} else {
		fmt.Fprintf(stdout, "%s をビルドしました\n", s.name)
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		return fmt.Errorf("ポート %d を使えません(--port で別の番号を指定できます): %v", *port, err)
	}
	url := fmt.Sprintf("http://localhost:%d/", ln.Addr().(*net.TCPAddr).Port)
	fmt.Fprintf(stdout, "ブラウザで %s を開いてください(終了は Ctrl-C)\n", url)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if *watch {
		go s.watchSources(ctx, 300*time.Millisecond, stdout)
	}
	if !*noOpen {
		openBrowser(url)
	}
	if err := serveRun(ctx, s, ln, stdout); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
