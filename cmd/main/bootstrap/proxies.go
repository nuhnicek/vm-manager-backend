package bootstrap

import (
	"os"
	"strings"

	"github.com/gin-gonic/gin"
)

// ConfigureTrustedProxies controls which peers may set X-Forwarded-For / X-Real-IP.
//
// Gin trusts every peer by default, which lets any client fake its IP and dodge
// per-IP login limits. With TRUSTED_PROXIES unset no peer is trusted and the TCP
// peer address is used. Behind a reverse proxy, set it to the proxy's address or
// CIDR, e.g. TRUSTED_PROXIES=127.0.0.1,10.0.10.0/24.
func ConfigureTrustedProxies(router *gin.Engine) error {
	var proxies []string
	for _, p := range strings.Split(os.Getenv("TRUSTED_PROXIES"), ",") {
		if p = strings.TrimSpace(p); p != "" {
			proxies = append(proxies, p)
		}
	}
	return router.SetTrustedProxies(proxies) // nil = trust nobody
}
