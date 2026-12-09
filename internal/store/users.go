package store

import (
	"context"
	"fmt"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// Users reads the "users" collection: {id, geo, isTest}, unique index on id.
type Users struct {
	coll *mongo.Collection
}

func NewUsers(db *mongo.Database) *Users {
	return &Users{coll: db.Collection("users")}
}

// FindIDs runs a segment's mongoQuery (a MongoDB filter in Extended JSON) against the users
// and returns the matching user ids in ascending order.
// An invalid query returns an error; the caller decides what to do with the segment.
func (u *Users) FindIDs(ctx context.Context, mongoQuery string) ([]int64, error) {
	var filter bson.D
	if err := bson.UnmarshalExtJSON([]byte(mongoQuery), false, &filter); err != nil {
		return nil, fmt.Errorf("parse mongo_query: %w", err)
	}
	if filter == nil {
		filter = bson.D{}
	}

	opts := options.Find().
		SetProjection(bson.D{{Key: "id", Value: 1}, {Key: "_id", Value: 0}}).
		SetSort(bson.D{{Key: "id", Value: 1}})
	cur, err := u.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, fmt.Errorf("run mongo_query: %w", err)
	}
	var docs []struct {
		ID int64 `bson:"id"`
	}
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("read users: %w", err)
	}

	ids := make([]int64, 0, len(docs))
	for _, d := range docs {
		ids = append(ids, d.ID)
	}
	return ids, nil
}

// SetGeo creates or updates a user: sets geo and leaves isTest alone (a new user gets isTest=false).
func (u *Users) SetGeo(ctx context.Context, id int64, geo string) error {
	return u.upsert(ctx, id,
		bson.D{{Key: "geo", Value: geo}},
		bson.D{{Key: "isTest", Value: false}})
}

// SetTest creates or updates a user: sets isTest and leaves geo alone (a new user gets geo="").
func (u *Users) SetTest(ctx context.Context, id int64, isTest bool) error {
	return u.upsert(ctx, id,
		bson.D{{Key: "isTest", Value: isTest}},
		bson.D{{Key: "geo", Value: ""}})
}

// upsert writes only the fields it is given, so the two kinds of events never overwrite each other.
// Repeating the same call changes nothing (idempotent), and the last call wins.
func (u *Users) upsert(ctx context.Context, id int64, set, setOnInsert bson.D) error {
	filter := bson.D{{Key: "id", Value: id}}
	update := bson.D{{Key: "$set", Value: set}, {Key: "$setOnInsert", Value: setOnInsert}}
	opts := options.Update().SetUpsert(true)

	_, err := u.coll.UpdateOne(ctx, filter, update, opts)
	if mongo.IsDuplicateKeyError(err) {
		// Two upserts of a brand-new user raced on the unique index; the user exists now, so retry as an update.
		_, err = u.coll.UpdateOne(ctx, filter, update, opts)
	}
	return err
}
