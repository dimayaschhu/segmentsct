package store

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// result is a document of the "results" collection: {segmentID, userIDs}, unique index on segmentID.
type result struct {
	SegmentID int64   `bson:"segmentID"`
	UserIDs   []int64 `bson:"userIDs"`
}

type Results struct {
	coll *mongo.Collection
}

func NewResults(db *mongo.Database) *Results {
	return &Results{coll: db.Collection("results")}
}

// Replace stores the result of a segment, fully replacing the previous one.
func (r *Results) Replace(ctx context.Context, segmentID int64, userIDs []int64) error {
	if userIDs == nil {
		userIDs = []int64{}
	}
	_, err := r.coll.ReplaceOne(ctx,
		bson.D{{Key: "segmentID", Value: segmentID}},
		result{SegmentID: segmentID, UserIDs: userIDs},
		options.Replace().SetUpsert(true))
	return err
}

// Get returns the stored result. found is false if the segment has never been calculated.
func (r *Results) Get(ctx context.Context, segmentID int64) (userIDs []int64, found bool, err error) {
	var doc result
	err = r.coll.FindOne(ctx, bson.D{{Key: "segmentID", Value: segmentID}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return doc.UserIDs, true, nil
}
