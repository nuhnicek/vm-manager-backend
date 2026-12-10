package auth

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
	"vm-manager-backend/types"

	"github.com/redis/go-redis/v9"
)

const (
	// SessionIdleTimeout logs a session out after this long without requests.
	SessionIdleTimeout = 1 * time.Hour
	// SessionMaxAge logs a session out this long after login, however active it is.
	SessionMaxAge = 12 * time.Hour
)

var ErrSessionExpired = errors.New("session expired")

// sessionValue is stored in Redis under the token: "uuid|role|issuedUnix".
func sessionValue(uuid, role string, issued time.Time) string {
	return uuid + "|" + role + "|" + strconv.FormatInt(issued.Unix(), 10)
}

type parsedSession struct {
	uuid, role string
	issued     time.Time // zero for sessions created before the issued time was stored
}

func parseSession(v string) parsedSession {
	parts := strings.Split(v, "|")
	s := parsedSession{uuid: parts[0], role: "student"}
	if len(parts) > 1 && parts[1] != "" {
		s.role = parts[1]
	}
	if len(parts) > 2 {
		if sec, err := strconv.ParseInt(parts[2], 10, 64); err == nil {
			s.issued = time.Unix(sec, 0)
		}
	}
	return s
}

// CreateSession stores a new session for the user and returns its token.
func CreateSession(ctx context.Context, rdb *redis.Client, uuid, role string, now time.Time) (string, error) {
	token, err := newToken()
	if err != nil {
		return "", err
	}
	if err := rdb.Set(ctx, token, sessionValue(uuid, role, now), SessionIdleTimeout).Err(); err != nil {
		return "", err
	}
	return token, nil
}

// Session resolves a token to the user's UUID and role and extends its idle timeout.
func Session(token string, conn types.Conn) (error, string, string) {
	ctx := context.TODO()
	val, err := conn.Redis.Get(ctx, token).Result()
	if err != nil {
		return err, "", ""
	}
	s := parseSession(val)
	if !s.issued.IsZero() && time.Since(s.issued) > SessionMaxAge {
		conn.Redis.Del(ctx, token)
		return ErrSessionExpired, "", ""
	}
	conn.Redis.Expire(ctx, token, SessionIdleTimeout)
	return nil, s.uuid, s.role
}

// EndSession deletes a session so its token stops working immediately.
func EndSession(token string, conn types.Conn) error {
	return conn.Redis.Del(context.TODO(), token).Err()
}
