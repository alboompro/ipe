// Copyright 2024. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package redis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"
	redisv9 "github.com/redis/go-redis/v9"
	"ipe/utils"
)

const (
	telemetryMessageStream = "ipe:telemetry:messages"
	telemetryErrorList     = "ipe:telemetry:errors"
	telemetryStreamMaxLen  = 1000
	telemetryErrorKeep     = 200
	telemetryReadBatch     = 1000
	defaultMessageLimit    = 100
	maxMessageLimit        = 500
	defaultErrorLimit      = 50
	maxErrorLimit          = 200
	maxErrorRunes          = 500
	telemetryWriteTimeout  = 2 * time.Second
	telemetryMessageBuffer = 256
	telemetryErrorBuffer   = 64
)

// ErrChannelNotFound is returned when a channel has no live subscribers.
var ErrChannelNotFound = errors.New("channel not found")

// OpenChannel is a channel that currently has subscribers.
type OpenChannel struct {
	ID          string
	Kind        string // "public", "private", or "presence"
	Subscribers int
}

// ChannelMember is one live subscriber of a channel.
type ChannelMember struct {
	SocketID     string
	InstanceID   string
	UserID       string
	SubscribedAt time.Time
}

// OpenConnection is a socket registered on this cluster.
type OpenConnection struct {
	SocketID   string
	InstanceID string
	CreatedAt  time.Time
	Channels   []string // empty slice, never nil; sorted ascending
}

// RecordedMessage is one retained publish attempt.
type RecordedMessage struct {
	ID           string
	Timestamp    time.Time
	AppID        string
	Channel      string
	Event        string
	Source       string
	InstanceID   string
	LocalSockets []string
	LocalCount   int
	RemoteCount  int
	RemoteFanout bool
	OK           bool
	Error        string
	Preview      string
}

// RecordedError is one retained error event.
type RecordedError struct {
	ID         string
	Timestamp  time.Time
	Message    string
	AppID      string
	Channel    string
	SocketID   string
	InstanceID string
	Error      string
}

type recordedErrorPayload struct {
	ID         string    `json:"id"`
	Timestamp  time.Time `json:"timestamp"`
	Message    string    `json:"message"`
	AppID      string    `json:"app_id"`
	Channel    string    `json:"channel"`
	SocketID   string    `json:"socket_id"`
	InstanceID string    `json:"instance_id"`
	Error      string    `json:"error"`
}

func appConnectionKey(appID, socketID string) string {
	return fmt.Sprintf("ipe:app:%s:connection:%s", appID, socketID)
}

func appConnectionsKey(appID string) string {
	return fmt.Sprintf("ipe:app:%s:connections", appID)
}

func appChannelsKey(appID string) string {
	return fmt.Sprintf("ipe:app:%s:channels", appID)
}

func appSocketChannelsKey(appID, socketID string) string {
	return fmt.Sprintf("ipe:app:%s:socket:%s:channels", appID, socketID)
}

func appSubscriptionsKey(appID, channelID string) string {
	return fmt.Sprintf("ipe:app:%s:channel:%s:subscriptions", appID, channelID)
}

func appSubscriptionKey(appID, channelID, socketID string) string {
	return fmt.Sprintf("ipe:app:%s:channel:%s:subscription:%s", appID, channelID, socketID)
}

// ListOpenChannels returns channels that currently have subscribers.
// Ghost index entries are removed. The slice is empty and never nil.
func (c *Client) ListOpenChannels(ctx context.Context, appID string) ([]OpenChannel, error) {
	ids, err := c.rdb.SMembers(ctx, appChannelsKey(appID)).Result()
	if err != nil {
		return nil, fmt.Errorf("failed to list channels: %w", err)
	}

	out := make([]OpenChannel, 0)
	for _, id := range ids {
		count, cardErr := c.rdb.SCard(ctx, appSubscriptionsKey(appID, id)).Result()
		if cardErr != nil {
			return nil, fmt.Errorf("failed to count channel subscriptions: %w", cardErr)
		}
		if count == 0 {
			ignoreRedisErr(c.rdb.SRem(ctx, appChannelsKey(appID), id).Err())
			continue
		}
		out = append(out, OpenChannel{
			ID:          id,
			Kind:        channelKind(id),
			Subscribers: int(count), //nolint:gosec // a channel's subscriber count fits in int
		})
	}
	return out, nil
}

