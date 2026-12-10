package middleware

import (
	"net/http"
	"strings"
	"vm-manager-backend/internal/core/auth"
	"vm-manager-backend/types"

	"github.com/gin-gonic/gin"
)

func Auth(conn types.Conn) gin.HandlerFunc {
	return func(c *gin.Context) {
		session := c.GetHeader("Authorization")
		if session == "" {
			session = c.Query("token")
		}
		if session == "" {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		if strings.HasPrefix(session, "Bearer ") {
			session = strings.TrimPrefix(session, "Bearer ")
		}
		err, uuid, role := auth.Session(session, conn)
		if err != nil {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		c.Set("uuid", uuid)
		c.Set("role", role)
		c.Set("token", session)
		c.Next()
	}
}

func RequireTeacher(conn types.Conn) gin.HandlerFunc {
	return func(c *gin.Context) {
		roleVal, exists := c.Get("role")
		if !exists {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		role, ok := roleVal.(string)
		if !ok || (role != "teacher" && role != "admin") {
			c.JSON(http.StatusForbidden, gin.H{"error": "forbidden: teacher role required"})
			c.Abort()
			return
		}
		c.Next()
	}
}
