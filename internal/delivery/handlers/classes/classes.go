package classes

import (
	"context"
	"errors"
	"net/http"
	"time"

	core "vm-manager-backend/internal/core/classes"
	"vm-manager-backend/internal/core/teacher"
	"vm-manager-backend/types"

	"github.com/gin-gonic/gin"
)

func ctx(c *gin.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.Request.Context(), 30*time.Second)
}

func fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, core.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, core.ErrInvalidName):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}

func List(conn types.Conn) gin.HandlerFunc {
	return func(c *gin.Context) {
		cx, cancel := ctx(c)
		defer cancel()
		list, err := core.List(cx, conn)
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, list)
	}
}

type nameBody struct {
	Name string `json:"name"`
}

func Create(conn types.Conn) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body nameBody
		if err := c.ShouldBindJSON(&body); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
			return
		}
		cx, cancel := ctx(c)
		defer cancel()
		class, err := core.Create(cx, conn, body.Name, c.GetString("uuid"))
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusCreated, class)
	}
}

func Rename(conn types.Conn) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body nameBody
		if err := c.ShouldBindJSON(&body); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
			return
		}
		cx, cancel := ctx(c)
		defer cancel()
		if err := core.Rename(cx, conn, c.Param("id"), body.Name); err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "renamed"})
	}
}

func Delete(conn types.Conn) gin.HandlerFunc {
	return func(c *gin.Context) {
		cx, cancel := ctx(c)
		defer cancel()
		if err := core.Delete(cx, conn, c.Param("id")); err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "deleted"})
	}
}

type studentsBody struct {
	StudentUUIDs []string `json:"student_uuids"`
}

func AddStudents(conn types.Conn) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body studentsBody
		if err := c.ShouldBindJSON(&body); err != nil || len(body.StudentUUIDs) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "student_uuids is required"})
			return
		}
		cx, cancel := ctx(c)
		defer cancel()
		if err := core.AddStudents(cx, conn, c.Param("id"), body.StudentUUIDs); err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "added"})
	}
}

func RemoveStudent(conn types.Conn) gin.HandlerFunc {
	return func(c *gin.Context) {
		cx, cancel := ctx(c)
		defer cancel()
		if err := core.RemoveStudent(cx, conn, c.Param("id"), c.Param("uuid")); err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "removed"})
	}
}

type importBody struct {
	CSV string `json:"csv"`
}

// Import adds a CSV roster to the class. New accounts are created with the given or a
// generated password; the response is the only place those passwords appear.
func Import(conn types.Conn) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body importBody
		if err := c.ShouldBindJSON(&body); err != nil || body.CSV == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "csv is required"})
			return
		}
		if len(body.CSV) > 256<<10 {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "csv too large"})
			return
		}
		cx, cancel := ctx(c)
		defer cancel()
		res, err := core.Import(cx, conn, c.Param("id"), body.CSV, func(email, password string) (string, error) {
			u, err := teacher.CreateStudent(conn, email, password, "student")
			if err != nil {
				return "", err
			}
			return u.UUID, nil
		})
		if err != nil {
			fail(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, res)
	}
}
