// Copyright 2024. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package redis

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
)

// newMiniClient points NewClient at an in-process Redis so the telemetry
// tests run without a daemon.
func newMiniClient(t *testing.T) (*Client, error) {
	t.Helper()
	mr := miniredis.RunT(t)
	host, port, err := net.SplitHostPort(mr.Addr())
	if err != nil {
		return nil, err
	}
	t.Setenv("REDIS_HOST", host)
	t.Setenv("REDIS_PORT", port)
	t.Setenv("REDIS_PASSWORD", "")
	t.Setenv("REDIS_DB", "0")
	t.Setenv("REDIS_CLUSTER_MODE", "false")
	t.Setenv("REDIS_TLS_ENABLED", "false")
	t.Setenv("REDIS_ADDRS", "")
	return NewClient()
}

func TestChannelKind(t *testing.T) {
	tests := []struct {
		channel string
		kind    string
	}{
		{channel: "room", kind: "public"},
		{channel: "private-room", kind: "private"},
		{channel: "presence-room", kind: "presence"},
	}
	for _, tt := range tests {
		if got := channelKind(tt.channel); got != tt.kind {
			t.Errorf("channelKind(%q) = %q, want %q", tt.channel, got, tt.kind)
		}
	}
}

func TestClampLimitAndCapRunes(t *testing.T) {
	if got := clampLimit(0, defaultMessageLimit, maxMessageLimit); got != defaultMessageLimit {
		t.Errorf("clampLimit(0) = %d", got)
	}
	if got := clampLimit(-3, defaultErrorLimit, maxErrorLimit); got != defaultErrorLimit {
		t.Errorf("clampLimit(-3) = %d", got)
	}
	if got := clampLimit(12, defaultMessageLimit, maxMessageLimit); got != 12 {
		t.Errorf("clampLimit(12) = %d", got)
	}
	if got := clampLimit(900, defaultMessageLimit, maxMessageLimit); got != maxMessageLimit {
		t.Errorf("clampLimit(900) = %d", got)
	}

	long := strings.Repeat("é", 600)
	got := capRunes(long, maxErrorRunes)
	if len([]rune(got)) != maxErrorRunes {
		t.Errorf("capRunes length = %d", len([]rune(got)))
	}
	if capRunes("abc", maxErrorRunes) != "abc" {
		t.Error("capRunes shortened a short string")
	}
	if socketListJSON(nil) != "[]" {
		t.Errorf("socketListJSON(nil) = %s", socketListJSON(nil))
	}
	if got := parseStringSlice(""); len(got) != 0 {
		t.Fatalf("parseStringSlice empty = %#v", got)
	}
	if got := parseStringSlice("null"); len(got) != 0 {
		t.Fatalf("parseStringSlice null = %#v", got)
	}
	if got := parseStringSlice("nope"); len(got) != 0 {
		t.Fatalf("parseStringSlice invalid = %#v", got)
	}
	parsed := parseStringSlice(`["b","a"]`)
	if len(parsed) != 2 || parsed[0] != "b" || parsed[1] != "a" {
		t.Fatalf("parseStringSlice = %#v", parsed)
	}
	if !parseBoolWord("true") || parseBoolWord("false") || parseBoolWord("") {
		t.Error("parseBoolWord mismatch")
	}
}

func TestRecordAfterStop(t *testing.T) {
	client := &Client{stop: make(chan struct{})}
	close(client.stop)

	client.RecordMessage(RecordedMessage{Event: "late"})
	client.RecordError(RecordedError{Message: "late"})
	if got := client.Dropped(); got != 0 {
		t.Fatalf("Dropped() = %d, want 0", got)
	}
}

