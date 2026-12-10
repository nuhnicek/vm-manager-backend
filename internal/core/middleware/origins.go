package middleware

import (
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

// desktopOrigins are the origins the Wails desktop client's webview uses.
// A web page cannot claim these, so they are always allowed.
var desktopOrigins = []string{
	"wails://wails",
	"wails://wails.localhost",
	"http://wails.localhost",
	"https://wails.localhost",
}

var (
	originsMu      sync.RWMutex
	allowedOrigins = map[string]bool{}
	allowAny       bool
)

// ConfigureOrigins sets which browser origins may call the API and open console
// WebSockets: the desktop client's origins plus the comma-separated list in
// ALLOWED_ORIGINS (e.g. "https://lab411.skola.cz,http://localhost:5173").
// ALLOWED_ORIGINS=* allows any origin (only for local development).
func ConfigureOrigins(extra string) {
	originsMu.Lock()
	defer originsMu.Unlock()
	allowedOrigins = map[string]bool{}
	allowAny = false
	for _, o := range desktopOrigins {
		allowedOrigins[o] = true
	}
	for _, o := range strings.Split(extra, ",") {
		o = strings.TrimRight(strings.TrimSpace(o), "/")
		switch o {
		case "":
		case "*":
			allowAny = true
		default:
			allowedOrigins[strings.ToLower(o)] = true
		}
	}
}

// ConfigureOriginsFromEnv reads ALLOWED_ORIGINS.
func ConfigureOriginsFromEnv() {
	ConfigureOrigins(os.Getenv("ALLOWED_ORIGINS"))
}

// OriginAllowed reports whether a browser origin is allowed.
func OriginAllowed(origin string) bool {
	originsMu.RLock()
	defer originsMu.RUnlock()
	return allowAny || allowedOrigins[strings.ToLower(strings.TrimRight(origin, "/"))]
}

// sameOrigin reports whether the Origin header names the host the request was sent to,
// i.e. the page was served by this server (the web deployment).
func sameOrigin(r *http.Request, origin string) bool {
	u, err := url.Parse(origin)
	return err == nil && u.Host != "" && strings.EqualFold(u.Host, r.Host)
}

// CheckWebSocketOrigin is a gorilla/websocket CheckOrigin function. Requests without an
// Origin header come from non-browser clients (the desktop app's Go side, CLI tools) and
// are allowed; they still have to pass token authentication. Pages served by this server
// itself (same origin) are allowed too.
func CheckWebSocketOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	return origin == "" || sameOrigin(r, origin) || OriginAllowed(origin)
}

// CORS sends CORS headers only for allowed origins. Disallowed browser origins get no
// CORS headers, so the browser blocks them from reading responses.
func CORS() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.Request.Header.Get("Origin")
		allowed := origin != "" && (sameOrigin(c.Request, origin) || OriginAllowed(origin))
		if allowed {
			h := c.Writer.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Add("Vary", "Origin")
			h.Set("Access-Control-Allow-Headers", "Content-Type, Content-Length, Accept-Encoding, Authorization, Accept, Origin, Cache-Control, X-Requested-With")
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			h.Set("Access-Control-Max-Age", "600")
		}
		if c.Request.Method == http.MethodOptions {
			if allowed {
				c.AbortWithStatus(http.StatusNoContent)
			} else {
				c.AbortWithStatus(http.StatusForbidden)
			}
			return
		}
		c.Next()
	}
}
