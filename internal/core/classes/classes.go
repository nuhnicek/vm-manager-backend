// Package classes groups students into classes so a teacher can manage and deploy labs
// for a whole class at once, and import a class roster from CSV.
package classes

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"vm-manager-backend/types"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const collectionName = "classes"

var (
	ErrNotFound    = errors.New("class not found")
	ErrInvalidName = errors.New("class name must be 1–80 characters")
)

type Class struct {
	ID           string    `bson:"id" json:"id"`
	Name         string    `bson:"name" json:"name"`
	CreatedBy    string    `bson:"created_by" json:"created_by"`
	StudentUUIDs []string  `bson:"student_uuids" json:"student_uuids"`
	CreatedAt    time.Time `bson:"created_at" json:"created_at"`
}

func coll(conn types.Conn) *mongo.Collection {
	return conn.Mongo.Database("lab411").Collection(collectionName)
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 80 {
		return "", ErrInvalidName
	}
	return name, nil
}

// List returns all classes sorted by name. Classes are shared between teachers.
func List(ctx context.Context, conn types.Conn) ([]Class, error) {
	cur, err := coll(conn).Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "name", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := []Class{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].StudentUUIDs == nil {
			out[i].StudentUUIDs = []string{}
		}
	}
	return out, nil
}

func Get(ctx context.Context, conn types.Conn, id string) (*Class, error) {
	var c Class
	if err := coll(conn).FindOne(ctx, bson.M{"id": id}).Decode(&c); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if c.StudentUUIDs == nil {
		c.StudentUUIDs = []string{}
	}
	return &c, nil
}

func Create(ctx context.Context, conn types.Conn, name, createdBy string) (*Class, error) {
	name, err := cleanName(name)
	if err != nil {
		return nil, err
	}
	c := Class{ID: uuid.NewString(), Name: name, CreatedBy: createdBy, StudentUUIDs: []string{}, CreatedAt: time.Now().UTC()}
	if _, err := coll(conn).InsertOne(ctx, c); err != nil {
		return nil, err
	}
	return &c, nil
}

func Rename(ctx context.Context, conn types.Conn, id, name string) error {
	name, err := cleanName(name)
	if err != nil {
		return err
	}
	return mustMatch(coll(conn).UpdateOne(ctx, bson.M{"id": id}, bson.M{"$set": bson.M{"name": name}}))
}

// Delete removes the class only; student accounts and their machines are kept.
func Delete(ctx context.Context, conn types.Conn, id string) error {
	res, err := coll(conn).DeleteOne(ctx, bson.M{"id": id})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// AddStudents adds existing users to the class (duplicates are ignored).
func AddStudents(ctx context.Context, conn types.Conn, id string, studentUUIDs []string) error {
	if len(studentUUIDs) == 0 {
		return nil
	}
	n, err := conn.Mongo.Database("lab411").Collection("users").CountDocuments(ctx, bson.M{"uuid": bson.M{"$in": studentUUIDs}})
	if err != nil {
		return err
	}
	if int(n) != len(dedupe(studentUUIDs)) {
		return fmt.Errorf("some students do not exist")
	}
	return mustMatch(coll(conn).UpdateOne(ctx, bson.M{"id": id},
		bson.M{"$addToSet": bson.M{"student_uuids": bson.M{"$each": dedupe(studentUUIDs)}}}))
}

func RemoveStudent(ctx context.Context, conn types.Conn, id, studentUUID string) error {
	return mustMatch(coll(conn).UpdateOne(ctx, bson.M{"id": id}, bson.M{"$pull": bson.M{"student_uuids": studentUUID}}))
}

// RemoveStudentEverywhere is called when an account is deleted.
func RemoveStudentEverywhere(ctx context.Context, conn types.Conn, studentUUID string) error {
	_, err := coll(conn).UpdateMany(ctx, bson.M{"student_uuids": studentUUID}, bson.M{"$pull": bson.M{"student_uuids": studentUUID}})
	return err
}

func mustMatch(res *mongo.UpdateResult, err error) error {
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