func TestTelemetryIndexesAndTrail(t *testing.T) {
	client, err := newMiniClient(t)
	if err != nil {
		t.Fatalf("failed to create redis client: %v", err)
	}

	appID := "telemetry-" + uuid.NewString()
	socketID := "sock-" + uuid.NewString()
	channelID := "private-" + uuid.NewString()
	ctx := context.Background()
	var streamID string

	t.Cleanup(func() {
		cleanupCtx := context.Background()
		if streamID != "" {
			_ = client.rdb.XDel(cleanupCtx, telemetryMessageStream, streamID).Err() //nolint:gosec // best-effort cleanup of our entry
		}
		keys := []string{
			appChannelsKey(appID),
			appConnectionsKey(appID),
			appSocketChannelsKey(appID, socketID),
			appConnectionKey(appID, socketID),
			appSubscriptionsKey(appID, channelID),
			appSubscriptionKey(appID, channelID, socketID),
		}
		for _, key := range keys {
			if delErr := client.rdb.Del(cleanupCtx, key).Err(); delErr != nil {
				t.Errorf("delete %s: %v", key, delErr)
			}
		}
		if closeErr := client.Close(); closeErr != nil {
			t.Errorf("close redis: %v", closeErr)
		}
	})

	if err = client.RegisterConnection(appID, socketID); err != nil {
		t.Fatalf("register connection: %v", err)
	}
	if err = client.SubscribeToChannel(appID, channelID, socketID, `{"user_id":"u-1"}`); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	assertIndexTTL(ctx, t, client, appConnectionsKey(appID))
	assertIndexTTL(ctx, t, client, appChannelsKey(appID))
	assertIndexTTL(ctx, t, client, appSocketChannelsKey(appID, socketID))

	channels, err := client.ListOpenChannels(ctx, appID)
	if err != nil {
		t.Fatalf("list channels: %v", err)
	}
	if channels == nil {
		t.Fatal("channels slice is nil")
	}
	channel, ok := findOpenChannel(channels, channelID)
	if !ok {
		t.Fatalf("channel %s not listed: %#v", channelID, channels)
	}
	if channel.Kind != "private" {
		t.Errorf("kind = %q, want private", channel.Kind)
	}
	if channel.Subscribers != 1 {
		t.Errorf("subscribers = %d, want 1", channel.Subscribers)
	}

	members, err := client.ListChannelMembers(ctx, appID, channelID)
	if err != nil {
		t.Fatalf("list members: %v", err)
	}
	if len(members) != 1 {
		t.Fatalf("members = %#v, want one", members)
	}
	if members[0].UserID != "u-1" {
		t.Errorf("user id = %q, want u-1", members[0].UserID)
	}
	if members[0].InstanceID != client.GetInstanceID() {
		t.Errorf("member instance = %q, want %q", members[0].InstanceID, client.GetInstanceID())
	}
	if members[0].SocketID != socketID {
		t.Errorf("member socket = %q, want %q", members[0].SocketID, socketID)
	}

	connections, err := client.ListOpenConnections(ctx, appID)
	if err != nil {
		t.Fatalf("list connections: %v", err)
	}
	if connections == nil {
		t.Fatal("connections slice is nil")
	}
	conn, ok := findOpenConnection(connections, socketID)
	if !ok {
		t.Fatalf("socket %s not listed: %#v", socketID, connections)
	}
	if !containsString(conn.Channels, channelID) {
		t.Errorf("connection channels = %#v, want %s", conn.Channels, channelID)
	}
	if conn.InstanceID != client.GetInstanceID() {
		t.Errorf("connection instance = %q", conn.InstanceID)
	}

	if err = client.UnsubscribeFromChannel(appID, channelID, socketID); err != nil {
		t.Fatalf("unsubscribe: %v", err)
	}
	channels, err = client.ListOpenChannels(ctx, appID)
	if err != nil {
		t.Fatalf("list channels after unsubscribe: %v", err)
	}
	if channels == nil {
		t.Fatal("channels slice is nil after unsubscribe")
	}
	if _, ok = findOpenChannel(channels, channelID); ok {
		t.Fatal("channel still listed after unsubscribe")
	}

	if err = client.UnregisterConnection(appID, socketID); err != nil {
		t.Fatalf("unregister: %v", err)
	}
	connections, err = client.ListOpenConnections(ctx, appID)
	if err != nil {
		t.Fatalf("list connections after unregister: %v", err)
	}
	if connections == nil {
		t.Fatal("connections slice is nil after unregister")
	}
	if _, ok = findOpenConnection(connections, socketID); ok {
		t.Fatal("connection still listed after unregister")
	}

	eventName := "evt-" + appID
	client.RecordMessage(RecordedMessage{
		Timestamp:    time.Now().UTC(),
		AppID:        appID,
		Channel:      channelID,
		Event:        eventName,
		Source:       "api",
		InstanceID:   client.GetInstanceID(),
		LocalSockets: []string{"s-b", "s-a"},
		LocalCount:   2,
		RemoteCount:  1,
		RemoteFanout: false,
		OK:           true,
		Preview:      "hello",
	})

	var recorded RecordedMessage
	waitUntil(t, 2*time.Second, func() (bool, error) {
		msgs, listErr := client.ListRecordedMessages(ctx, appID, channelID, 100)
		if listErr != nil {
			return false, listErr
		}
		for i := range msgs {
			if msgs[i].Event == eventName {
				recorded = msgs[i]
				return true, nil
			}
		}
		return false, nil
	})
	streamID = recorded.ID
	if recorded.ID == "" {
		t.Fatal("recorded message id is empty")
	}
	if recorded.AppID != appID || recorded.Channel != channelID || recorded.Source != "api" {
		t.Errorf("recorded message identity = %#v", recorded)
	}
	if recorded.LocalCount != 2 || recorded.RemoteCount != 1 || recorded.RemoteFanout || !recorded.OK {
		t.Errorf("recorded message counts = %#v", recorded)
	}
	if recorded.Preview != "hello" {
		t.Errorf("preview = %q", recorded.Preview)
	}
	if len(recorded.LocalSockets) != 2 || recorded.LocalSockets[0] != "s-b" || recorded.LocalSockets[1] != "s-a" {
		t.Errorf("local sockets = %#v", recorded.LocalSockets)
	}
	if recorded.Timestamp.IsZero() {
		t.Error("recorded timestamp is zero")
	}
	if client.Dropped() != 0 {
		t.Errorf("Dropped() = %d", client.Dropped())
	}

	errorText := "err-" + appID
	client.RecordError(RecordedError{
		Timestamp:  time.Now().UTC(),
		Message:    errorText,
		AppID:      appID,
		Channel:    channelID,
		SocketID:   socketID,
		InstanceID: client.GetInstanceID(),
		Error:      "boom",
	})

	var recordedErr RecordedError
	waitUntil(t, 2*time.Second, func() (bool, error) {
		events, listErr := client.ListRecordedErrors(ctx, 200)
		if listErr != nil {
			return false, listErr
		}
		for i := range events {
			if events[i].Message == errorText {
				recordedErr = events[i]
				return true, nil
			}
		}
		return false, nil
	})
	if recordedErr.ID == "" {
		t.Fatal("recorded error id is empty")
	}
	if recordedErr.Error != "boom" || recordedErr.AppID != appID || recordedErr.Channel != channelID || recordedErr.SocketID != socketID {
		t.Errorf("recorded error = %#v", recordedErr)
	}
	if recordedErr.InstanceID != client.GetInstanceID() {
		t.Errorf("error instance = %q", recordedErr.InstanceID)
	}
}

