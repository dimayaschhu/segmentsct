package component

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	segmentsv1 "segmentsct/gen/segments/v1"
)

// eventTypes maps a NATS subject to the protobuf type of its payload.
// A new event is one new line here, no new step needed.
var eventTypes = map[string]protoreflect.MessageDescriptor{
	"users.test_user": (&segmentsv1.TestUserEvent{}).ProtoReflect().Descriptor(),
	"users.geo":       (&segmentsv1.GeoUserEvent{}).ProtoReflect().Descriptor(),
}

// scenarioState is the result of the last gRPC call in the current scenario.
type scenarioState struct {
	called bool
	resp   *dynamicpb.Message
	err    error
}

var cur scenarioState

func registerSteps(sc *godog.ScenarioContext) {
	sc.Step(`^I call method "([^"]*)" with request$`, iCallMethod)
	sc.Step(`^I receive response$`, iReceiveResponse)
	sc.Step(`^I receive error "([^"]*)"$`, iReceiveError)
	sc.Step(`^I publish an event to "([^"]*)" with message$`, iPublishEvent)
	sc.Step(`^I wait (\d+) milliseconds$`, iWait)
	sc.Step(`^I sleep for (\d+) seconds$`, iSleep)
}

// iCallMethod calls any method of the service by name; the request is protojson.
func iCallMethod(method string, doc *godog.DocString) error {
	md, fullName, err := findMethod(method)
	if err != nil {
		return err
	}
	req := dynamicpb.NewMessage(md.Input())
	if err := unmarshalJSON(doc.Content, req); err != nil {
		return fmt.Errorf("request for %s: %w", method, err)
	}
	resp := dynamicpb.NewMessage(md.Output())

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cur = scenarioState{called: true, resp: resp, err: conn.Invoke(ctx, fullName, req, resp)}
	return nil // a gRPC error is not a step failure: the next step asserts it
}

func iReceiveResponse(doc *godog.DocString) error {
	if !cur.called {
		return fmt.Errorf("no method has been called yet in this scenario")
	}
	if cur.err != nil {
		return fmt.Errorf("expected a response, but the call failed: %v", cur.err)
	}

	expected := dynamicpb.NewMessage(cur.resp.Descriptor())
	if err := unmarshalJSON(doc.Content, expected); err != nil {
		return fmt.Errorf("expected response: %w", err)
	}
	want, err := canonical(expected)
	if err != nil {
		return err
	}
	got, err := canonical(cur.resp)
	if err != nil {
		return err
	}

	// Only the fields written in the scenario are checked (subset), but arrays are compared exactly,
	// and [] means "empty": canonical() emits empty lists, so {"user_ids": []} really asserts emptiness.
	var written map[string]any
	if err := json.Unmarshal([]byte(doc.Content), &written); err != nil {
		return err
	}
	for key := range written {
		fd := fieldByAnyName(cur.resp.Descriptor(), key)
		if fd == nil {
			return fmt.Errorf("unknown field %q in expected response", key)
		}
		name := fd.JSONName()
		if !subset(want[name], got[name]) {
			return fmt.Errorf("field %q: expected %v, got %v (full response: %v)", key, want[name], got[name], got)
		}
	}
	return nil
}

func iReceiveError(name string) error {
	if !cur.called {
		return fmt.Errorf("no method has been called yet in this scenario")
	}
	var want codes.Code
	if err := want.UnmarshalJSON([]byte(strconv.Quote(name))); err != nil {
		return fmt.Errorf("unknown gRPC status code %q", name)
	}
	if cur.err == nil {
		return fmt.Errorf("expected error %s, but the call succeeded", name)
	}
	if got := status.Code(cur.err); got != want {
		return fmt.Errorf("expected error %s, got %s: %v", name, got, cur.err)
	}
	return nil
}

