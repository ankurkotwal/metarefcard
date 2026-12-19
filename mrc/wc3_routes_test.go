package mrc

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestWC3Routes(t *testing.T) {
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("abs repo root: %v", err)
	}
	if err := os.Chdir(repoRoot); err != nil {
		t.Fatalf("chdir repo root: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(origWD)
	})

	router, _ := GetServer(false, nil)

	t.Run("GET /wc3 renders dropdown with presets", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/wc3", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", w.Code)
		}
		body := w.Body.String()
		for _, want := range []string{
			`id="wc3ControllerSelect"`,
			`value="steamdeck"`,
			`value="steamcontroller"`,
			`value="xbox"`,
			`value="ds4"`,
			`value="extreme3dpro"`,
			`registerPresetHandlers`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("expected GET /wc3 body to contain %q", want)
			}
		}
	})

	t.Run("GET /api/wc3 returns base64 reference card for valid preset", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/wc3?controller=steamdeck", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
		}
		body := w.Body.String()
		if !strings.Contains(body, "data:image/jpg;base64,") {
			t.Errorf("expected base64 JPEG image in response, got len=%d", len(body))
		}
	})

	t.Run("GET /api/wc3 returns 400 for unknown preset", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/wc3?controller=doesnotexist", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request, got %d", w.Code)
		}
	})

	t.Run("GET /api/wc3 returns 400 for empty controller param", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/wc3", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request, got %d", w.Code)
		}
	})

	t.Run("GET /api/wc3 HTML-escapes unknown controller ID to prevent XSS", func(t *testing.T) {
		payload := `<img src=x onerror=alert(1)>`
		req := httptest.NewRequest(http.MethodGet, "/api/wc3?controller="+url.QueryEscape(payload), nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request, got %d", w.Code)
		}
		body := w.Body.String()
		if strings.Contains(body, payload) || strings.Contains(body, "<img") {
			t.Errorf("response body contains unescaped HTML payload: %s", body)
		}
		if !strings.Contains(body, "&lt;img") {
			t.Errorf("expected HTML-escaped payload in response, got: %s", body)
		}
	})

	t.Run("concurrent GET /wc3 and /api/wc3 requests succeed", func(t *testing.T) {
		var wg sync.WaitGroup
		for i := 0; i < 6; i++ {
			wg.Add(2)
			go func() {
				defer wg.Done()
				req := httptest.NewRequest(http.MethodGet, "/wc3", nil)
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				if w.Code != http.StatusOK {
					t.Errorf("concurrent GET /wc3 failed with status %d", w.Code)
				}
			}()
			go func() {
				defer wg.Done()
				req := httptest.NewRequest(http.MethodGet, "/api/wc3?controller=xbox", nil)
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				if w.Code != http.StatusOK {
					t.Errorf("concurrent GET /api/wc3 failed with status %d", w.Code)
				}
			}()
		}
		wg.Wait()
	})
}
