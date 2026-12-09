package store

import (
	"context"
	"fmt"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// EnsureIndexes creates the unique indexes the service relies on. It is safe to call on every start.
// A unique index is what makes "create a segment with an existing id" fail atomically in MongoDB.
func EnsureIndexes(ctx context.Context, db *mongo.Database) error {
	unique := []struct{ collection, field string }{
		{"segments", "id"},
		{"users", "id"},
		{"results", "segmentID"},
	}
	for _, u := range unique {
		model := mongo.IndexModel{
			Keys:    bson.D{{Key: u.field, Value: 1}},
			Options: options.Index().SetUnique(true),
		}
		if _, err := db.Collection(u.collection).Indexes().CreateOne(ctx, model); err != nil {
			return fmt.Errorf("create unique index %s.%s: %w", u.collection, u.field, err)
		}
	}
	return nil
}