func TestTelemetryDropsGhosts(t *testing.T) {
	client, err := newMiniClient(t)
	if err != nil {
		t.Fatalf("failed to create redis client: %v", err)
	}
	t.Cleanup(func() {
		_ = client.Close()
	})

	ctx := context.Background()
	appID := "ghost-" + uuid.NewString()
	socketID := "sock-" + uuid.NewString()
	channelID := "public-" + uuid.NewString()
	t.Cleanup(func() {
		keys := []string{
			appChannelsKey(appID),
			appConnectionsKey(appID),
			appSocketChannelsKey(appID, socketID),
			appConnectionKey(appID, socketID),
			appSubscriptionsKey(appID, channelID),
			appSubscriptionKey(appID, channelID, socketID),
		}
		for _, key := range keys {
			_ = client.rdb.Del(ctx, key).Err() //nolint:gosec // best-effort cleanup
		}
	})

	if err = client.rdb.SAdd(ctx, appChannelsKey(appID), "missing-channel").Err(); err != nil {
		t.Fatalf("seed ghost channel: %v", err)
	}
	channels, err := client.ListOpenChannels(ctx, appID)
	if err != nil {
		t.Fatalf("list channels: %v", err)
	}
	if channels == nil {
		t.Fatal("channels slice is nil")
	}
	if len(channels) != 0 {
		t.Fatalf("ghost channel listed: %#v", channels)
	}
	member, err := client.rdb.SIsMember(ctx, appChannelsKey(appID), "missing-channel").Result()
	if err != nil {
		t.Fatalf("sismember ghost channel: %v", err)
	}
	if member {
		t.Fatal("ghost channel remains in the index")
	}

	if _, err = client.ListChannelMembers(ctx, appID, "never-subscribed"); !errors.Is(err, ErrChannelNotFound) {
		t.Fatalf("missing channel error = %v", err)
	}

	if err = client.SubscribeToChannel(appID, channelID, socketID, `{"user_id":"u-1"}`); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if err = client.rdb.Del(ctx, appSubscriptionKey(appID, channelID, socketID)).Err(); err != nil {
		t.Fatalf("delete metadata: %v", err)
	}
	if _, err = client.ListChannelMembers(ctx, appID, channelID); !errors.Is(err, ErrChannelNotFound) {
		t.Fatalf("ghost member error = %v", err)
	}
	channels, err = client.ListOpenChannels(ctx, appID)
	if err != nil {
		t.Fatalf("list channels after ghost member: %v", err)
	}
	if _, ok := findOpenChannel(channels, channelID); ok {
		t.Fatal("ghost channel still listed")
	}

	if err = client.RegisterConnection(appID, socketID); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err = client.rdb.Del(ctx, appConnectionKey(appID, socketID)).Err(); err != nil {
		t.Fatalf("delete connection: %v", err)
	}
	connections, err := client.ListOpenConnections(ctx, appID)
	if err != nil {
		t.Fatalf("list connections: %v", err)
	}
	if connections == nil {
		t.Fatal("connections slice is nil")
	}
	if _, ok := findOpenConnection(connections, socketID); ok {
		t.Fatal("ghost connection still listed")
	}
}