// ListChannelMembers returns live subscribers for a channel.
// A missing channel, an empty subscription set, or a set whose metadata is
// entirely gone yields ErrChannelNotFound. The slice is never nil on success.
func (c *Client) ListChannelMembers(ctx context.Context, appID, channelID string) ([]ChannelMember, error) {
	count, err := c.rdb.SCard(ctx, appSubscriptionsKey(appID, channelID)).Result()
	if err != nil {
		return nil, fmt.Errorf("failed to count channel subscriptions: %w", err)
	}
	if count == 0 {
		c.forgetChannel(ctx, appID, channelID)
		return nil, ErrChannelNotFound
	}

	socketIDs, err := c.rdb.SMembers(ctx, appSubscriptionsKey(appID, channelID)).Result()
	if err != nil {
		return nil, fmt.Errorf("failed to list channel members: %w", err)
	}

	members := make([]ChannelMember, 0)
	for _, socketID := range socketIDs {
		data, getErr := c.rdb.Get(ctx, appSubscriptionKey(appID, channelID, socketID)).Result()
		if errors.Is(getErr, redisv9.Nil) {
			c.removeGhostMember(ctx, appID, channelID, socketID)
			continue
		}
		if getErr != nil {
			return nil, fmt.Errorf("failed to get subscription metadata: %w", getErr)
		}

		var metadata SubscriptionMetadata
		if unmarshalErr := json.Unmarshal([]byte(data), &metadata); unmarshalErr != nil {
			return nil, fmt.Errorf("failed to unmarshal subscription metadata: %w", unmarshalErr)
		}
		members = append(members, ChannelMember{
			SocketID:     socketID,
			InstanceID:   metadata.InstanceID,
			UserID:       userIDFromChannelData(metadata.ChannelData),
			SubscribedAt: metadata.SubscribedAt,
		})
	}
	if len(members) == 0 {
		c.forgetChannel(ctx, appID, channelID)
		return nil, ErrChannelNotFound
	}
	return members, nil
}

// ListOpenConnections returns sockets registered for an application.
// Missing connection keys are dropped from the index. The slice is empty and never nil.
func (c *Client) ListOpenConnections(ctx context.Context, appID string) ([]OpenConnection, error) {
	ids, err := c.rdb.SMembers(ctx, appConnectionsKey(appID)).Result()
	if err != nil {
		return nil, fmt.Errorf("failed to list connections: %w", err)
	}

	out := make([]OpenConnection, 0)
	for _, socketID := range ids {
		data, getErr := c.rdb.Get(ctx, appConnectionKey(appID, socketID)).Result()
		if errors.Is(getErr, redisv9.Nil) {
			ignoreRedisErr(c.rdb.SRem(ctx, appConnectionsKey(appID), socketID).Err())
			continue
		}
		if getErr != nil {
			return nil, fmt.Errorf("failed to get connection: %w", getErr)
		}

		var metadata ConnectionMetadata
		if unmarshalErr := json.Unmarshal([]byte(data), &metadata); unmarshalErr != nil {
			return nil, fmt.Errorf("failed to unmarshal connection metadata: %w", unmarshalErr)
		}

		channels, membersErr := c.rdb.SMembers(ctx, appSocketChannelsKey(appID, socketID)).Result()
		if membersErr != nil {
			return nil, fmt.Errorf("failed to list socket channels: %w", membersErr)
		}
		if channels == nil {
			channels = []string{}
		}
		sort.Strings(channels)
		socket := metadata.SocketID
		if socket == "" {
			socket = socketID
		}
		out = append(out, OpenConnection{
			SocketID:   socket,
			InstanceID: metadata.InstanceID,
			CreatedAt:  metadata.CreatedAt,
			Channels:   channels,
		})
	}
	return out, nil
}

