package auth

import (
	"context"
	"errors"
	"time"
	"vm-manager-backend/pkg"
	"vm-manager-backend/types"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type UserDocument struct {
	UUID      string `bson:"uuid" json:"uuid"`
	Email     string `bson:"email" json:"email"`
	Username  string `bson:"username,omitempty" json:"username,omitempty"`
	Password  string `bson:"password" json:"-"`
	Role      string `bson:"role,omitempty" json:"role,omitempty"`
	IsTeacher bool   `bson:"is_teacher,omitempty" json:"is_teacher,omitempty"`
}

// ErrInvalidCredentials is returned for an unknown user or a wrong password,
// without revealing which of the two it was.
var ErrInvalidCredentials = errors.New("invalid credentials")

func Login(identifier string, password string, conn types.Conn) (error, string, UserDocument) {
	var user UserDocument
	filter := bson.M{
		"$or": []bson.M{
			{"email": identifier},
			{"username": identifier},
		},
	}

	coll := conn.Mongo.Database("lab411").Collection("users")
	err := coll.FindOne(context.TODO(), filter).Decode(&user)
	if err != nil {
		coll = conn.Mongo.Database("lab411").Collection("Users")
		if err = coll.FindOne(context.TODO(), filter).Decode(&user); err != nil {
			// Spend comparable time on unknown users so response timing
			// does not reveal which accounts exist.
			pkg.VerifyPassword(dummyHash, password)
			return ErrInvalidCredentials, "", user
		}
	}

	ok, needsUpgrade := pkg.VerifyPassword(user.Password, password)
	if !ok {
		return ErrInvalidCredentials, "", user
	}
	if needsUpgrade {
		// Transparently move legacy SHA-256 hashes to bcrypt on successful login.
		if newHash, herr := pkg.HashPassword(password); herr == nil {
			_, _ = coll.UpdateOne(context.TODO(), bson.M{"uuid": user.UUID}, bson.M{"$set": bson.M{"password": newHash}})
		}
	}

	role := user.Role
	if role == "" {
		if user.IsTeacher {
			role = "teacher"
		} else {
			role = "student"
		}
	}
	user.Role = role

	token, err := pkg.NewSessionToken()
	if err != nil {
		return err, "", user
	}
	sessionData := user.UUID + "|" + role
	err = conn.Redis.Set(context.Background(), token, sessionData, 1*time.Hour).Err()
	if err != nil {
		return err, "", user
	}
	return nil, token, user
}

// dummyHash is a bcrypt hash of a random string, used to equalise timing for unknown users.
var dummyHash, _ = pkg.HashPassword("lab411-timing-equaliser")

func GetUserByUUID(conn types.Conn, uuid string) (*UserDocument, error) {
	var user UserDocument
	coll := conn.Mongo.Database("lab411").Collection("users")
	err := coll.FindOne(context.TODO(), bson.M{"uuid": uuid}).Decode(&user)
	if err != nil {
		collUpper := conn.Mongo.Database("lab411").Collection("Users")
		err = collUpper.FindOne(context.TODO(), bson.M{"uuid": uuid}).Decode(&user)
		if err != nil {
			return nil, err
		}
	}
	return &user, nil
}