func TestTelemetryKeepsChannelUntilLastSubscriber(t *testing.T) {
	client, err := newMiniClient(t)
	if err != nil {
		t.Fatalf("failed to create redis client: %v", err)
	}
	t.Cleanup(func() {
		_ = client.Close()
	})

	ctx := context.Background()
	appID := "subs-" + uuid.NewString()
	first := "sock-" + uuid.NewString()
	second := "sock-" + uuid.NewString()
	channelID := "presence-" + uuid.NewString()
	otherChannel := "private-a-" + uuid.NewString()
	laterChannel := "private-z-" + uuid.NewString()
	t.Cleanup(func() {
		keys := []string{
			appChannelsKey(appID),
			appConnectionsKey(appID),
			appSocketChannelsKey(appID, first),
			appSocketChannelsKey(appID, second),
			appConnectionKey(appID, first),
			appConnectionKey(appID, second),
			appSubscriptionsKey(appID, channelID),
			appSubscriptionsKey(appID, otherChannel),
			appSubscriptionsKey(appID, laterChannel),
			appSubscriptionKey(appID, channelID, first),
			appSubscriptionKey(appID, channelID, second),
			appSubscriptionKey(appID, otherChannel, first),
			appSubscriptionKey(appID, laterChannel, first),
		}
		for _, key := range keys {
			_ = client.rdb.Del(ctx, key).Err() //nolint:gosec // best-effort cleanup
		}
	})

	if err = client.RegisterConnection(appID, first); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err = client.SubscribeToChannel(appID, otherChannel, first, ""); err != nil {
		t.Fatalf("subscribe other: %v", err)
	}
	if err = client.SubscribeToChannel(appID, laterChannel, first, ""); err != nil {
		t.Fatalf("subscribe later: %v", err)
	}
	connections, err := client.ListOpenConnections(ctx, appID)
	if err != nil {
		t.Fatalf("list connections: %v", err)
	}
	conn, ok := findOpenConnection(connections, first)
	if !ok {
		t.Fatal("connection missing")
	}
	if len(conn.Channels) != 2 || conn.Channels[0] != otherChannel || conn.Channels[1] != laterChannel {
		t.Fatalf("channels = %#v, want sorted %s then %s", conn.Channels, otherChannel, laterChannel)
	}

	if err = client.SubscribeToChannel(appID, channelID, first, `{"user_id":"u-1"}`); err != nil {
		t.Fatalf("subscribe first: %v", err)
	}
	if err = client.SubscribeToChannel(appID, channelID, second, `not-json`); err != nil {
		t.Fatalf("subscribe second: %v", err)
	}

	channels, err := client.ListOpenChannels(ctx, appID)
	if err != nil {
		t.Fatalf("list channels: %v", err)
	}
	channel, ok := findOpenChannel(channels, channelID)
	if !ok {
		t.Fatal("presence channel missing")
	}
	if channel.Kind != "presence" || channel.Subscribers != 2 {
		t.Fatalf("channel = %#v", channel)
	}

	members, err := client.ListChannelMembers(ctx, appID, channelID)
	if err != nil {
		t.Fatalf("list members: %v", err)
	}
	if len(members) != 2 {
		t.Fatalf("members = %#v", members)
	}
	sawUser := false
	sawEmpty := false
	for _, member := range members {
		if member.SocketID == first && member.UserID == "u-1" {
			sawUser = true
		}
		if member.SocketID == second && member.UserID == "" {
			sawEmpty = true
		}
	}
	if !sawUser || !sawEmpty {
		t.Fatalf("members = %#v", members)
	}

	if err = client.UnsubscribeFromChannel(appID, channelID, first); err != nil {
		t.Fatalf("unsubscribe first: %v", err)
	}
	channels, err = client.ListOpenChannels(ctx, appID)
	if err != nil {
		t.Fatalf("list channels: %v", err)
	}
	channel, ok = findOpenChannel(channels, channelID)
	if !ok || channel.Subscribers != 1 {
		t.Fatalf("channel after one unsubscribe = %#v, ok %v", channel, ok)
	}

	if err = client.UnsubscribeFromChannel(appID, channelID, second); err != nil {
		t.Fatalf("unsubscribe second: %v", err)
	}
	channels, err = client.ListOpenChannels(ctx, appID)
	if err != nil {
		t.Fatalf("list channels: %v", err)
	}
	if _, ok = findOpenChannel(channels, channelID); ok {
		t.Fatal("channel remains after the last unsubscribe")
	}
}

