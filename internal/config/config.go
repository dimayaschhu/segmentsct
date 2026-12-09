// Package config reads service settings from environment variables.
package config

import "os"

type Config struct {
	// GRPCAddr is the address the gRPC server listens on. Use "127.0.0.1:0" in tests to get a free port.
	GRPCAddr string
	NATSURL  string
	MongoURI string
	MongoDB  string
}

func FromEnv() Config {
	return Config{
		GRPCAddr: env("GRPC_ADDR", ":50051"),
		NATSURL:  env("NATS_URL", "nats://localhost:4222"),
		MongoURI: env("MONGO_URI", "mongodb://localhost:27017"),
		MongoDB:  env("MONGO_DB", "segments"),
	}
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