// ListRecordedMessages returns recent publish trail entries, newest first.
// Empty appID or channel disables that filter. limit <= 0 means 100 and the cap is 500.
// The slice is empty and never nil.
func (c *Client) ListRecordedMessages(ctx context.Context, appID, channel string, limit int) ([]RecordedMessage, error) {
	limit = clampLimit(limit, defaultMessageLimit, maxMessageLimit)
	msgs, err := c.rdb.XRevRangeN(ctx, telemetryMessageStream, "+", "-", telemetryReadBatch).Result()
	if errors.Is(err, redisv9.Nil) {
		return []RecordedMessage{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to list recorded messages: %w", err)
	}

	out := make([]RecordedMessage, 0)
	for i := range msgs {
		rec := decodeRecordedMessage(msgs[i])
		if appID != "" && rec.AppID != appID {
			continue
		}
		if channel != "" && rec.Channel != channel {
			continue
		}
		out = append(out, rec)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// ListRecordedErrors returns recent error trail entries, newest first.
// limit <= 0 means 50 and the cap is 200. Bad JSON lines are skipped.
// The slice is empty and never nil.
func (c *Client) ListRecordedErrors(ctx context.Context, limit int) ([]RecordedError, error) {
	limit = clampLimit(limit, defaultErrorLimit, maxErrorLimit)
	lines, err := c.rdb.LRange(ctx, telemetryErrorList, 0, int64(limit-1)).Result()
	if errors.Is(err, redisv9.Nil) {
		return []RecordedError{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to list recorded errors: %w", err)
	}

	out := make([]RecordedError, 0)
	for _, line := range lines {
		var payload recordedErrorPayload
		if unmarshalErr := json.Unmarshal([]byte(line), &payload); unmarshalErr != nil {
			continue
		}
		out = append(out, RecordedError(payload))
	}
	return out, nil
}

// RecordMessage queues a publish trail entry. ID is ignored.
// The send does not block; a full buffer increments Dropped.
func (c *Client) RecordMessage(msg RecordedMessage) {
	c.ensureTelemetry()
	select {
	case <-c.stop:
		return
	default:
	}
	select {
	case c.msgCh <- msg:
	default:
		c.dropped.Add(1)
	}
}

// RecordError queues an error trail entry. An empty ID is filled before enqueue.
// Message and Error are capped at 500 runes. The send does not block.
func (c *Client) RecordError(ev RecordedError) {
	if ev.ID == "" {
		ev.ID = uuid.NewString()
	}
	ev.Message = capRunes(ev.Message, maxErrorRunes)
	ev.Error = capRunes(ev.Error, maxErrorRunes)
	c.ensureTelemetry()
	select {
	case <-c.stop:
		return
	default:
	}
	select {
	case c.errCh <- ev:
	default:
		c.dropped.Add(1)
	}
}

// Dropped returns how many telemetry events were discarded because the buffer was full.
func (c *Client) Dropped() int64 {
	return c.dropped.Load()
}

func (c *Client) ensureTelemetry() {
	c.telemetryOnce.Do(func() {
		c.msgCh = make(chan RecordedMessage, telemetryMessageBuffer)
		c.errCh = make(chan RecordedError, telemetryErrorBuffer)
		go c.runTelemetry()
	})
}

func (c *Client) runTelemetry() {
	for {
		select {
		case <-c.stop:
			return
		case msg := <-c.msgCh:
			c.writeRecordedMessage(&msg)
		case ev := <-c.errCh:
			c.writeRecordedError(&ev)
		}
	}
}

func (c *Client) writeRecordedMessage(msg *RecordedMessage) {
	if c.rdb == nil || msg == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), telemetryWriteTimeout)
	defer cancel()

	if err := c.rdb.XAdd(ctx, &redisv9.XAddArgs{
		Stream: telemetryMessageStream,
		MaxLen: telemetryStreamMaxLen,
		Approx: true,
		Values: []interface{}{
			"ts", msg.Timestamp.UTC().Format(time.RFC3339Nano),
			"app_id", msg.AppID,
			"channel", msg.Channel,
			"event", msg.Event,
			"source", msg.Source,
			"instance_id", msg.InstanceID,
			"local_sockets", socketListJSON(msg.LocalSockets),
			"local_count", msg.LocalCount,
			"remote_count", msg.RemoteCount,
			"remote_fanout", boolWord(msg.RemoteFanout),
			"ok", boolWord(msg.OK),
			"error", msg.Error,
			"preview", msg.Preview,
		},
	}).Err(); err != nil {
		return
	}
}

func (c *Client) writeRecordedError(ev *RecordedError) {
	if c.rdb == nil || ev == nil {
		return
	}
	payload, err := json.Marshal(recordedErrorPayload{
		ID:         ev.ID,
		Timestamp:  ev.Timestamp,
		Message:    ev.Message,
		AppID:      ev.AppID,
		Channel:    ev.Channel,
		SocketID:   ev.SocketID,
		InstanceID: ev.InstanceID,
		Error:      ev.Error,
	})
	if err != nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), telemetryWriteTimeout)
	defer cancel()
	if err = c.rdb.LPush(ctx, telemetryErrorList, payload).Err(); err != nil {
		return
	}
	if err = c.rdb.LTrim(ctx, telemetryErrorList, 0, telemetryErrorKeep-1).Err(); err != nil {
		return
	}
}

