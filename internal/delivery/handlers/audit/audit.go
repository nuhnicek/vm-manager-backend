package audit

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	coreaudit "vm-manager-backend/internal/core/audit"
	"vm-manager-backend/types"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type userRef struct {
	UUID     string `bson:"uuid"`
	Email    string `bson:"email"`
	Username string `bson:"username"`
}

// List returns audit events, newest first.
//
// Query parameters: actor (e-mail, username or UUID; substring match), action (exact,
// or a prefix ending in "." such as "vm."), failed=1, before (RFC 3339 time of the
// oldest event already shown, for paging), limit (default 100, max 500).
func List(conn types.Conn) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
		defer cancel()
		users := conn.Mongo.Database("lab411").Collection("users")

		q := coreaudit.Query{
			Action:     strings.TrimSpace(c.Query("action")),
			FailedOnly: c.Query("failed") == "1" || c.Query("failed") == "true",
		}
		q.Limit, _ = strconv.Atoi(c.Query("limit"))
		if b := c.Query("before"); b != "" {
			t, err := time.Parse(time.RFC3339Nano, b)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "before must be an RFC 3339 time"})
				return
			}
			q.Before = t
		}

		if actor := strings.TrimSpace(c.Query("actor")); actor != "" {
			re := bson.M{"$regex": regexQuote(actor), "$options": "i"}
			var matches []userRef
			cur, err := users.Find(ctx, bson.M{"$or": []bson.M{{"email": re}, {"username": re}, {"uuid": actor}}})
			if err == nil {
				_ = cur.All(ctx, &matches)
			}
			q.ActorUUIDs = []string{actor}
			for _, u := range matches {
				q.ActorUUIDs = append(q.ActorUUIDs, u.UUID)
			}
			q.Identifier = actor
		}

		events, err := coreaudit.List(ctx, conn.Mongo, q)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load audit log"})
			return
		}

		// Attach e-mail addresses for display.
		uuidSet := map[string]bool{}
		for _, e := range events {
			if e.ActorUUID != "" {
				uuidSet[e.ActorUUID] = true
			}
			if t := e.TargetUserUUID(); t != "" {
				uuidSet[t] = true
			}
		}
		if len(uuidSet) > 0 {
			ids := make([]string, 0, len(uuidSet))
			for id := range uuidSet {
				ids = append(ids, id)
			}
			var refs []userRef
			if cur, err := users.Find(ctx, bson.M{"uuid": bson.M{"$in": ids}}); err == nil {
				_ = cur.All(ctx, &refs)
			}
			emails := map[string]string{}
			for _, r := range refs {
				if r.Email != "" {
					emails[r.UUID] = r.Email
				} else {
					emails[r.UUID] = r.Username
				}
			}
			for i := range events {
				events[i].ActorEmail = emails[events[i].ActorUUID]
				events[i].TargetEmail = emails[events[i].TargetUserUUID()]
			}
		}

		c.JSON(http.StatusOK, gin.H{"events": events})
	}
}

func regexQuote(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(`\.+*?()|[]{}^$`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}
