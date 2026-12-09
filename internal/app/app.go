// Package app wires the service together: MongoDB, the gRPC server, and (step 6) the NATS consumer.
package app

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/nats-io/nats.go"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"

	segmentsv1 "segmentsct/gen/segments/v1"
	"segmentsct/internal/config"
	"segmentsct/internal/consumer"
	"segmentsct/internal/recalc"
	"segmentsct/internal/store"
)

type App struct {
	cfg    config.Config
	mongo  *mongo.Client
	nats   *nats.Conn
	lis    net.Listener
	server *grpc.Server
}

// New connects to MongoDB and NATS, subscribes to the user events, binds the gRPC port and registers the service.
// Nothing is served until Serve is called.
func New(cfg config.Config) (*App, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	mc, err := mongo.Connect(ctx, options.Client().ApplyURI(cfg.MongoURI))
	if err != nil {
		return nil, fmt.Errorf("connect to MongoDB at %s: %w", cfg.MongoURI, err)
	}
	if err := mc.Ping(ctx, nil); err != nil {
		_ = mc.Disconnect(context.Background())
		return nil, fmt.Errorf("MongoDB is not reachable at %s: %w", cfg.MongoURI, err)
	}
	db := mc.Database(cfg.MongoDB)
	if err := store.EnsureIndexes(ctx, db); err != nil {
		_ = mc.Disconnect(context.Background())
		return nil, err
	}

	nc, err := nats.Connect(cfg.NATSURL, nats.Timeout(5*time.Second))
	if err != nil {
		_ = mc.Disconnect(context.Background())
		return nil, fmt.Errorf("NATS is not reachable at %s: %w", cfg.NATSURL, err)
	}
	segments, users, results := store.NewSegments(db), store.NewUsers(db), store.NewResults(db)
	if err := consumer.Start(nc, users); err != nil {
		nc.Close()
		_ = mc.Disconnect(context.Background())
		return nil, err
	}

	lis, err := net.Listen("tcp", cfg.GRPCAddr)
	if err != nil {
		nc.Close()
		_ = mc.Disconnect(context.Background())
		return nil, fmt.Errorf("listen on %s: %w", cfg.GRPCAddr, err)
	}

	srv := grpc.NewServer()
	segmentsv1.RegisterSegmentServiceServer(srv, &segmentServer{
		segments: segments,
		results:  results,
		recalc:   recalc.New(segments, users, results),
	})
	reflection.Register(srv) // lets grpcurl list methods without .proto files
	return &App{cfg: cfg, mongo: mc, nats: nc, lis: lis, server: srv}, nil
}

// Addr returns the real listen address (useful when GRPCAddr used port 0).
func (a *App) Addr() string { return a.lis.Addr().String() }

// Serve blocks until Stop is called.
func (a *App) Serve() error { return a.server.Serve(a.lis) }

// Stop finishes in-flight calls and events, shuts the server down and closes the NATS and MongoDB connections.
func (a *App) Stop() {
	a.server.GracefulStop()
	_ = a.nats.Drain() // handles the messages already received, then closes
	for deadline := time.Now().Add(2 * time.Second); !a.nats.IsClosed() && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	_ = a.mongo.Disconnect(context.Background())
}
