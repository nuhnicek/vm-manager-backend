package audit

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type memSink struct {
	mu     sync.Mutex
	events []Event
}

func (m *memSink) Record(e Event) { m.mu.Lock(); m.events = append(m.events, e); m.mu.Unlock() }

func setup() (*gin.Engine, *memSink) {
	gin.SetMode(gin.TestMode)
	sink := &memSink{}
	r := gin.New()
	fakeAuth := func(c *gin.Context) { c.Set("uuid", "u-1"); c.Set("role", "student"); c.Next() }
	g := r.Group("", fakeAuth, Middleware(sink))
	g.GET("/vms", func(c *gin.Context) { c.String(200, "list") })
	g.POST("/vms/start", func(c *gin.Context) {
		var body map[string]any
		if err := c.ShouldBindJSON(&body); err != nil || body["vmid"] == nil {
			c.String(400, "handler did not get the body")
			return
		}
		c.String(200, "ok")
	})
	g.DELETE("/projects/:id", func(c *gin.Context) { c.String(403, "no") })
	g.GET("/vms/console/ws", func(c *gin.Context) {}) // pretend upgrade: writes nothing
	g.POST("/teacher/students/:id/reset-password", func(c *gin.Context) { c.String(200, "ok") })
	return r, sink
}

func do(r *gin.Engine, method, path, body string, hdr map[string]string) int {
	var rd io.Reader
	if body != "" {
		rd = bytes.NewBufferString(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code
}

func TestReadOnlyRequestsAreNotAudited(t *testing.T) {
	r, sink := setup()
	do(r, http.MethodGet, "/vms", "", nil)
	if len(sink.events) != 0 {
		t.Fatalf("GET /vms should not be audited: %+v", sink.events)
	}
}

func TestActionRecordedAndBodyStillReachesHandler(t *testing.T) {
	r, sink := setup()
	if code := do(r, http.MethodPost, "/vms/start", `{"vmid": 105, "node": "pve3"}`, nil); code != 200 {
		t.Fatalf("handler failed after audit read the body: %d", code)
	}
	e := sink.events[0]
	if e.Action != "vm.start" || e.ActorUUID != "u-1" || !e.Success || e.Details["vmid"] != float64(105) || e.Details["node"] != "pve3" {
		t.Fatalf("unexpected event: %+v", e)
	}
}

func TestFailuresAndPathParams(t *testing.T) {
	r, sink := setup()
	do(r, http.MethodDelete, "/projects/p-9", "", nil)
	e := sink.events[0]
	if e.Action != "project.delete" || e.Success || e.Status != 403 || e.Params["id"] != "p-9" {
		t.Fatalf("unexpected event: %+v", e)
	}
}

func TestSecretsAreNeverStored(t *testing.T) {
	r, sink := setup()
	do(r, http.MethodPost, "/teacher/students/s-1/reset-password", `{"new_password":"Tajne123","password":"x","note":"ok"}`, nil)
	d := sink.events[0].Details
	if _, ok := d["new_password"]; ok {
		t.Fatal("new_password stored")
	}
	if _, ok := d["password"]; ok {
		t.Fatal("password stored")
	}
	if d["note"] != "ok" {
		t.Fatalf("harmless fields should be kept: %+v", d)
	}
}

func TestConsoleSessionRecordedAsUpgrade(t *testing.T) {
	r, sink := setup()
	do(r, http.MethodGet, "/vms/console/ws?vmid=105&token=SECRET", "", map[string]string{"Upgrade": "websocket", "Connection": "Upgrade"})
	e := sink.events[0]
	if e.Action != "console.terminal" || e.Status != http.StatusSwitchingProtocols || e.Details["vmid"] != "105" {
		t.Fatalf("unexpected event: %+v", e)
	}
	if _, ok := e.Details["token"]; ok {
		t.Fatal("session token from the query string was stored")
	}
}

func TestSanitize(t *testing.T) {
	d := Sanitize([]byte(`{"vmids":[1,2,"x",{"a":1}],"nested":{"a":1},"clipboard_text":"secret","name":"` + string(bytes.Repeat([]byte("a"), 300)) + `"}`))
	if list := d["vmids"].([]any); len(list) != 3 {
		t.Fatalf("arrays keep scalars only: %v", list)
	}
	if _, ok := d["nested"]; ok {
		t.Fatal("nested objects should be skipped")
	}
	if _, ok := d["clipboard_text"]; ok {
		t.Fatal("clipboard content stored")
	}
	if n := len(d["name"].(string)); n > 210 {
		t.Fatalf("long strings should be truncated, got %d bytes", n)
	}
	if Sanitize([]byte("not json")) != nil {
		t.Fatal("invalid JSON should give no details")
	}
}

func TestActionFor(t *testing.T) {
	if ActionFor("GET", "/vms") != "" {
		t.Error("plain GET must not be audited")
	}
	if ActionFor("POST", "/something/new") != "POST /something/new" {
		t.Error("unknown mutating routes are still audited")
	}
	if ActionFor("POST", "/auth/login") != "auth.login" {
		t.Error("login must be audited")
	}
}

func TestQueryFilter(t *testing.T) {
	f := Query{Action: "vm.", FailedOnly: true, Identifier: "jan.novak"}.filter()
	if f["success"] != false || f["$or"] == nil {
		t.Fatalf("filter: %+v", f)
	}
	if re := f["action"].(bson.M)["$regex"]; re != `^vm\.` {
		t.Fatalf("prefix regex: %v", re)
	}
}

func TestTargetUserUUID(t *testing.T) {
	cases := []struct {
		e    Event
		want string
	}{
		{Event{Action: "student.reset_password", Params: map[string]string{"id": "s-1"}}, "s-1"},
		{Event{Action: "lab.deploy", Details: map[string]any{"student_uuid": "s-2"}}, "s-2"},
		{Event{Action: "lab.deploy", Details: map[string]any{"student_uuid": "__ALL_STUDENTS__"}}, ""},
		{Event{Action: "project.delete", Params: map[string]string{"id": "p-1"}}, ""},
	}
	for _, c := range cases {
		if got := c.e.TargetUserUUID(); got != c.want {
			t.Errorf("%s: got %q, want %q", c.e.Action, got, c.want)
		}
	}
}

func TestRosterCSVIsNeverStored(t *testing.T) {
	d := Sanitize([]byte(`{"csv":"jan@skola.cz,TajneHeslo1"}`))
	if d != nil {
		t.Fatalf("roster CSV stored in audit details: %v", d)
	}
}
