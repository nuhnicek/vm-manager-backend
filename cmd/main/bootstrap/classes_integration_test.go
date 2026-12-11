package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"vm-manager-backend/internal/core/auth"
	"vm-manager-backend/internal/testutil"
	"vm-manager-backend/types"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// TestClassesIntegration covers classes end to end: create, CSV import (new + existing
// accounts, bad lines), login with a generated password, membership changes, audit
// redaction and cleanup when an account is deleted.
func TestClassesIntegration(t *testing.T) {
	testutil.RequireIntegration(t, "MONGO_URI", "REDIS_URI")
	err, m := ConnectMongo(os.Getenv("MONGO_URI"))
	if err != nil {
		t.Fatal(err)
	}
	err, rdb := ConnectRedis(os.Getenv("REDIS_URI"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterRouter(router, types.Conn{Mongo: m, Redis: rdb})

	suffix := uuid.NewString()[:8]
	existingEmail := "existing-" + suffix + "@test.invalid"
	newEmail := "new-" + suffix + "@test.invalid"
	existingUUID := uuid.NewString()
	users := m.Database("lab411").Collection("users")
	users.InsertOne(ctx, bson.M{"uuid": existingUUID, "email": existingEmail, "password": "x", "role": "student"})
	t.Cleanup(func() {
		users.DeleteMany(ctx, bson.M{"email": bson.M{"$in": []string{existingEmail, newEmail}}})
		m.Database("lab411").Collection("classes").DeleteMany(ctx, bson.M{"name": "IT3 " + suffix})
		m.Database("lab411").Collection("audit").DeleteMany(ctx, bson.M{"actor_uuid": "teacher-" + suffix})
	})

	teacherTok, _ := auth.CreateSession(ctx, rdb, "teacher-"+suffix, "teacher", time.Now())
	studentTok, _ := auth.CreateSession(ctx, rdb, existingUUID, "student", time.Now())
	t.Cleanup(func() { rdb.Del(ctx, teacherTok, studentTok) })

	call := func(method, path, tok string, body any) (*httptest.ResponseRecorder, map[string]any) {
		var buf bytes.Buffer
		if body != nil {
			json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Content-Type", "application/json")
		if tok != "" {
			req.Header.Set("Authorization", tok)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w, out
	}

	if w, _ := call("POST", "/teacher/classes", studentTok, map[string]string{"name": "x"}); w.Code != http.StatusForbidden {
		t.Fatalf("student created a class: %d", w.Code)
	}
	if w, _ := call("POST", "/teacher/classes", teacherTok, map[string]string{"name": "  "}); w.Code != http.StatusBadRequest {
		t.Fatalf("blank name accepted: %d", w.Code)
	}
	w, class := call("POST", "/teacher/classes", teacherTok, map[string]string{"name": "IT3 " + suffix})
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	id := class["id"].(string)

	roster := "email;heslo\n" + existingEmail + ";\n" + newEmail + ";\nnot-an-email;\n"
	w, res := call("POST", "/teacher/classes/"+id+"/import", teacherTok, map[string]string{"csv": roster})
	if w.Code != http.StatusOK {
		t.Fatalf("import: %d %s", w.Code, w.Body)
	}
	created := res["created"].([]any)
	if len(created) != 1 || len(res["added"].([]any)) != 1 || len(res["errors"].([]any)) != 1 {
		t.Fatalf("import result: %s", w.Body)
	}
	pw := created[0].(map[string]any)["password"].(string)

	// The new student can log in with the generated password.
	if w, _ := call("POST", "/auth/login", "", map[string]string{"email": newEmail, "password": pw}); w.Code != http.StatusOK {
		t.Fatalf("login with generated password: %d %s", w.Code, w.Body)
	}

	// Re-importing reports them as already in the class.
	_, res = call("POST", "/teacher/classes/"+id+"/import", teacherTok, map[string]string{"csv": existingEmail + "\n" + newEmail})
	if len(res["already"].([]any)) != 2 || len(res["created"].([]any)) != 0 {
		t.Fatalf("re-import: %v", res)
	}

	var stored struct {
		StudentUUIDs []string `bson:"student_uuids"`
	}
	classes := m.Database("lab411").Collection("classes")
	classes.FindOne(ctx, bson.M{"id": id}).Decode(&stored)
	if len(stored.StudentUUIDs) != 2 {
		t.Fatalf("members: %v", stored.StudentUUIDs)
	}

	if w, _ := call("DELETE", "/teacher/classes/"+id+"/students/"+existingUUID, teacherTok, nil); w.Code != http.StatusOK {
		t.Fatalf("remove member: %d", w.Code)
	}
	if w, _ := call("POST", "/teacher/classes/"+id+"/students", teacherTok, map[string]any{"student_uuids": []string{"no-such-user"}}); w.Code == http.StatusOK {
		t.Fatal("adding a non-existent user should fail")
	}

	// Deleting the account removes it from the class.
	var newUser struct {
		UUID string `bson:"uuid"`
	}
	users.FindOne(ctx, bson.M{"email": newEmail}).Decode(&newUser)
	if w, _ := call("DELETE", "/teacher/students/"+newUser.UUID, teacherTok, nil); w.Code != http.StatusOK {
		t.Fatalf("delete student: %d", w.Code)
	}
	classes.FindOne(ctx, bson.M{"id": id}).Decode(&stored)
	if len(stored.StudentUUIDs) != 0 {
		t.Fatalf("deleted account still in class: %v", stored.StudentUUIDs)
	}

	// The audit log recorded the import without the roster.
	auditColl := m.Database("lab411").Collection("audit")
	var n int64
	for i := 0; i < 40 && n == 0; i++ {
		n, _ = auditColl.CountDocuments(ctx, bson.M{"action": "class.import", "actor_uuid": "teacher-" + suffix})
		time.Sleep(50 * time.Millisecond)
	}
	if n == 0 {
		t.Fatal("class.import not audited")
	}
	if c, _ := auditColl.CountDocuments(ctx, bson.M{"details.csv": bson.M{"$exists": true}}); c != 0 {
		t.Fatal("roster CSV stored in the audit log")
	}

	if w, _ := call("DELETE", "/teacher/classes/"+id, teacherTok, nil); w.Code != http.StatusOK {
		t.Fatalf("delete class: %d", w.Code)
	}
	if w, _ := call("PUT", "/teacher/classes/"+id, teacherTok, map[string]string{"name": "x"}); w.Code != http.StatusNotFound {
		t.Fatalf("rename deleted class: %d", w.Code)
	}
}
