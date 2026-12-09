// Package recalc recalculates segments: the users of every segment are found by its mongoQuery
// and stored in the results collection.
package recalc

import (
	"context"
	"log"
	"sync"

	"segmentsct/internal/store"
)

type Recalculator struct {
	segments *store.Segments
	users    *store.Users
	results  *store.Results

	// mu makes sure only one recalculation runs at a time (spec R14): a second call waits
	// for the first to finish and then runs in full. One process only; several instances would need a shared lock.
	mu sync.Mutex
}

func New(segments *store.Segments, users *store.Users, results *store.Results) *Recalculator {
	return &Recalculator{segments: segments, users: users, results: results}
}

// Run recalculates all segments and returns how many were updated.
// A segment whose query fails is skipped: it does not stop the others and is not counted.
func (r *Recalculator) Run(ctx context.Context) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	segments, err := r.segments.List(ctx)
	if err != nil {
		return 0, err
	}

	updated := 0
	for _, seg := range segments {
		ids, err := r.users.FindIDs(ctx, seg.MongoQuery)
		if err != nil {
			log.Printf("segment %d skipped: %v", seg.ID, err)
			continue
		}
		if err := r.results.Replace(ctx, seg.ID, ids); err != nil {
			log.Printf("segment %d skipped: store result: %v", seg.ID, err)
			continue
		}
		updated++
	}
	return updated, nil
}
