package audit

import (
	"context"
	"errors"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const CollectionName = "audit"

// MongoSink writes events asynchronously so requests never wait on the database.
// If the buffer fills up (database down or very slow) events are dropped and logged.
type MongoSink struct {
	coll *mongo.Collection
	ch   chan Event
}

func NewMongoSink(client *mongo.Client) *MongoSink {
	s := &MongoSink{
		coll: client.Database("lab411").Collection(CollectionName),
		ch:   make(chan Event, 2048),
	}
	go s.run()
	return s
}

func (s *MongoSink) Record(e Event) {
	select {
	case s.ch <- e:
	default:
		log.Printf("audit: buffer full, dropped %s by %s", e.Action, e.ActorUUID)
	}
}

func (s *MongoSink) run() {
	for e := range s.ch {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if _, err := s.coll.InsertOne(ctx, e); err != nil {
			log.Printf("audit: insert %s failed: %v", e.Action, err)
		}
		cancel()
	}
}

// RetentionDays reads AUDIT_RETENTION_DAYS (default 365, 0 keeps events forever).
func RetentionDays() int {
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("AUDIT_RETENTION_DAYS"))); err == nil && v >= 0 {
		return v
	}
	return 365
}

// EnsureIndexes creates the query indexes and the retention (TTL) index on "time".
// When AUDIT_RETENTION_DAYS changes, the existing TTL index is updated in place.
// With AUDIT_RETENTION_DAYS=0 no TTL index is created (an existing one is left alone).
func EnsureIndexes(ctx context.Context, client *mongo.Client) error {
	db := client.Database("lab411")
	coll := db.Collection(CollectionName)
	if _, err := coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "actor_uuid", Value: 1}, {Key: "time", Value: -1}}},
		{Keys: bson.D{{Key: "action", Value: 1}, {Key: "time", Value: -1}}},
	}); err != nil {
		return err
	}
	days := RetentionDays()
	if days == 0 {
		return nil
	}
	seconds := int32(days * 86400)
	_, err := coll.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "time", Value: -1}},
		Options: options.Index().SetName("time_ttl").SetExpireAfterSeconds(seconds),
	})
	var cmdErr mongo.CommandError
	if errors.As(err, &cmdErr) && (cmdErr.Code == 85 || cmdErr.Code == 86) { // IndexOptionsConflict / IndexKeySpecsConflict
		return db.RunCommand(ctx, bson.D{
			{Key: "collMod", Value: CollectionName},
			{Key: "index", Value: bson.D{{Key: "name", Value: "time_ttl"}, {Key: "expireAfterSeconds", Value: seconds}}},
		}).Err()
	}
	return err
}

// Query filters for listing events.
type Query struct {
	ActorUUIDs []string // match any of these actors
	Identifier string   // also match the e-mail/username typed at login (case-insensitive substring)
	Action     string   // exact action or prefix ending in "." (e.g. "vm.")
	FailedOnly bool
	Before     time.Time // only events strictly older than this (for paging)
	Limit      int
}

func (q Query) filter() bson.M {
	f := bson.M{}
	var or []bson.M
	if len(q.ActorUUIDs) > 0 {
		or = append(or, bson.M{"actor_uuid": bson.M{"$in": q.ActorUUIDs}})
	}
	if q.Identifier != "" {
		re := bson.M{"$regex": regexpQuote(q.Identifier), "$options": "i"}
		or = append(or, bson.M{"details.email": re}, bson.M{"details.username": re})
	}
	if len(or) > 0 {
		f["$or"] = or
	}
	if q.Action != "" {
		if strings.HasSuffix(q.Action, ".") {
			f["action"] = bson.M{"$regex": "^" + regexpQuote(q.Action)}
		} else {
			f["action"] = q.Action
		}
	}
	if q.FailedOnly {
		f["success"] = false
	}
	if !q.Before.IsZero() {
		f["time"] = bson.M{"$lt": q.Before}
	}
	return f
}

func regexpQuote(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(`\.+*?()|[]{}^$`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// List returns matching events, newest first.
func List(ctx context.Context, client *mongo.Client, q Query) ([]Event, error) {
	switch {
	case q.Limit <= 0:
		q.Limit = 100
	case q.Limit > 500:
		q.Limit = 500
	}
	cur, err := client.Database("lab411").Collection(CollectionName).Find(ctx, q.filter(),
		options.Find().SetSort(bson.D{{Key: "time", Value: -1}}).SetLimit(int64(q.Limit)))
	if err != nil {
		return nil, err
	}
	events := []Event{}
	if err := cur.All(ctx, &events); err != nil {
		return nil, err
	}
	return events, nil
}
