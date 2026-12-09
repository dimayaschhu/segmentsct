// Package store holds the MongoDB access of the service.
package store

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

var (
	// ErrAlreadyExists is returned by Segments.Create when the segment id is taken.
	ErrAlreadyExists = errors.New("segment already exists")
	// ErrNotFound is returned by Segments.Get for an unknown segment id.
	ErrNotFound = errors.New("segment not found")
)

// Segment is a document of the "segments" collection (unique index on id).
type Segment struct {
	ID         int64  `bson:"id"`
	Name       string `bson:"name"`
	MongoQuery string `bson:"mongoQuery"`
}

type Segments struct {
	coll *mongo.Collection
}

func NewSegments(db *mongo.Database) *Segments {
	return &Segments{coll: db.Collection("segments")}
}

// Create stores a new segment. It never overwrites an existing one.
func (s *Segments) Create(ctx context.Context, seg Segment) error {
	_, err := s.coll.InsertOne(ctx, seg)
	if mongo.IsDuplicateKeyError(err) {
		return ErrAlreadyExists
	}
	return err
}

func (s *Segments) Get(ctx context.Context, id int64) (Segment, error) {
	var seg Segment
	err := s.coll.FindOne(ctx, bson.D{{Key: "id", Value: id}}).Decode(&seg)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Segment{}, ErrNotFound
	}
	return seg, err
}

// List returns all segments ordered by id.
func (s *Segments) List(ctx context.Context) ([]Segment, error) {
	cur, err := s.coll.Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	var segs []Segment
	if err := cur.All(ctx, &segs); err != nil {
		return nil, err
	}
	return segs, nil
}
