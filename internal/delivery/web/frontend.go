// Package web serves the built React frontend so the whole app runs from one origin:
// students open the server's URL in a browser and nothing has to be installed.
package web

import (
	"errors"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

// ServeFrontend serves the files in dir (a Vite build: index.html + assets/) for any
// GET/HEAD request that no API route handled. Hashed files under /assets/ are cached
// for a year; index.html is always revalidated so a new release is picked up at once.
// Requests for unknown paths get index.html only when the client asks for HTML, so API
// clients still see a 404 instead of a web page.
func ServeFrontend(router *gin.Engine, dir string) error {
	index := filepath.Join(dir, "index.html")
	if st, err := os.Stat(index); err != nil || st.IsDir() {
		return errors.New("frontend directory has no index.html: " + dir)
	}
	root := http.Dir(dir)

	router.NoRoute(func(c *gin.Context) {
		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
			c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
			return
		}
		p := path.Clean("/" + c.Request.URL.Path)

		if p != "/" {
			if f, err := root.Open(p); err == nil {
				st, statErr := f.Stat()
				f.Close()
				if statErr == nil && !st.IsDir() {
					if strings.HasPrefix(p, "/assets/") {
						c.Header("Cache-Control", "public, max-age=31536000, immutable")
					} else {
						c.Header("Cache-Control", "no-cache")
					}
					http.ServeFile(c.Writer, c.Request, filepath.Join(dir, filepath.FromSlash(p)))
					return
				}
			}
			// Missing file with an extension (e.g. an old /assets/x.js) or a non-HTML client.
			if path.Ext(p) != "" || !strings.Contains(c.GetHeader("Accept"), "text/html") {
				c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
				return
			}
		}

		c.Header("Cache-Control", "no-cache")
		c.File(index)
	})
	return nil
}