func (c *Client) forgetChannel(ctx context.Context, appID, channelID string) {
	ignoreRedisErr(c.rdb.SRem(ctx, appChannelsKey(appID), channelID).Err())
}

func (c *Client) removeGhostMember(ctx context.Context, appID, channelID, socketID string) {
	ignoreRedisErr(c.rdb.SRem(ctx, appSubscriptionsKey(appID, channelID), socketID).Err())
	ignoreRedisErr(c.rdb.SRem(ctx, appSocketChannelsKey(appID, socketID), channelID).Err())
}

func ignoreRedisErr(err error) {
	if err != nil {
		return
	}
}

func channelKind(channelID string) string {
	if utils.IsPresenceChannel(channelID) {
		return "presence"
	}
	if utils.IsPrivateChannel(channelID) {
		return "private"
	}
	return "public"
}

func userIDFromChannelData(channelData string) string {
	if channelData == "" {
		return ""
	}
	var payload struct {
		UserID string `json:"user_id"`
	}
	if err := json.Unmarshal([]byte(channelData), &payload); err != nil {
		return ""
	}
	return payload.UserID
}

func decodeRecordedMessage(msg redisv9.XMessage) RecordedMessage {
	return RecordedMessage{
		ID:           msg.ID,
		Timestamp:    parseStreamTime(streamString(msg.Values, "ts")),
		AppID:        streamString(msg.Values, "app_id"),
		Channel:      streamString(msg.Values, "channel"),
		Event:        streamString(msg.Values, "event"),
		Source:       streamString(msg.Values, "source"),
		InstanceID:   streamString(msg.Values, "instance_id"),
		LocalSockets: parseStringSlice(streamString(msg.Values, "local_sockets")),
		LocalCount:   streamInt(msg.Values, "local_count"),
		RemoteCount:  streamInt(msg.Values, "remote_count"),
		RemoteFanout: parseBoolWord(streamString(msg.Values, "remote_fanout")),
		OK:           parseBoolWord(streamString(msg.Values, "ok")),
		Error:        streamString(msg.Values, "error"),
		Preview:      streamString(msg.Values, "preview"),
	}
}

func streamString(values map[string]interface{}, key string) string {
	if values == nil {
		return ""
	}
	v, ok := values[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case []byte:
		return string(t)
	default:
		return fmt.Sprint(t)
	}
}

func streamInt(values map[string]interface{}, key string) int {
	raw := streamString(values, key)
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0
	}
	return n
}

func parseStreamTime(raw string) time.Time {
	if raw == "" {
		return time.Time{}
	}
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}
	}
	return parsed
}

func parseBoolWord(raw string) bool {
	return raw == "true"
}

func parseStringSlice(raw string) []string {
	if raw == "" || raw == "null" {
		return []string{}
	}
	var items []string
	if err := json.Unmarshal([]byte(raw), &items); err != nil || items == nil {
		return []string{}
	}
	return items
}

func socketListJSON(sockets []string) string {
	if sockets == nil {
		sockets = []string{}
	}
	encoded, err := json.Marshal(sockets)
	if err != nil {
		return "[]"
	}
	return string(encoded)
}

func boolWord(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func capRunes(s string, maxLen int) string {
	if maxLen <= 0 || s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen])
}

func clampLimit(limit, fallback, maxLimit int) int {
	if limit <= 0 {
		return fallback
	}
	if limit > maxLimit {
		return maxLimit
	}
	return limit
}
