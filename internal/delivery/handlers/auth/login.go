package auth

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"vm-manager-backend/internal/core/auth"
	"vm-manager-backend/types"

	"github.com/gin-gonic/gin"
)

type LoginRequest struct {
	Email    string `json:"email"`
	Username string `json:"username"`
	Password string `json:"password"`
}

func Login(conn types.Conn) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body LoginRequest
		err := c.ShouldBindBodyWithJSON(&body)
		if err != nil {
			fmt.Println(err)
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
			return
		}
		identifier := body.Email
		if identifier == "" {
			identifier = body.Username
		}
		if identifier == "" || body.Password == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "username and password required"})
			return
		}
		limiter := auth.LoginLimiter{Store: conn.Redis}
		ctx := c.Request.Context()
		ip := c.ClientIP()
		if blocked, wait := limiter.Blocked(ctx, identifier, ip); blocked {
			c.Header("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			c.JSON(http.StatusTooManyRequests, gin.H{
				"error":               "too many failed login attempts, try again later",
				"retry_after_seconds": int(math.Ceil(wait.Seconds())),
			})
			return
		}

		err, session, userDoc := auth.Login(identifier, body.Password, conn)
		if err != nil {
			limiter.RecordFailure(ctx, identifier, ip)
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid username or password"})
			return
		}
		limiter.RecordSuccess(ctx, identifier)
		// Identify the actor for the audit log.
		c.Set("uuid", userDoc.UUID)
		c.Set("role", userDoc.Role)
		role := userDoc.Role
		if role == "" {
			if userDoc.IsTeacher {
				role = "teacher"
			} else {
				role = "student"
			}
		}
		c.JSON(http.StatusOK, gin.H{
			"message": "Login successful",
			"token":   session,
			"user":    identifier,
			"role":    role,
			"uuid":    userDoc.UUID,
		})
	}
}

// Logout ends the caller's session on the server.
func Logout(conn types.Conn) gin.HandlerFunc {
	return func(c *gin.Context) {
		token := c.GetString("token")
		if token != "" {
			if err := auth.EndSession(token, conn); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "logout failed"})
				return
			}
		}
		c.JSON(http.StatusOK, gin.H{"message": "logged out"})
	}
}
