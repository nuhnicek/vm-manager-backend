package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"vm-manager-backend/internal/core/audit"
	"vm-manager-backend/internal/core/auth"
	"vm-manager-backend/internal/testutil"
	"vm-manager-backend/pkg"
	"vm-manager-backend/types"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// TestAuthFlowIntegration exercises the real HTTP routes against MongoDB and Redis:
// legacy hash upgrade, sessions, logout, rate limiting and CORS. It creates one
// temporary user in lab411.users and deletes it afterwards.
func TestAuthFlowIntegration(t *testing.T) {
	testutil.RequireIntegration(t, "MONGO_URI", "REDIS_URI")
	t.Setenv("ALLOWED_ORIGINS", "https://lab411.example.cz")

	err, mongoClient := ConnectMongo(os.Getenv("MONGO_URI"))
	if err != nil {
		t.Fatalf("mongo: %v", err)
	}
	err, rdb := ConnectRedis(os.Getenv("REDIS_URI"))
	if err != nil {
		t.Fatalf("redis: %v", err)
	}
	conn := types.Conn{Mongo: mongoClient, Redis: rdb}
	ctx := context.Background()
	if err := audit.EnsureIndexes(ctx, mongoClient); err != nil {
		t.Fatalf("audit indexes: %v", err)
	}
	if err := audit.EnsureIndexes(ctx, mongoClient); err != nil {
		t.Fatalf("audit indexes must be idempotent: %v", err)
	}
	t.Setenv("AUDIT_RETENTION_DAYS", "30")
	if err := audit.EnsureIndexes(ctx, mongoClient); err != nil {
		t.Fatalf("changing retention must update the TTL index: %v", err)
	}
	t.Setenv("AUDIT_RETENTION_DAYS", "")
	if err := audit.EnsureIndexes(ctx, mongoClient); err != nil {
		t.Fatalf("restoring retention: %v", err)
	}

	email := "auth-flow-" + uuid.NewString()[:8] + "@test.invalid"
	userUUID := uuid.NewString()
	users := mongoClient.Database("lab411").Collection("users")
	// Stored the way older versions did: unsalted SHA-256 hex.
	if _, err := users.InsertOne(ctx, bson.M{"uuid": userUUID, "email": email, "password": pkg.SHA256("Heslo123!"), "role": "student"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		users.DeleteOne(ctx, bson.M{"uuid": userUUID})
		rdb.Del(ctx, "login_fail:acct:"+email, "login_fail:ip:192.0.2.1")
	})

	gin.SetMode(gin.TestMode)
	router := gin.New()
	if err := ConfigureTrustedProxies(router); err != nil {
		t.Fatal(err)
	}
	RegisterRouter(router, conn)

	call := func(method, path, token, body string, hdr map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.RemoteAddr = "192.0.2.1:40000"
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	login := func(pw string) *httptest.ResponseRecorder {
		b, _ := json.Marshal(map[string]string{"email": email, "password": pw})
		return call(http.MethodPost, "/auth/login", "", string(b), nil)
	}

	// Wrong password is rejected.
	if w := login("wrong"); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d %s", w.Code, w.Body)
	}

	// Correct password works with the legacy hash and upgrades it to bcrypt.
	w := login("Heslo123!")
	if w.Code != http.StatusOK {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	var lr struct{ Token string }
	json.Unmarshal(w.Body.Bytes(), &lr)
	if len(lr.Token) != 64 {
		t.Fatalf("expected 64-hex token, got %q", lr.Token)
	}
	var stored struct{ Password string }
	users.FindOne(ctx, bson.M{"uuid": userUUID}).Decode(&stored)
	if !strings.HasPrefix(stored.Password, "$2") {
		t.Fatalf("password not upgraded to bcrypt: %q", stored.Password)
	}
	if w := login("Heslo123!"); w.Code != http.StatusOK {
		t.Fatalf("login after upgrade: %d", w.Code)
	}

	// The session works, and each request pushes its idle timeout back out.
	rdb.Expire(ctx, lr.Token, time.Minute)
	if w := call(http.MethodGet, "/ping", lr.Token, "", nil); w.Code != http.StatusOK {
		t.Fatalf("ping: %d", w.Code)
	}
	if ttl := rdb.TTL(ctx, lr.Token).Val(); ttl < auth.SessionIdleTimeout-time.Minute {
		t.Fatalf("idle timeout not extended: ttl=%v", ttl)
	}

	// Logout kills the token.
	if w := call(http.MethodPost, "/auth/logout", lr.Token, "", nil); w.Code != http.StatusOK {
		t.Fatalf("logout: %d", w.Code)
	}
	if w := call(http.MethodGet, "/ping", lr.Token, "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("token still valid after logout: %d", w.Code)
	}

	// After 5 failures the account is locked, even for the right password.
	for i := 0; i < auth.MaxFailuresPerAccount; i++ {
		login("wrong")
	}
	w = login("Heslo123!")
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After, got %d %v", w.Code, w.Header())
	}

	// Audit log: logins were recorded (asynchronously) without the password.
	auditColl := mongoClient.Database("lab411").Collection("audit")
	t.Cleanup(func() {
		auditColl.DeleteMany(ctx, bson.M{"$or": []bson.M{{"actor_uuid": userUUID}, {"details.email": email}}})
	})
	var okLogins, failedLogins int64
	for i := 0; i < 40; i++ {
		okLogins, _ = auditColl.CountDocuments(ctx, bson.M{"action": "auth.login", "actor_uuid": userUUID, "success": true})
		failedLogins, _ = auditColl.CountDocuments(ctx, bson.M{"action": "auth.login", "details.email": email, "success": false})
		if okLogins >= 2 && failedLogins >= 7 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if okLogins < 2 || failedLogins < 7 {
		t.Fatalf("audit: expected >=2 successful and >=7 failed logins, got %d and %d", okLogins, failedLogins)
	}
	if n, _ := auditColl.CountDocuments(ctx, bson.M{"details.password": bson.M{"$exists": true}}); n != 0 {
		t.Fatalf("audit stored %d passwords", n)
	}
	if n, _ := auditColl.CountDocuments(ctx, bson.M{"action": "auth.logout", "actor_uuid": userUUID}); n != 1 {
		t.Fatalf("audit: logout not recorded (%d)", n)
	}

	// Teachers can read the log, filtered by the student's e-mail; students cannot.
	teacherToken, err := auth.CreateSession(ctx, rdb, "teacher-"+userUUID, "teacher", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	studentToken, _ := auth.CreateSession(ctx, rdb, userUUID, "student", time.Now())
	t.Cleanup(func() { rdb.Del(ctx, teacherToken, studentToken) })
	if w := call(http.MethodGet, "/teacher/audit", studentToken, "", nil); w.Code != http.StatusForbidden {
		t.Fatalf("student read the audit log: %d", w.Code)
	}
	w = call(http.MethodGet, "/teacher/audit?actor="+email+"&limit=500", teacherToken, "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("teacher audit list: %d %s", w.Code, w.Body)
	}
	var list struct {
		Events []struct {
			Action     string `json:"action"`
			ActorEmail string `json:"actor_email"`
			Success    bool   `json:"success"`
		} `json:"events"`
	}
	json.Unmarshal(w.Body.Bytes(), &list)
	var sawEmail, sawFailure bool
	for _, e := range list.Events {
		sawEmail = sawEmail || e.ActorEmail == email
		sawFailure = sawFailure || (e.Action == "auth.login" && !e.Success)
	}
	if !sawEmail || !sawFailure {
		t.Fatalf("filtered list should include the user's own actions (with e-mail) and failed logins: %s", w.Body)
	}

	// CORS: only the configured origin is allowed.
	if w := call(http.MethodOptions, "/vms", "", "", map[string]string{"Origin": "https://evil.example"}); w.Code != http.StatusForbidden {
		t.Fatalf("preflight from foreign origin: %d", w.Code)
	}
	if w := call(http.MethodOptions, "/vms", "", "", map[string]string{"Origin": "https://lab411.example.cz"}); w.Code != http.StatusNoContent {
		t.Fatalf("preflight from allowed origin: %d", w.Code)
	}
}
