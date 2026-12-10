package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestOriginAllowed(t *testing.T) {
	ConfigureOrigins("https://lab411.skola.cz, http://localhost:5173/")
	cases := map[string]bool{
		"wails://wails":           true,
		"http://wails.localhost":  true,
		"https://lab411.skola.cz": true,
		"HTTPS://LAB411.SKOLA.CZ": true,
		"http://localhost:5173":   true,
		"https://evil.example":    false,
		"http://localhost:8080":   false,
		"null":                    false,
	}
	for origin, want := range cases {
		if got := OriginAllowed(origin); got != want {
			t.Errorf("OriginAllowed(%q) = %v, want %v", origin, got, want)
		}
	}

	ConfigureOrigins("*")
	if !OriginAllowed("https://anything.example") {
		t.Error("ALLOWED_ORIGINS=* should allow any origin")
	}
}

func TestCheckWebSocketOrigin(t *testing.T) {
	ConfigureOrigins("")
	r := httptest.NewRequest(http.MethodGet, "/vms/console/ws", nil)
	if !CheckWebSocketOrigin(r) {
		t.Error("request without Origin (non-browser client) should be allowed")
	}
	r.Header.Set("Origin", "https://evil.example")
	if CheckWebSocketOrigin(r) {
		t.Error("foreign origin must be rejected")
	}
	r.Header.Set("Origin", "wails://wails")
	if !CheckWebSocketOrigin(r) {
		t.Error("desktop client origin must be allowed")
	}
}

func TestCORSHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ConfigureOrigins("https://lab411.skola.cz")
	router := gin.New()
	router.Use(CORS())
	router.GET("/ping", func(c *gin.Context) { c.String(http.StatusOK, "ok") })

	do := func(method, origin string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/ping", nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		router.ServeHTTP(w, req)
		return w
	}

	if w := do(http.MethodGet, "https://lab411.skola.cz"); w.Header().Get("Access-Control-Allow-Origin") != "https://lab411.skola.cz" {
		t.Errorf("allowed origin not echoed: %q", w.Header().Get("Access-Control-Allow-Origin"))
	}
	if w := do(http.MethodGet, "https://evil.example"); w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("disallowed origin must not get CORS headers")
	}
	if w := do(http.MethodOptions, "https://evil.example"); w.Code != http.StatusForbidden {
		t.Errorf("preflight from disallowed origin: got %d, want 403", w.Code)
	}
	if w := do(http.MethodOptions, "https://lab411.skola.cz"); w.Code != http.StatusNoContent {
		t.Errorf("preflight from allowed origin: got %d, want 204", w.Code)
	}
	if w := do(http.MethodGet, ""); w.Code != http.StatusOK {
		t.Errorf("non-browser request: got %d, want 200", w.Code)
	}
}

func TestSameOriginIsAllowed(t *testing.T) {
	ConfigureOrigins("")
	r := httptest.NewRequest(http.MethodGet, "/vms/console/ws", nil)
	r.Host = "lab411.skola.cz"
	r.Header.Set("Origin", "https://lab411.skola.cz")
	if !CheckWebSocketOrigin(r) {
		t.Error("page served by this server must be able to open consoles")
	}
	r.Header.Set("Origin", "https://lab411.skola.cz.evil.example")
	if CheckWebSocketOrigin(r) {
		t.Error("look-alike origin must be rejected")
	}
	r.Header.Set("Origin", "null")
	if CheckWebSocketOrigin(r) {
		t.Error("opaque origin must be rejected")
	}
}