func assertIndexTTL(ctx context.Context, t *testing.T, client *Client, key string) {
	t.Helper()
	ttl, err := client.rdb.TTL(ctx, key).Result()
	if err != nil {
		t.Fatalf("ttl %s: %v", key, err)
	}
	if ttl <= 0 || ttl > 24*time.Hour {
		t.Fatalf("ttl %s = %s", key, ttl)
	}
}

func findOpenChannel(channels []OpenChannel, id string) (OpenChannel, bool) {
	for i := range channels {
		if channels[i].ID == id {
			return channels[i], true
		}
	}
	return OpenChannel{}, false
}

func findOpenConnection(connections []OpenConnection, socketID string) (OpenConnection, bool) {
	for i := range connections {
		if connections[i].SocketID == socketID {
			return connections[i], true
		}
	}
	return OpenConnection{}, false
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func TestPublishEventStopsAfterUnwatch(t *testing.T) {
	client, err := newMiniClient(t)
	if err != nil {
		t.Fatalf("failed to create redis client: %v", err)
	}
	defer client.Close()

	appID := "pubsub-" + uuid.NewString()
	channelID := "channel-" + uuid.NewString()
	sub := client.ListenEvents()
	defer sub.Close()

	if err := sub.Watch(appID, channelID); err != nil {
		t.Fatalf("watch: %v", err)
	}

	event := EventMessage{Event: "test-event", Channel: channelID, Data: map[string]interface{}{"message": "hello"}}
	if err := client.PublishEvent(appID, channelID, event); err != nil {
		t.Fatalf("publish: %v", err)
	}

	select {
	case msg := <-sub.Messages():
		var received EventMessage
		if err := json.Unmarshal([]byte(msg.Payload), &received); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if received.Event != event.Event {
			t.Fatalf("event = %q, want %q", received.Event, event.Event)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for published event")
	}

	if err := sub.Unwatch(appID, channelID); err != nil {
		t.Fatalf("unwatch: %v", err)
	}
	if err := client.PublishEvent(appID, channelID, event); err != nil {
		t.Fatalf("publish after unwatch: %v", err)
	}

	select {
	case msg := <-sub.Messages():
		t.Fatalf("received event after unwatch: %s", msg.Payload)
	case <-time.After(200 * time.Millisecond):
	}
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() (bool, error)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		ok, err := cond()
		if err != nil {
			lastErr = err
		} else if ok {
			return
		}
		if time.Now().After(deadline) {
			if lastErr != nil {
				t.Fatalf("condition not met before timeout: %v", lastErr)
			}
			t.Fatal("condition not met before timeout")
		}
		time.Sleep(25 * time.Millisecond)
	}
}
