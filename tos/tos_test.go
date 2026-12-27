package tos

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func handler() http.Handler {
	a := App{ID: "sample", Pages: fstest.MapFS{"index.html": {Data: []byte("<p>page</p>")}}}
	return Handler(a, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { Reply(w, 200, r.URL.Path) }))
}

func get(t *testing.T, path string, prepare func(*http.Request)) (int, string) {
	t.Helper()
	r := httptest.NewRequest("GET", path, nil)
	if prepare != nil {
		prepare(r)
	}
	w := httptest.NewRecorder()
	handler().ServeHTTP(w, r)
	b, _ := io.ReadAll(w.Body)
	return w.Code, strings.TrimSpace(string(b))
}

func signed(r *http.Request) {
	r.AddCookie(&http.Cookie{Name: "TMSESSNAME", Value: "s"})
	r.AddCookie(&http.Cookie{Name: "X-Csrf-Token", Value: "t"})
	r.Header.Set("X-Csrf-Token", "t")
}

func TestDataNeedsSignIn(t *testing.T) {
	for name, prepare := range map[string]func(*http.Request){
		"nothing": nil,
		"no session": func(r *http.Request) {
			r.AddCookie(&http.Cookie{Name: "X-Csrf-Token", Value: "t"})
			r.Header.Set("X-Csrf-Token", "t")
		},
		"no header":   func(r *http.Request) { signed(r); r.Header.Del("X-Csrf-Token") },
		"wrong token": func(r *http.Request) { signed(r); r.Header.Set("X-Csrf-Token", "other") },
	} {
		if code, _ := get(t, "/v2/proxy/sample/api/x", prepare); code != 401 {
			t.Errorf("%s: got %d", name, code)
		}
	}
	for _, p := range []string{"/v2/proxy/sample/api/x", "/sample/api/x", "/api/x"} {
		if code, body := get(t, p, signed); code != 200 || body != `"/x"` {
			t.Errorf("%s: got %d %s", p, code, body)
		}
	}
}

func TestPageAndHealthAreOpen(t *testing.T) {
	for _, p := range []string{"/", "/sample/", "/v2/proxy/sample/"} {
		if code, body := get(t, p, nil); code != 200 || body != "<p>page</p>" {
			t.Errorf("%s: got %d %s", p, code, body)
		}
	}
	if code, _ := get(t, "/health", nil); code != 200 {
		t.Error("health", code)
	}
}

func TestSaveKeepsOldFileWhenItFails(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.json")
	if err := Save(p, map[string]int{"n": 1}); err != nil {
		t.Fatal(err)
	}
	if err := Save(p, make(chan int)); err == nil {
		t.Fatal("saved something that is not JSON")
	}
	got := map[string]int{}
	if err := Load(p, &got); err != nil || got["n"] != 1 {
		t.Fatal(got, err)
	}
	left, _ := os.ReadDir(filepath.Dir(p))
	if len(left) != 1 {
		t.Fatal("left something behind", left)
	}
	if err := Load(filepath.Join(filepath.Dir(p), "none"), &got); err != nil {
		t.Fatal("a missing file is not an error", err)
	}
}

func TestSocketNeverReplacesAFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "app.sock")
	os.WriteFile(p, []byte("precious"), 0o600)
	if _, err := listen(p); err == nil {
		t.Fatal("replaced a file")
	}
	os.Remove(p)
	for range 2 { // the second run meets the socket of the first
		l, err := listen(p)
		if err != nil {
			t.Fatal(err)
		}
		if st, _ := os.Stat(p); st.Mode().Perm() != 0o660 {
			t.Fatal(st.Mode())
		}
		_ = l
	}
}

func TestStopIsCalledWhenTheSocketFails(t *testing.T) {
	d, stopped := t.TempDir(), false
	a := App{ID: "sample", Pages: fstest.MapFS{}, Start: func(context.Context, string) (http.Handler, func(), error) {
		return http.NotFoundHandler(), func() { stopped = true }, nil
	}}
	os.WriteFile(d+"/s", nil, 0o600)
	if err := run(a, d+"/s", d+"/data"); err == nil || !stopped {
		t.Fatal(err, stopped)
	}
}
