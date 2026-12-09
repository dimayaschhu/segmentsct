// Package consumer reads user events from NATS and keeps the "users" collection up to date.
// Events never touch segment results: only a recalculation does (spec R12).
package consumer

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/nats-io/nats.go"
	"google.golang.org/protobuf/proto"

	segmentsv1 "segmentsct/gen/segments/v1"
	"segmentsct/internal/store"
)

// NATS subjects and their payload types (protobuf, see proto/segments/v1/events.proto).
const (
	SubjectTestUser = "users.test_user" // segmentsv1.TestUserEvent
	SubjectGeo      = "users.geo"       // segmentsv1.GeoUserEvent
)

type Consumer struct {
	users *store.Users
}

// Start subscribes to the user events. When it returns, the server already knows the subscriptions,
// so events published afterwards are not lost.
func Start(nc *nats.Conn, users *store.Users) error {
	c := &Consumer{users: users}
	if _, err := nc.Subscribe(SubjectTestUser, c.onTestUser); err != nil {
		return fmt.Errorf("subscribe to %s: %w", SubjectTestUser, err)
	}
	if _, err := nc.Subscribe(SubjectGeo, c.onGeo); err != nil {
		return fmt.Errorf("subscribe to %s: %w", SubjectGeo, err)
	}
	return nc.Flush()
}

func (c *Consumer) onTestUser(msg *nats.Msg) {
	var ev segmentsv1.TestUserEvent
	if !decode(msg, &ev, ev.GetUserId) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.users.SetTest(ctx, ev.GetUserId(), ev.GetIsTest()); err != nil {
		log.Printf("event on %s for user %d: %v", msg.Subject, ev.GetUserId(), err)
	}
}

func (c *Consumer) onGeo(msg *nats.Msg) {
	var ev segmentsv1.GeoUserEvent
	if !decode(msg, &ev, ev.GetUserId) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.users.SetGeo(ctx, ev.GetUserId(), ev.GetGeo()); err != nil {
		log.Printf("event on %s for user %d: %v", msg.Subject, ev.GetUserId(), err)
	}
}

// decode parses the payload. A bad event (not protobuf, or user_id <= 0) is logged and ignored;
// the consumer keeps running (spec R11).
func decode(msg *nats.Msg, ev proto.Message, userID func() int64) bool {
	if err := proto.Unmarshal(msg.Data, ev); err != nil {
		log.Printf("ignored event on %s: not a valid protobuf: %v", msg.Subject, err)
		return false
	}
	if userID() <= 0 {
		log.Printf("ignored event on %s: user_id must be positive", msg.Subject)
		return false
	}
	return true
}
