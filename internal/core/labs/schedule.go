package labs

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"vm-manager-backend/internal/core/audit"
	"vm-manager-backend/types"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// MaxScheduleAhead bounds how far in the future a lab can be scheduled.
const MaxScheduleAhead = 400 * 24 * time.Hour

var (
	ErrScheduleInPast  = errors.New("time must be in the future")
	ErrScheduleTooFar  = errors.New("time is too far in the future")
	ErrDeleteBeforeEnd = errors.New("delete time must be after the end time")
)

// ValidateSchedule checks a proposed schedule against now.
func ValidateSchedule(endsAt, deleteAt *time.Time, now time.Time) error {
	for _, t := range []*time.Time{endsAt, deleteAt} {
		if t == nil {
			continue
		}
		if !t.After(now) {
			return ErrScheduleInPast
		}
		if t.Sub(now) > MaxScheduleAhead {
			return ErrScheduleTooFar
		}
	}
	if endsAt != nil && deleteAt != nil && !deleteAt.After(*endsAt) {
		return ErrDeleteBeforeEnd
	}
	return nil
}

func instances(conn types.Conn) *mongo.Collection {
	return conn.Mongo.Database("lab411").Collection("lab_instances")
}

// SetSchedule replaces an instance's schedule (nil clears a time). Setting a new end
// time re-arms the end-of-lesson stop.
func SetSchedule(ctx context.Context, conn types.Conn, instanceID string, endsAt, deleteAt *time.Time) error {
	set, unset := bson.M{"ended": false}, bson.M{}
	if endsAt != nil {
		set["ends_at"] = endsAt.UTC()
	} else {
		unset["ends_at"] = ""
	}
	if deleteAt != nil {
		set["delete_at"] = deleteAt.UTC()
	} else {
		unset["delete_at"] = ""
	}
	update := bson.M{"$set": set}
	if len(unset) > 0 {
		update["$unset"] = unset
	}
	res, err := instances(conn).UpdateOne(ctx, bson.M{"_id": instanceID}, update)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return fmt.Errorf("lab instance %s not found", instanceID)
	}
	return nil
}

// Lifecycle is what the scheduler does to a lab; replaceable in tests.
type Lifecycle struct {
	Stop   func(conn types.Conn, instanceID string) error
	Delete func(conn types.Conn, instanceID string) error
}

var defaultLifecycle = Lifecycle{
	Stop:   func(conn types.Conn, id string) error { return StopLabInstance(conn, id, "", true) },
	Delete: func(conn types.Conn, id string) error { return DeleteLabInstance(conn, id, "", true) },
}

// RunDue performs every schedule action that is due at now. Each instance is claimed
// atomically, so several server replicas never act on the same lab twice.
func RunDue(ctx context.Context, conn types.Conn, now time.Time, lc Lifecycle, sink audit.Sink) (stopped, deleted int) {
	coll := instances(conn)

	// Deletions first: a lab past its delete time does not need stopping.
	for {
		var inst types.LabInstance
		err := coll.FindOneAndUpdate(ctx,
			bson.M{"delete_at": bson.M{"$lte": now}, "deleting": bson.M{"$ne": true}},
			bson.M{"$set": bson.M{"deleting": true}},
			options.FindOneAndUpdate().SetReturnDocument(options.After),
		).Decode(&inst)
		if err != nil {
			if !errors.Is(err, mongo.ErrNoDocuments) {
				log.Printf("lab scheduler: %v", err)
			}
			break
		}
		if err := lc.Delete(conn, inst.ID); err != nil {
			log.Printf("lab scheduler: deleting %s failed: %v", inst.ID, err)
			// Release the claim and retry on a later run.
			_, _ = coll.UpdateOne(ctx, bson.M{"_id": inst.ID}, bson.M{"$unset": bson.M{"deleting": ""}})
			record(sink, now, "lab.auto_delete", inst, 500)
			break
		}
		deleted++
		record(sink, now, "lab.auto_delete", inst, 200)
	}

	for {
		var inst types.LabInstance
		err := coll.FindOneAndUpdate(ctx,
			bson.M{"ends_at": bson.M{"$lte": now}, "ended": bson.M{"$ne": true}},
			bson.M{"$set": bson.M{"ended": true}},
		).Decode(&inst)
		if err != nil {
			if !errors.Is(err, mongo.ErrNoDocuments) {
				log.Printf("lab scheduler: %v", err)
			}
			break
		}
		status := 200
		if err := lc.Stop(conn, inst.ID); err != nil {
			log.Printf("lab scheduler: stopping %s failed: %v", inst.ID, err)
			status = 500
		} else {
			stopped++
		}
		record(sink, now, "lab.auto_stop", inst, status)
	}
	return stopped, deleted
}

func record(sink audit.Sink, now time.Time, action string, inst types.LabInstance, status int) {
	if sink == nil {
		return
	}
	sink.Record(audit.Event{
		Time:        now,
		ActorRole:   "system",
		Action:      action,
		Method:      "SCHEDULE",
		Path:        "/labs/instances/" + inst.ID,
		Status:      status,
		TargetEmail: inst.OwnerEmail,
		Details:     map[string]any{"instance_id": inst.ID, "lab_name": inst.LabName, "student_uuid": inst.OwnerUUID},
	})
}

// StartScheduler runs RunDue every interval until ctx is cancelled.
func StartScheduler(ctx context.Context, conn types.Conn, interval time.Duration, sink audit.Sink) {
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
			if s, d := RunDue(runCtx, conn, time.Now(), defaultLifecycle, sink); s+d > 0 {
				log.Printf("lab scheduler: stopped %d, deleted %d lab(s)", s, d)
			}
			cancel()
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}
