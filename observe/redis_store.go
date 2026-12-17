// Copyright 2024. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package observe

import (
	"context"
	"errors"
	"strings"

	"ipe/redis"
)

// NewRedisStore adapts a Redis client to Store.
// A nil client returns an empty instance id, empty slices, a zero drop count,
// and ErrNotFound from ChannelDetail.
func NewRedisStore(client *redis.Client) Store {
	return &redisStore{client: client}
}

type redisStore struct {
	client *redis.Client
}

var _ Store = (*redisStore)(nil)

// InstanceID returns the Redis client's instance id, or an empty string when the client is nil.
func (s *redisStore) InstanceID() string {
	if s == nil || s.client == nil {
		return ""
	}
	return s.client.GetInstanceID()
}

// ListChannels returns the open channels for an application.
func (s *redisStore) ListChannels(ctx context.Context, appID string) ([]ChannelSummary, error) {
	if s == nil || s.client == nil {
		return []ChannelSummary{}, nil
	}
	items, err := s.client.ListOpenChannels(ctx, appID)
	if err != nil {
		return nil, err
	}
	out := make([]ChannelSummary, 0, len(items))
	for _, item := range items {
		out = append(out, ChannelSummary{
			ID:          item.ID,
			Kind:        item.Kind,
			Subscribers: item.Subscribers,
		})
	}
	return out, nil
}

// ChannelDetail returns the sockets subscribed to one channel.
// Kind is derived from the channel id. It returns ErrNotFound when the client
// is nil or the channel is not open.
func (s *redisStore) ChannelDetail(ctx context.Context, appID, channelID string) (ChannelDetail, error) {
	if s == nil || s.client == nil {
		return ChannelDetail{}, ErrNotFound
	}
	members, err := s.client.ListChannelMembers(ctx, appID, channelID)
	if err != nil {
		if errors.Is(err, redis.ErrChannelNotFound) {
			return ChannelDetail{}, ErrNotFound
		}
		return ChannelDetail{}, err
	}
	out := make([]Member, 0, len(members))
	for _, member := range members {
		out = append(out, Member{
			SocketID:     member.SocketID,
			InstanceID:   member.InstanceID,
			UserID:       member.UserID,
			SubscribedAt: member.SubscribedAt,
		})
	}
	return ChannelDetail{
		ID:          channelID,
		Kind:        channelKind(channelID),
		Subscribers: len(out),
		Members:     out,
	}, nil
}

// ListConnections returns the open sockets for an application.
func (s *redisStore) ListConnections(ctx context.Context, appID string) ([]ConnectionInfo, error) {
	if s == nil || s.client == nil {
		return []ConnectionInfo{}, nil
	}
	items, err := s.client.ListOpenConnections(ctx, appID)
	if err != nil {
		return nil, err
	}
	out := make([]ConnectionInfo, 0, len(items))
	for _, item := range items {
		out = append(out, ConnectionInfo{
			SocketID:   item.SocketID,
			InstanceID: item.InstanceID,
			CreatedAt:  item.CreatedAt,
			Channels:   cloneStrings(item.Channels),
		})
	}
	return out, nil
}

// RecentMessages returns recorded messages, optionally filtered by application and channel.
func (s *redisStore) RecentMessages(ctx context.Context, appID, channel string, limit int) ([]Message, error) {
	if s == nil || s.client == nil {
		return []Message{}, nil
	}
	items, err := s.client.ListRecordedMessages(ctx, appID, channel, limit)
	if err != nil {
		return nil, err
	}
	out := make([]Message, 0, len(items))
	for _, item := range items {
		out = append(out, Message{
			ID:           item.ID,
			Timestamp:    item.Timestamp,
			AppID:        item.AppID,
			Channel:      item.Channel,
			Event:        item.Event,
			Source:       item.Source,
			InstanceID:   item.InstanceID,
			LocalSockets: cloneStrings(item.LocalSockets),
			LocalCount:   item.LocalCount,
			RemoteCount:  item.RemoteCount,
			RemoteFanout: item.RemoteFanout,
			OK:           item.OK,
			Error:        item.Error,
			Preview:      item.Preview,
		})
	}
	return out, nil
}

// RecentErrors returns the most recent recorded errors.
func (s *redisStore) RecentErrors(ctx context.Context, limit int) ([]ErrorEvent, error) {
	if s == nil || s.client == nil {
		return []ErrorEvent{}, nil
	}
	items, err := s.client.ListRecordedErrors(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]ErrorEvent, 0, len(items))
	for _, item := range items {
		out = append(out, ErrorEvent{
			ID:         item.ID,
			Timestamp:  item.Timestamp,
			Message:    item.Message,
			AppID:      item.AppID,
			Channel:    item.Channel,
			SocketID:   item.SocketID,
			InstanceID: item.InstanceID,
			Error:      item.Error,
		})
	}
	return out, nil
}

// Dropped returns how many observability events the Redis client discarded.
func (s *redisStore) Dropped() int64 {
	if s == nil || s.client == nil {
		return 0
	}
	return s.client.Dropped()
}

func channelKind(id string) string {
	switch {
	case strings.HasPrefix(id, "presence-"):
		return KindPresence
	case strings.HasPrefix(id, "private-"):
		return KindPrivate
	default:
		return KindPublic
	}
}
