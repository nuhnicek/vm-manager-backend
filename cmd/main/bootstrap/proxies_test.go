package bootstrap

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func clientIPWith(t *testing.T, trusted string) string {
	t.Helper()
	t.Setenv("TRUSTED_PROXIES", trusted)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	if err := ConfigureTrustedProxies(r); err != nil {
		t.Fatal(err)
	}
	var got string
	r.GET("/", func(c *gin.Context) { got = c.ClientIP() })
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "10.0.10.99:5555"
	req.Header.Set("X-Forwarded-For", "6.6.6.6")
	r.ServeHTTP(httptest.NewRecorder(), req)
	return got
}

func TestForwardedForIgnoredByDefault(t *testing.T) {
	if ip := clientIPWith(t, ""); ip != "10.0.10.99" {
		t.Fatalf("spoofed X-Forwarded-For was trusted: got %s", ip)
	}
}

func TestForwardedForHonouredFromTrustedProxy(t *testing.T) {
	if ip := clientIPWith(t, "10.0.10.0/24"); ip != "6.6.6.6" {
		t.Fatalf("trusted proxy header ignored: got %s", ip)
	}
}
