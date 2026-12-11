// Package audit records who did what, when and from where: logins, VM and network
// changes, console sessions and teacher actions. Events go to the Mongo `audit`
// collection and are kept for AUDIT_RETENTION_DAYS (default 365).
package audit

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// Event is one recorded action.
type Event struct {
	Time       time.Time `bson:"time" json:"time"`
	ActorUUID  string    `bson:"actor_uuid,omitempty" json:"actor_uuid,omitempty"`
	ActorRole  string    `bson:"actor_role,omitempty" json:"actor_role,omitempty"`
	ActorEmail string    `bson:"-" json:"actor_email,omitempty"` // resolved when listing
	// TargetEmail is the affected user's e-mail for student.* actions and lab deployments
	// (resolved when listing).
	TargetEmail string            `bson:"-" json:"target_email,omitempty"`
	IP          string            `bson:"ip" json:"ip"`
	Action      string            `bson:"action" json:"action"`
	Method      string            `bson:"method" json:"method"`
	Path        string            `bson:"path" json:"path"`
	Params      map[string]string `bson:"params,omitempty" json:"params,omitempty"`
	Details     map[string]any    `bson:"details,omitempty" json:"details,omitempty"`
	Status      int               `bson:"status" json:"status"`
	Success     bool              `bson:"success" json:"success"`
	DurationMs  int64             `bson:"duration_ms" json:"duration_ms"`
}

// Sink stores events. Record must not block the request for long.
type Sink interface {
	Record(Event)
}

// actions maps "METHOD route" to a stable action name used for filtering and display.
var actions = map[string]string{
	"POST /auth/login":  "auth.login",
	"POST /auth/logout": "auth.logout",

	"POST /vms/create":      "vm.create",
	"POST /vms/start":       "vm.start",
	"POST /vms/stop":        "vm.stop",
	"POST /vms/delete":      "vm.delete",
	"POST /vms/ip":          "vm.set_ip",
	"POST /vms/:id/project": "vm.assign_project",
	"POST /catalog/deploy":  "catalog.deploy",

	"POST /vms/network/create":         "network.create",
	"POST /vms/network/disconnect":     "network.disconnect",
	"POST /vms/network/remove":         "network.remove",
	"POST /vms/network/delete":         "network.remove",
	"POST /vms/network/add-nic":        "network.add_nic",
	"POST /vms/network/lab-connect":    "network.lab_connect",
	"POST /vms/network/lab-disconnect": "network.lab_disconnect",

	"GET /vms/console/ws":                "console.terminal",
	"GET /vms/console/vnc":               "console.vnc",
	"POST /vms/console/external":         "console.external_start",
	"GET /vms/console/external/file":     "console.external_profile",
	"DELETE /vms/console/external/:vmid": "console.external_stop",
	"POST /vms/console/clipboard":        "console.clipboard",

	"POST /projects":                 "project.create",
	"PUT /projects/:id":              "project.update",
	"DELETE /projects/:id":           "project.delete",
	"POST /projects/:id/vms":         "project.add_vm",
	"DELETE /projects/:id/vms/:vmid": "project.remove_vm",

	"POST /labs/templates":           "lab_template.create",
	"PUT /labs/templates/:id":        "lab_template.update",
	"DELETE /labs/templates/:id":     "lab_template.delete",
	"POST /labs/deploy":              "lab.deploy",
	"POST /labs/instances/:id/start": "lab.start",
	"POST /labs/instances/:id/stop":  "lab.stop",
	"DELETE /labs/instances/:id":     "lab.delete",

	"POST /teacher/students":                     "student.create",
	"DELETE /teacher/students/:id":               "student.delete",
	"POST /teacher/students/:id/reset-password":  "student.reset_password",
	"POST /teacher/vms/bulk-action":              "vm.bulk_action",
	"POST /vms/templates/convert":                "template.convert",
	"POST /vms/templates/clone-as-template":      "template.clone",
	"POST /teacher/classes":                      "class.create",
	"PUT /teacher/classes/:id":                   "class.rename",
	"DELETE /teacher/classes/:id":                "class.delete",
	"POST /teacher/classes/:id/students":         "class.add_students",
	"DELETE /teacher/classes/:id/students/:uuid": "class.remove_student",
	"POST /teacher/classes/:id/import":           "class.import",
	"POST /teacher/nodes":                        "node.register",
	"DELETE /teacher/nodes/:id":                  "node.remove",
	"POST /teacher/nodes/refresh":                "node.refresh",
}