func iPublishEvent(subject string, doc *godog.DocString) error {
	md, ok := eventTypes[subject]
	if !ok {
		return fmt.Errorf("no event type registered for subject %q (add it to eventTypes)", subject)
	}
	msg := dynamicpb.NewMessage(md)
	if err := unmarshalJSON(doc.Content, msg); err != nil {
		return fmt.Errorf("event for %s: %w", subject, err)
	}
	data, err := proto.Marshal(msg)
	if err != nil {
		return err
	}
	if err := nc.Publish(subject, data); err != nil {
		return err
	}
	return nc.Flush()
}

// iWait pauses for the given milliseconds, multiplied by PAUSE_SCALE (use 3 in a slow CI).
func iWait(ms int) error {
	scale := 1.0
	if v := os.Getenv("PAUSE_SCALE"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
			scale = f
		}
	}
	time.Sleep(time.Duration(float64(ms)*scale) * time.Millisecond)
	return nil
}

// iSleep is for live demos: it stops the scenario so a person can look into MongoDB.
// The data is still there: it is cleaned only after the scenario ends. PAUSE_SCALE does not apply.
func iSleep(seconds int) error {
	fmt.Printf("\n>>> DEMO: sleeping %d seconds. Look into MongoDB now: %s, database %q\n\n", seconds, cfg.MongoURI, cfg.MongoDB)
	time.Sleep(time.Duration(seconds) * time.Second)
	return nil
}

// findMethod looks a gRPC method up by name in the generated descriptors.
func findMethod(name string) (protoreflect.MethodDescriptor, string, error) {
	services := segmentsv1.File_segments_v1_segments_proto.Services()
	for i := 0; i < services.Len(); i++ {
		sd := services.Get(i)
		if md := sd.Methods().ByName(protoreflect.Name(name)); md != nil {
			return md, "/" + string(sd.FullName()) + "/" + name, nil
		}
	}
	return nil, "", fmt.Errorf("unknown gRPC method %q", name)
}

// unmarshalJSON fills msg from protojson. One convenience: a string field may be written as a JSON
// object or array (mongo_query), and it is turned into the string, so scenarios need no escaped quotes.
func unmarshalJSON(text string, msg *dynamicpb.Message) error {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber() // keep int64 values exact
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}

	fields := msg.Descriptor().Fields()
	for i := 0; i < fields.Len(); i++ {
		fd := fields.Get(i)
		if fd.Kind() != protoreflect.StringKind || fd.IsList() {
			continue
		}
		for _, key := range []string{fd.JSONName(), string(fd.Name())} {
			if v, ok := raw[key]; ok {
				if _, isString := v.(string); !isString {
					raw[key] = marshalPlain(v)
				}
			}
		}
	}
	return protojson.Unmarshal([]byte(marshalPlain(raw)), msg)
}

// marshalPlain is json.Marshal without HTML escaping (<, > and & stay as they are).
func marshalPlain(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSpace(buf.String())
}

// canonical renders a message as a generic JSON tree, with empty lists and zero values included.
func canonical(m proto.Message) (map[string]any, error) {
	b, err := protojson.MarshalOptions{EmitUnpopulated: true}.Marshal(m)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// subset reports whether every field of want is present in got with the same value.
// Objects are compared as subsets, arrays and scalars exactly.
func subset(want, got any) bool {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return false
		}
		for k, v := range w {
			if !subset(v, g[k]) {
				return false
			}
		}
		return true
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return false
		}
		for i := range w {
			if !subset(w[i], g[i]) {
				return false
			}
		}
		return true
	default:
		return reflect.DeepEqual(want, got)
	}
}

func fieldByAnyName(md protoreflect.MessageDescriptor, key string) protoreflect.FieldDescriptor {
	fields := md.Fields()
	for i := 0; i < fields.Len(); i++ {
		fd := fields.Get(i)
		if fd.JSONName() == key || string(fd.Name()) == key {
			return fd
		}
	}
	return nil
}
