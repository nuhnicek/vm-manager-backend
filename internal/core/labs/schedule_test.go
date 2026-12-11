package labs

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vm-manager-backend/internal/core/audit"
	"vm-manager-backend/internal/testutil"
	"vm-manager-backend/types"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func ptr(t time.Time) *time.Time { return &t }

func TestValidateSchedule(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name          string
		ends, deletes *time.Time
		want          error
	}{
		{"nothing", nil, nil, nil},
		{"end of lesson", ptr(now.Add(45 * time.Minute)), nil, nil},
		{"end and delete", ptr(now.Add(time.Hour)), ptr(now.Add(7 * 24 * time.Hour)), nil},
		{"end in the past", ptr(now.Add(-time.Minute)), nil, ErrScheduleInPast},
		{"end now", ptr(now), nil, ErrScheduleInPast},
		{"delete before end", ptr(now.Add(2 * time.Hour)), ptr(now.Add(time.Hour)), ErrDeleteBeforeEnd},
		{"too far", nil, ptr(now.Add(MaxScheduleAhead + time.Hour)), ErrScheduleTooFar},
	}
	for _, c := range cases {
		if got := ValidateSchedule(c.ends, c.deletes, now); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

type memSink struct {
	mu     sync.Mutex
	events []audit.Event
}

func (s *memSink) Record(e audit.Event) { s.mu.Lock(); s.events = append(s.events, e); s.mu.Unlock() }

// TestRunDueIntegration checks the scheduler against Mongo: due labs are stopped or
// deleted exactly once, even with two replicas running at the same moment.
func TestRunDueIntegration(t *testing.T) {
	testutil.RequireIntegration(t, "MONGO_URI")
	client, err := mongo.Connect(options.Client().ApplyURI(os.Getenv("MONGO_URI")))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	conn := types.Conn{Mongo: client}
	coll := instances(conn)

	now := time.Now().UTC().Truncate(time.Second)
	tag := uuid.NewString()[:8]
	id := func(n string) string { return "sched-" + tag + "-" + n }
	docs := []any{
		types.LabInstance{ID: id("ended"), Status: "running", OwnerUUID: "s1", EndsAt: ptr(now.Add(-time.Minute))},
		types.LabInstance{ID: id("future"), Status: "running", OwnerUUID: "s2", EndsAt: ptr(now.Add(time.Hour))},
		types.LabInstance{ID: id("expired"), Status: "stopped", OwnerUUID: "s3", EndsAt: ptr(now.Add(-48 * time.Hour)), Ended: true, DeleteAt: ptr(now.Add(-time.Minute))},
		types.LabInstance{ID: id("unscheduled"), Status: "running", OwnerUUID: "s4"},
	}
	if _, err := coll.InsertMany(ctx, docs); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { coll.DeleteMany(ctx, bson.M{"_id": bson.M{"$regex": "^sched-" + tag}}) })

	var stops, deletes sync.Map
	var stopCalls, deleteCalls atomic.Int32
	lc := Lifecycle{
		Stop: func(_ types.Conn, id string) error {
			stopCalls.Add(1)
			stops.Store(id, true)
			return nil
		},
		Delete: func(c types.Conn, id string) error {
			deleteCalls.Add(1)
			deletes.Store(id, true)
			_, err := instances(c).DeleteOne(ctx, bson.M{"_id": id})
			return err
		},
	}
	sink := &memSink{}

	// Two "replicas" at once.
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); RunDue(ctx, conn, now, lc, sink) }()
	}
	wg.Wait()

	// Ignore labs from other tests sharing the database.
	countOurs := func(m *sync.Map) (n int, ids []string) {
		m.Range(func(k, _ any) bool {
			if s := k.(string); len(s) > 15 && s[:15] == "sched-"+tag+"-" {
				n++
				ids = append(ids, s)
			}
			return true
		})
		return
	}
	if n, ids := countOurs(&stops); n != 1 || ids[0] != id("ended") {
		t.Fatalf("stopped %v, want only the ended lab", ids)
	}
	if n, ids := countOurs(&deletes); n != 1 || ids[0] != id("expired") {
		t.Fatalf("deleted %v, want only the expired lab", ids)
	}
	if stopCalls.Load() < 1 || deleteCalls.Load() < 1 {
		t.Fatal("nothing ran")
	}

	var ended types.LabInstance
	coll.FindOne(ctx, bson.M{"_id": id("ended")}).Decode(&ended)
	if !ended.Ended {
		t.Fatal("ended lab not marked")
	}
	if n, _ := coll.CountDocuments(ctx, bson.M{"_id": id("expired")}); n != 0 {
		t.Fatal("expired lab still in the database")
	}

	// A second run does nothing more.
	before := stopCalls.Load() + deleteCalls.Load()
	RunDue(ctx, conn, now, lc, sink)
	if stopCalls.Load()+deleteCalls.Load() != before {
		t.Fatal("scheduler acted twice on the same lab")
	}

	// Rescheduling re-arms the stop.
	if err := SetSchedule(ctx, conn, id("ended"), ptr(now.Add(30*time.Minute)), nil); err != nil {
		t.Fatal(err)
	}
	RunDue(ctx, conn, now.Add(31*time.Minute), lc, sink)
	if stopCalls.Load() != 2 {
		t.Fatalf("rescheduled lab not stopped again (stop calls %d)", stopCalls.Load())
	}

	sink.mu.Lock()
	defer sink.mu.Unlock()
	actions := map[string]int{}
	for _, e := range sink.events {
		if d, _ := e.Details["instance_id"].(string); len(d) > 6 && d[:6] == "sched-" {
			actions[e.Action]++
		}
	}
	if actions["lab.auto_stop"] < 2 || actions["lab.auto_delete"] < 1 {
		t.Fatalf("audit events: %v", actions)
	}
}
