// Package component holds the Godog component tests. They treat the service as a black box:
// the only inputs are gRPC calls and NATS events, the only outputs are gRPC responses.
// The service runs inside the test process, against the real NATS and MongoDB from docker compose.
package component

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/nats-io/nats.go"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"segmentsct/internal/app"
	"segmentsct/internal/config"
)

var (
	cfg      config.Config
	svc      *app.App
	conn     *grpc.ClientConn
	nc       *nats.Conn
	mongoCli *mongo.Client
	database *mongo.Database

	// suiteErr is set when the infrastructure could not start; every scenario then fails with it.
	suiteErr error
)

// collections are emptied after every scenario (and once before the run).
var collections = []string{"segments", "users", "results"}

func TestComponent(t *testing.T) {
	paths := []string{"features"}
	if os.Getenv("DEMO") == "1" {
		paths = []string{"demo"} // demo scenarios live apart, so a normal run and CI never execute them
	}

	suite := godog.TestSuite{
		Name:                 "component",
		TestSuiteInitializer: initSuite,
		ScenarioInitializer:  initScenario,
		Options: &godog.Options{
			Format:   "pretty",
			Paths:    paths,
			Tags:     os.Getenv("TAGS"), // e.g. TAGS=@smoke; empty means every scenario
			Strict:   true,
			TestingT: t,
		},
	}
	if suite.Run() != 0 {
		t.Fatal("component tests failed")
	}
}

func initSuite(sc *godog.TestSuiteContext) {
	sc.BeforeSuite(func() { suiteErr = startInfra() })
	sc.AfterSuite(stopInfra)
}

func initScenario(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		cur = scenarioState{}
		return ctx, suiteErr
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if suiteErr != nil {
			return ctx, nil
		}
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		return ctx, cleanCollections(cctx)
	})
	registerSteps(sc)
}

func startInfra() error {
	cfg = config.FromEnv()
	cfg.GRPCAddr = "127.0.0.1:0"
	if os.Getenv("MONGO_DB") == "" {
		cfg.MongoDB = "segments_ct" // never touch a developer's own database
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var err error
	mongoCli, err = mongo.Connect(ctx, options.Client().ApplyURI(cfg.MongoURI))
	if err != nil {
		return fmt.Errorf("connect to MongoDB at %s: %w", cfg.MongoURI, err)
	}
	if err = mongoCli.Ping(ctx, nil); err != nil {
		return fmt.Errorf("MongoDB is not reachable at %s (run `make up`): %w", cfg.MongoURI, err)
	}
	database = mongoCli.Database(cfg.MongoDB)

	nc, err = nats.Connect(cfg.NATSURL, nats.Timeout(5*time.Second))
	if err != nil {
		return fmt.Errorf("NATS is not reachable at %s (run `make up`): %w", cfg.NATSURL, err)
	}

	svc, err = app.New(cfg)
	if err != nil {
		return err
	}
	go func() { _ = svc.Serve() }()

	conn, err = grpc.NewClient(svc.Addr(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return fmt.Errorf("create gRPC client: %w", err)
	}

	return cleanCollections(ctx) // leftovers from an interrupted run
}

func stopInfra() {
	if conn != nil {
		_ = conn.Close()
	}
	if svc != nil {
		svc.Stop()
	}
	if nc != nil {
		nc.Close()
	}
	if mongoCli != nil {
		_ = mongoCli.Disconnect(context.Background())
	}
}

// cleanCollections empties the collections so the next scenario starts from an empty database.
func cleanCollections(ctx context.Context) error {
	for _, name := range collections {
		if _, err := database.Collection(name).DeleteMany(ctx, bson.D{}); err != nil {
			return fmt.Errorf("clean collection %s: %w", name, err)
		}
	}
	return nil
}
