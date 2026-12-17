// Copyright 2024. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

// Package observe serves the internal observability panel and its JSON API.
package observe

import (
	"context"
	"errors"
	"time"
)

const (
	// KindPublic is a channel that is neither private nor presence.
	KindPublic = "public"
	// KindPrivate is a channel whose name starts with "private-".
	KindPrivate = "private"
	// KindPresence is a channel whose name starts with "presence-".
	KindPresence = "presence"

	// SourceAPI is a message published through the REST API.
	SourceAPI = "api"
	// SourceClient is a message whose event name starts with "client-".
	SourceClient = "client"

	// PreviewMaxRunes is the maximum event-body preview stored per message.
	PreviewMaxRunes = 180
	// LocalSocketsMax is how many local socket ids are kept on a message.
	LocalSocketsMax = 50
	// DefaultMessageLimit is the message page size when the client omits limit.
	DefaultMessageLimit = 100
	// MaxMessageLimit is the largest message page the API returns.
	MaxMessageLimit = 500
	// DefaultErrorLimit is the error page size when the client omits limit.
	DefaultErrorLimit = 50
	// MaxErrorLimit is the largest error page the API returns.
	MaxErrorLimit = 200
)

// ErrNotFound is returned when a channel is not in the open-channel index.
var ErrNotFound = errors.New("not found")

// App is one configured Pusher application, without secrets.
type App struct {
	AppID string `json:"app_id"`
	Name  string `json:"name"`
}

// Overview is the cluster snapshot for the panel home.
type Overview struct {
	InstanceID         string      `json:"instance_id"`
	Apps               []AppStat   `json:"apps"`
	MessagesLastMinute int         `json:"messages_last_minute"`
	ErrorsLastMinute   int         `json:"errors_last_minute"`
	Dropped            int64       `json:"dropped"`
}

// AppStat counts open channels and connections for one application.
type AppStat struct {
	AppID       string `json:"app_id"`
	Name        string `json:"name"`
	Channels    int    `json:"channels"`
	Connections int    `json:"connections"`
}

// ChannelSummary is one open channel and how many sockets are subscribed.
type ChannelSummary struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Subscribers int    `json:"subscribers"`
}

// Member is one socket subscribed to a channel.
type Member struct {
	SocketID     string    `json:"socket_id"`
	InstanceID   string    `json:"instance_id"`
	UserID       string    `json:"user_id,omitempty"`
	SubscribedAt time.Time `json:"subscribed_at"`
}

// ChannelDetail is a channel plus the sockets currently subscribed to it.
type ChannelDetail struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	Subscribers int      `json:"subscribers"`
	Members     []Member `json:"members"`
}

// ConnectionInfo is one live socket and the channels it has joined.
type ConnectionInfo struct {
	SocketID   string    `json:"socket_id"`
	InstanceID string    `json:"instance_id"`
	CreatedAt  time.Time `json:"created_at"`
	Channels   []string  `json:"channels"`
}

// Message is one published event and where it was delivered.
//
// LocalSockets is capped at LocalSocketsMax. LocalCount is the full local
// delivery count. RemoteCount is subscribers that are not on the publishing
// pod. RemoteFanout is true only when the Redis publish succeeded.
type Message struct {
	ID           string    `json:"id"`
	Timestamp    time.Time `json:"timestamp"`
	AppID        string    `json:"app_id"`
	Channel      string    `json:"channel"`
	Event        string    `json:"event"`
	Source       string    `json:"source"`
	InstanceID   string    `json:"instance_id"`
	LocalSockets []string  `json:"local_sockets"`
	LocalCount   int       `json:"local_count"`
	RemoteCount  int       `json:"remote_count"`
	RemoteFanout bool      `json:"remote_fanout"`
	OK           bool      `json:"ok"`
	Error        string    `json:"error,omitempty"`
	Preview      string    `json:"preview,omitempty"`
}

// ErrorEvent is one error-level log line captured for the panel.
type ErrorEvent struct {
	ID         string    `json:"id"`
	Timestamp  time.Time `json:"timestamp"`
	Message    string    `json:"message"`
	AppID      string    `json:"app_id,omitempty"`
	Channel    string    `json:"channel,omitempty"`
	SocketID   string    `json:"socket_id,omitempty"`
	InstanceID string    `json:"instance_id,omitempty"`
	Error      string    `json:"error,omitempty"`
}

// Store reads cluster state and the recent message and error trails.
// Slice results are empty slices, never nil.
// ChannelDetail returns ErrNotFound when the channel is not open.
type Store interface {
	InstanceID() string
	ListChannels(ctx context.Context, appID string) ([]ChannelSummary, error)
	ChannelDetail(ctx context.Context, appID, channelID string) (ChannelDetail, error)
	ListConnections(ctx context.Context, appID string) ([]ConnectionInfo, error)
	RecentMessages(ctx context.Context, appID, channel string, limit int) ([]Message, error)
	RecentErrors(ctx context.Context, limit int) ([]ErrorEvent, error)
	Dropped() int64
}