// ActionFor returns the action name for a method and route, or "" if the request
// is not audited. Unknown mutating routes are still audited under "METHOD route".
func ActionFor(method, route string) string {
	if a, ok := actions[method+" "+route]; ok {
		return a
	}
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return method + " " + route
	}
	return ""
}

const maxBodyBytes = 64 << 10

// Middleware records audited requests to sink. Mount it after authentication so the
// actor is known; for /auth/login the handler sets "uuid" and "role" on success.
func Middleware(sink Sink) gin.HandlerFunc {
	return func(c *gin.Context) {
		action := ActionFor(c.Request.Method, c.FullPath())
		if action == "" {
			c.Next()
			return
		}

		var details map[string]any
		if c.Request.Body != nil && strings.HasPrefix(c.ContentType(), "application/json") {
			raw, _ := io.ReadAll(io.LimitReader(c.Request.Body, maxBodyBytes))
			c.Request.Body = io.NopCloser(io.MultiReader(bytes.NewReader(raw), c.Request.Body))
			details = Sanitize(raw)
		}
		for k, v := range c.Request.URL.Query() {
			if len(v) > 0 && k != "token" && !sensitive(k) {
				if details == nil {
					details = map[string]any{}
				}
				details[k] = truncate(v[0])
			}
		}

		start := time.Now()
		c.Next()

		status := c.Writer.Status()
		// A hijacked WebSocket connection keeps the default 200: it was upgraded.
		if status == http.StatusOK && strings.EqualFold(c.GetHeader("Upgrade"), "websocket") {
			status = http.StatusSwitchingProtocols
		}

		var params map[string]string
		if len(c.Params) > 0 {
			params = make(map[string]string, len(c.Params))
			for _, p := range c.Params {
				params[p.Key] = truncate(p.Value)
			}
		}

		sink.Record(Event{
			Time:       start.UTC(),
			ActorUUID:  c.GetString("uuid"),
			ActorRole:  c.GetString("role"),
			IP:         c.ClientIP(),
			Action:     action,
			Method:     c.Request.Method,
			Path:       c.FullPath(),
			Params:     params,
			Details:    details,
			Status:     status,
			Success:    status < 400,
			DurationMs: time.Since(start).Milliseconds(),
		})
	}
}

// Sanitize turns a JSON request body into loggable details: secrets and free-form
// content are dropped, strings are truncated and only small scalar arrays are kept.
func Sanitize(raw []byte) map[string]any {
	var body map[string]any
	if json.Unmarshal(raw, &body) != nil {
		return nil
	}
	out := map[string]any{}
	for k, v := range body {
		if sensitive(k) {
			continue
		}
		if clean, ok := cleanValue(v); ok {
			out[k] = clean
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// "csv" covers class roster imports, which may contain initial passwords.
var sensitiveParts = []string{"pass", "secret", "token", "key", "clipboard", "text", "content", "data", "script", "csv"}

func sensitive(key string) bool {
	k := strings.ToLower(key)
	for _, p := range sensitiveParts {
		if strings.Contains(k, p) {
			return true
		}
	}
	return false
}

func cleanValue(v any) (any, bool) {
	switch t := v.(type) {
	case string:
		return truncate(t), true
	case float64, bool, nil:
		return t, true
	case []any:
		if len(t) > 50 {
			t = t[:50]
		}
		list := make([]any, 0, len(t))
		for _, item := range t {
			switch it := item.(type) {
			case string:
				list = append(list, truncate(it))
			case float64, bool:
				list = append(list, it)
			}
		}
		return list, true
	}
	return nil, false // nested objects are skipped
}

func truncate(s string) string {
	const max = 200
	if len(s) > max {
		return s[:max] + "…"
	}
	return s
}

// TargetUserUUID returns the UUID of the user an event acted on, if any.
func (e Event) TargetUserUUID() string {
	if strings.HasPrefix(e.Action, "student.") && e.Params["id"] != "" {
		return e.Params["id"]
	}
	if e.Action == "class.remove_student" && e.Params["uuid"] != "" {
		return e.Params["uuid"]
	}
	if s, ok := e.Details["student_uuid"].(string); ok && s != "__ALL_STUDENTS__" {
		return s
	}
	return ""
}
