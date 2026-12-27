// Package tos is the part that every app of ours shares: the socket that the
// TOS desktop talks to, the sign-in check, safe saving and a clean stop.
// It uses the Go standard library only.
package tos

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Version is set by the build.
var Version = "dev"

// App describes one app.
type App struct {
	ID    string // same as in config.ini
	Name  string // for the log
	Pages fs.FS  // the files of the page, index.html at the top
	// Start opens the app's data folder and begins its work. The returned
	// handler answers everything below /api/ and sees paths without that part.
	// stop is called once, before the process ends.
	Start func(ctx context.Context, data string) (api http.Handler, stop func(), err error)
}

type stamped struct{}

func (stamped) Write(b []byte) (int, error) {
	return fmt.Printf("[%s] %s", time.Now().Format("2006-01-02 15:04:05"), b)
}

// Main runs the app until it is told to stop.
func Main(a App) {
	home := "/usr/local/" + a.ID
	socket := flag.String("socket", home+"/run/app.sock", "socket that the TOS proxy connects to")
	data := flag.String("data", home+"/data", "folder for everything the app keeps")
	show := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *show {
		fmt.Println(Version)
		return
	}
	log.SetFlags(0)
	log.SetOutput(stamped{})
	if err := run(a, *socket, *data); err != nil {
		log.Printf("[ERROR] [main] %v", err)
		os.Exit(1)
	}
}

func run(a App, socket, data string) error {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	if err := os.MkdirAll(data, 0o750); err != nil {
		return err
	}
	api, stop, err := a.Start(ctx, data)
	if err != nil {
		return err
	}
	defer stop()
	listener, err := listen(socket)
	if err != nil {
		return err
	}
	server := &http.Server{Handler: Handler(a, api), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 32 << 10}
	broken := make(chan error, 1)
	go func() { broken <- server.Serve(listener) }()
	log.Printf("[INFO] [main] %s %s is ready on %s", a.Name, Version, socket)
	select {
	case err = <-broken:
	case <-ctx.Done():
	}
	limit, done := context.WithTimeout(context.Background(), 4*time.Second)
	defer done()
	server.Shutdown(limit)
	log.Printf("[INFO] [main] stopped")
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}

func listen(path string) (net.Listener, error) {
	// Remove only a socket left by an earlier run, never another kind of file.
	if st, err := os.Lstat(path); err == nil {
		if st.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("%s exists and is not a socket", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	return l, os.Chmod(path, 0o660)
}

// SignedIn follows the TOS contract: the platform proxy hands over the session
// cookie and the CSRF token, and both must be there and agree.
func SignedIn(r *http.Request) bool {
	token := r.Header.Get("X-Csrf-Token")
	session, err1 := r.Cookie("TMSESSNAME")
	csrf, err2 := r.Cookie("X-Csrf-Token")
	return token != "" && err1 == nil && err2 == nil && session.Value != "" && csrf.Value == token
}

// Handler serves the page to anyone who reaches the socket and the data only
// to people signed in to TOS.
func Handler(a App, api http.Handler) http.Handler {
	pages := http.FileServerFS(a.Pages)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'")
		// The same routes work behind the proxy, below the app path and directly.
		path := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/v2/proxy"), "/"+a.ID)
		if path == "/health" {
			Reply(w, 200, map[string]string{"status": "ok", "version": Version})
			return
		}
		r2 := r.Clone(r.Context())
		if rest, ok := strings.CutPrefix(path, "/api/"); ok {
			h.Set("Cache-Control", "no-store")
			if !SignedIn(r) {
				Fail(w, http.StatusUnauthorized, "sign in to TOS")
				return
			}
			r2.URL.Path = "/" + rest
			api.ServeHTTP(w, r2)
			return
		}
		if path == "" {
			path = "/"
		}
		r2.URL.Path = path
		h.Set("Cache-Control", "no-cache")
		pages.ServeHTTP(w, r2)
	})
}

// Body reads a small JSON request. When it returns false the answer has
// already been sent.
func Body(w http.ResponseWriter, r *http.Request, v any) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		Fail(w, http.StatusUnsupportedMediaType, "send JSON")
		return false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		Fail(w, http.StatusBadRequest, "the request could not be read")
		return false
	}
	return true
}

func Reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func Fail(w http.ResponseWriter, code int, msg string) {
	Reply(w, code, map[string]string{"error": msg})
}

// Save writes v as JSON so that a power cut leaves either the old file or the
// new one, never half of it.
func Save(path string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	return SaveBytes(path, append(b, '\n'))
}

// SaveBytes is Save for content that is ready to be written.
func SaveBytes(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		return err
	}
	if d, e := os.Open(filepath.Dir(path)); e == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

// Load reads what Save wrote. A missing file is not an error: v stays as it is.
func Load(path string, v any) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return nil
}
