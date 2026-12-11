package bootstrap

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRedactURL(t *testing.T) {
	u, _ := url.Parse("/vms/console/vnc?vmid=105&token=secret123&node=pve3")
	got := RedactURL(u)
	if strings.Contains(got, "secret123") || !strings.Contains(got, "vmid=105") || !strings.Contains(got, "token=REDACTED") {
		t.Fatalf("got %q", got)
	}
	u, _ = url.Parse("/vms?project=a%20b")
	if got := RedactURL(u); got != "/vms?project=a%20b" {
		t.Fatalf("URLs without secrets must be unchanged: %q", got)
	}
}

func TestRequestLoggerDoesNotLogTokens(t *testing.T) {
	var buf bytes.Buffer
	gin.DefaultWriter = &buf
	defer func() { gin.DefaultWriter = nil }()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestLogger())
	r.GET("/vms/console/ws", func(c *gin.Context) { c.Status(200) })
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/vms/console/ws?vmid=1&token=supersecret", nil))
	if strings.Contains(buf.String(), "supersecret") {
		t.Fatalf("token leaked into access log: %s", buf.String())
	}
	if !strings.Contains(buf.String(), "/vms/console/ws") {
		t.Fatalf("request not logged: %q", buf.String())
	}
}
