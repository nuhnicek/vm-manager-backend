package bootstrap

import (
	"fmt"
	"net/url"
	"time"

	"github.com/gin-gonic/gin"
)

// redactedQueryParams are never written to the access log. Console WebSockets carry the
// session token in the URL (browsers cannot set headers on WebSocket requests).
var redactedQueryParams = []string{"token"}

// RedactURL returns the request path and query with secret parameters replaced.
func RedactURL(u *url.URL) string {
	if u.RawQuery == "" {
		return u.Path
	}
	q := u.Query()
	changed := false
	for _, k := range redactedQueryParams {
		if q.Has(k) {
			q.Set(k, "REDACTED")
			changed = true
		}
	}
	if !changed {
		return u.Path + "?" + u.RawQuery
	}
	return u.Path + "?" + q.Encode()
}

// RequestLogger is Gin's access log without secrets in URLs.
func RequestLogger() gin.HandlerFunc {
	return gin.LoggerWithFormatter(func(p gin.LogFormatterParams) string {
		path := p.Path
		if p.Request != nil && p.Request.URL != nil {
			path = RedactURL(p.Request.URL)
		}
		return fmt.Sprintf("[GIN] %s | %3d | %13v | %15s | %-7s %q\n%s",
			p.TimeStamp.Format(time.DateTime), p.StatusCode, p.Latency, p.ClientIP, p.Method, path, p.ErrorMessage)
	})
}
