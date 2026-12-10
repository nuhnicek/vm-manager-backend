package web

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func setup(t *testing.T) *gin.Engine {
	t.Helper()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>app</html>"), 0o644)
	os.WriteFile(filepath.Join(dir, "assets", "index-abc123.js"), []byte("console.log(1)"), 0o644)
	os.WriteFile(filepath.Join(dir, "favicon.svg"), []byte("<svg/>"), 0o644)
	os.WriteFile(filepath.Join(filepath.Dir(dir), "secret.txt"), []byte("secret"), 0o644)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/vms", func(c *gin.Context) { c.JSON(200, gin.H{"api": true}) })
	if err := ServeFrontend(r, dir); err != nil {
		t.Fatal(err)
	}
	return r
}

func get(r *gin.Engine, method, p, accept string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, p, nil)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestServesIndexAndAssets(t *testing.T) {
	r := setup(t)
	if w := get(r, "GET", "/", "text/html"); w.Code != 200 || !strings.Contains(w.Body.String(), "app") || w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("index: %d %q %q", w.Code, w.Body, w.Header().Get("Cache-Control"))
	}
	w := get(r, "GET", "/assets/index-abc123.js", "*/*")
	if w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("asset: %d %v", w.Code, w.Header())
	}
	if w := get(r, "GET", "/favicon.svg", "*/*"); w.Code != 200 || w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("root file: %d %v", w.Code, w.Header())
	}
}

func TestAPIRoutesWin(t *testing.T) {
	r := setup(t)
	if w := get(r, "GET", "/vms", "text/html"); !strings.Contains(w.Body.String(), `"api":true`) {
		t.Fatalf("API route shadowed by frontend: %s", w.Body)
	}
}

func TestUnknownPaths(t *testing.T) {
	r := setup(t)
	if w := get(r, "GET", "/some/page", "text/html,application/xhtml+xml"); w.Code != 200 || !strings.Contains(w.Body.String(), "app") {
		t.Fatalf("browser navigation should get the app: %d", w.Code)
	}
	if w := get(r, "GET", "/no-such-endpoint", "application/json"); w.Code != 404 {
		t.Fatalf("API client should get 404, got %d", w.Code)
	}
	if w := get(r, "GET", "/assets/old-deadbeef.js", "*/*"); w.Code != 404 {
		t.Fatalf("missing asset should be 404, got %d", w.Code)
	}
	if w := get(r, "POST", "/nothing", "text/html"); w.Code != 404 {
		t.Fatalf("POST to unknown route should be 404, got %d", w.Code)
	}
}

func TestNoPathTraversal(t *testing.T) {
	r := setup(t)
	for _, p := range []string{"/../secret.txt", "/assets/../../secret.txt", "/%2e%2e/secret.txt"} {
		if w := get(r, "GET", p, "*/*"); strings.Contains(w.Body.String(), "secret") {
			t.Fatalf("%s leaked a file outside the frontend directory", p)
		}
	}
}

func TestMissingIndexIsAnError(t *testing.T) {
	if err := ServeFrontend(gin.New(), t.TempDir()); err == nil {
		t.Fatal("expected an error for a directory without index.html")
	}
}
