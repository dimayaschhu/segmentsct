package app

import (
	"context"
	"errors"
	"slices"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	segmentsv1 "segmentsct/gen/segments/v1"
	"segmentsct/internal/recalc"
	"segmentsct/internal/store"
)

// segmentServer implements the SegmentService gRPC API.
type segmentServer struct {
	segmentsv1.UnimplementedSegmentServiceServer
	segments *store.Segments
	results  *store.Results
	recalc   *recalc.Recalculator
}

func (s *segmentServer) CreateSegment(ctx context.Context, req *segmentsv1.CreateSegmentRequest) (*segmentsv1.CreateSegmentResponse, error) {
	// Validation only checks that the fields are filled; the content of mongo_query
	// is not checked here, it is parsed at recalculation time.
	var missing []string
	if req.GetId() == 0 {
		missing = append(missing, "id")
	}
	if req.GetName() == "" {
		missing = append(missing, "name")
	}
	if req.GetMongoQuery() == "" {
		missing = append(missing, "mongo_query")
	}
	if len(missing) > 0 {
		return nil, status.Errorf(codes.InvalidArgument, "required fields are not filled: %s", strings.Join(missing, ", "))
	}

	err := s.segments.Create(ctx, store.Segment{
		ID:         req.GetId(),
		Name:       req.GetName(),
		MongoQuery: req.GetMongoQuery(),
	})
	switch {
	case errors.Is(err, store.ErrAlreadyExists):
		return nil, status.Errorf(codes.AlreadyExists, "segment %d already exists", req.GetId())
	case err != nil:
		return nil, status.Errorf(codes.Internal, "save segment: %v", err)
	}
	return &segmentsv1.CreateSegmentResponse{}, nil
}

// GetUsersInSegment always reads the stored result of the last recalculation.
func (s *segmentServer) GetUsersInSegment(ctx context.Context, req *segmentsv1.GetUsersInSegmentRequest) (*segmentsv1.GetUsersInSegmentResponse, error) {
	if _, err := s.segments.Get(ctx, req.GetId()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, status.Errorf(codes.NotFound, "segment %d not found", req.GetId())
		}
		return nil, status.Errorf(codes.Internal, "read segment: %v", err)
	}

	ids, _, err := s.results.Get(ctx, req.GetId()) // not calculated yet: empty list
	if err != nil {
		return nil, status.Errorf(codes.Internal, "read result: %v", err)
	}
	slices.Sort(ids)
	return &segmentsv1.GetUsersInSegmentResponse{UserIds: ids}, nil
}

// RunUpdateAllSegments recalculates every segment and returns when the results are stored.
func (s *segmentServer) RunUpdateAllSegments(ctx context.Context, _ *segmentsv1.RunUpdateAllSegmentsRequest) (*segmentsv1.RunUpdateAllSegmentsResponse, error) {
	updated, err := s.recalc.Run(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "recalculate segments: %v", err)
	}
	return &segmentsv1.RunUpdateAllSegmentsResponse{Updated: int32(updated)}, nil
}
