// Copyright 2024. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

// Package redis provides Redis client functionality for the IPE application.
package redis

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	redisv9 "github.com/redis/go-redis/v9"
	"github.com/redis/go-redis/v9/maintnotifications"
	"go.uber.org/zap"
	"ipe/logger"
)

// Client wraps the Redis client with helper methods
// Supports both standalone Redis and Redis Cluster
type Client struct {
	rdb        redisv9.UniversalClient
	instanceID string
	ctx        context.Context
	isCluster  bool

	// stop ends the telemetry goroutine. closeOnce closes it a single time.
	stop          chan struct{}
	closeOnce     sync.Once
	telemetryOnce sync.Once
	msgCh         chan RecordedMessage
	errCh         chan RecordedError
	dropped       atomic.Int64
}

// ConnectionMetadata stores connection information in Redis
type ConnectionMetadata struct {
	InstanceID string    `json:"instance_id"`
	SocketID   string    `json:"socket_id"`
	AppID      string    `json:"app_id"`
	CreatedAt  time.Time `json:"created_at"`
}

// SubscriptionMetadata stores subscription information
type SubscriptionMetadata struct {
	SocketID     string    `json:"socket_id"`
	InstanceID   string    `json:"instance_id"`
	ChannelID    string    `json:"channel_id"`
	ChannelData  string    `json:"channel_data,omitempty"`
	SubscribedAt time.Time `json:"subscribed_at"`
}

// EventMessage represents a message to be published via Redis Pub/Sub
type EventMessage struct {
	Event    string      `json:"event"`
	Channel  string      `json:"channel"`
	Data     interface{} `json:"data"`
	SocketID string      `json:"socket_id,omitempty"`
	IgnoreID string      `json:"ignore_id,omitempty"` // Socket ID to ignore when publishing
}

// NewClient creates a new Redis client with configuration from environment variables
// Supports both standalone Redis and Redis Cluster modes.
//
// Environment variables:
//   - REDIS_HOST: Redis server hostname (default: localhost)
//   - REDIS_PORT: Redis server port (default: 6379)
//   - REDIS_PASSWORD: Redis password (default: empty)
//   - REDIS_DB: Redis database number, ignored in cluster mode (default: 0)
//   - REDIS_CLUSTER_MODE: Set to "true" to enable cluster mode (default: false)
//   - REDIS_ADDRS: Comma-separated list of cluster node addresses (optional, used in cluster mode)
//   - REDIS_TLS_ENABLED: Set to "true" to enable TLS (default: false)
//   - IPE_INSTANCE_ID: Unique instance identifier (default: auto-generated UUID)
func NewClient() (*Client, error) {
	host := getEnv("REDIS_HOST", "localhost")
	port := getEnv("REDIS_PORT", "6379")
	password := getEnv("REDIS_PASSWORD", "")
	dbStr := getEnv("REDIS_DB", "0")
	instanceID := getEnv("IPE_INSTANCE_ID", "")
	clusterMode := strings.ToLower(getEnv("REDIS_CLUSTER_MODE", "false")) == "true"
	addrsStr := getEnv("REDIS_ADDRS", "")
	tlsEnabled := strings.ToLower(getEnv("REDIS_TLS_ENABLED", "false")) == "true"

	db, err := strconv.Atoi(dbStr)
	if err != nil {
		return nil, fmt.Errorf("invalid REDIS_DB value: %w", err)
	}

	if instanceID == "" {
		instanceID = uuid.New().String()
		logger.Info("Generated new instance ID", zap.String("instance_id", instanceID))
	} else {
		logger.Info("Using provided instance ID", zap.String("instance_id", instanceID))
	}

	// Clean host from any protocol prefix
	host = strings.TrimPrefix(host, "redis://")
	host = strings.TrimPrefix(host, "rediss://")

	ctx := context.Background()

	var rdb redisv9.UniversalClient

	if clusterMode {
		// Redis Cluster mode
		var addrs []string
		if addrsStr != "" {
			// Use provided addresses
			addrs = strings.Split(addrsStr, ",")
			for i, addr := range addrs {
				addrs[i] = strings.TrimSpace(addr)
			}
		} else {
			// Use host:port as the cluster config endpoint
			addrs = []string{fmt.Sprintf("%s:%s", host, port)}
		}

		clusterOpts := &redisv9.ClusterOptions{
			Addrs:    addrs,
			Password: password,
			MaintNotificationsConfig: &maintnotifications.Config{
				Mode: maintnotifications.ModeDisabled,
			},
		}

		if tlsEnabled {
			clusterOpts.TLSConfig = &tls.Config{
				MinVersion: tls.VersionTLS12,
			}
		}

		rdb = redisv9.NewClusterClient(clusterOpts)
		logger.Info("Using Redis Cluster mode", zap.Strings("addrs", addrs), zap.Bool("tls", tlsEnabled))
	} else {
		// Standalone Redis mode
		opts := &redisv9.Options{
			Addr:     fmt.Sprintf("%s:%s", host, port),
			Password: password,
			DB:       db,
			MaintNotificationsConfig: &maintnotifications.Config{
				Mode: maintnotifications.ModeDisabled,
			},
		}

		if tlsEnabled {
			opts.TLSConfig = &tls.Config{
				MinVersion: tls.VersionTLS12,
			}
		}

		rdb = redisv9.NewClient(opts)
		logger.Info("Using standalone Redis mode", zap.String("host", host), zap.String("port", port), zap.Int("db", db), zap.Bool("tls", tlsEnabled))
	}

	// Test connection
	_, err = rdb.Ping(ctx).Result()
	if err != nil {
		return nil, fmt.Errorf("failed to connect to Redis: %w", err)
	}

	logger.Info("Connected to Redis successfully")

	return &Client{
		rdb:        rdb,
		instanceID: instanceID,
		ctx:        ctx,
		isCluster:  clusterMode,
		stop:       make(chan struct{}),
	}, nil
}

// GetInstanceID returns the instance ID
func (c *Client) GetInstanceID() string {
	return c.instanceID
}

// IsCluster returns true if the client is connected to a Redis Cluster
func (c *Client) IsCluster() bool {
	return c.isCluster
}

// RegisterConnection registers a connection in Redis
func (c *Client) RegisterConnection(appID, socketID string) error {
	key := appConnectionKey(appID, socketID)
	metadata := ConnectionMetadata{
		InstanceID: c.instanceID,
		SocketID:   socketID,
		AppID:      appID,
		CreatedAt:  time.Now(),
	}

	data, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("failed to marshal connection metadata: %w", err)
	}

	// Set with expiration (24 hours)
	err = c.rdb.Set(c.ctx, key, data, 24*time.Hour).Err()
	if err != nil {
		return fmt.Errorf("failed to register connection: %w", err)
	}

	indexKey := appConnectionsKey(appID)
	if err = c.rdb.SAdd(c.ctx, indexKey, socketID).Err(); err != nil {
		return fmt.Errorf("failed to index connection: %w", err)
	}
	if err = c.rdb.Expire(c.ctx, indexKey, 24*time.Hour).Err(); err != nil {
		return fmt.Errorf("failed to expire connection index: %w", err)
	}

	logger.Debug("Registered connection in Redis", zap.String("app_id", appID), zap.String("socket_id", socketID))
	return nil
}

// UnregisterConnection removes a connection from Redis
func (c *Client) UnregisterConnection(appID, socketID string) error {
	key := appConnectionKey(appID, socketID)
	err := c.rdb.Del(c.ctx, key).Err()
	if err != nil {
		return fmt.Errorf("failed to unregister connection: %w", err)
	}

	if err = c.rdb.SRem(c.ctx, appConnectionsKey(appID), socketID).Err(); err != nil {
		return fmt.Errorf("failed to remove connection index: %w", err)
	}
	if err = c.rdb.Del(c.ctx, appSocketChannelsKey(appID, socketID)).Err(); err != nil {
		return fmt.Errorf("failed to delete socket channels: %w", err)
	}

	logger.Debug("Unregistered connection from Redis", zap.String("app_id", appID), zap.String("socket_id", socketID))
	return nil
}

// GetConnectionInstance returns the instance ID for a connection
func (c *Client) GetConnectionInstance(appID, socketID string) (string, error) {
	key := fmt.Sprintf("ipe:app:%s:connection:%s", appID, socketID)
	data, err := c.rdb.Get(c.ctx, key).Result()
	if err == redisv9.Nil {
		return "", fmt.Errorf("connection not found")
	}
	if err != nil {
		return "", fmt.Errorf("failed to get connection: %w", err)
	}

	var metadata ConnectionMetadata
	if err := json.Unmarshal([]byte(data), &metadata); err != nil {
		return "", fmt.Errorf("failed to unmarshal connection metadata: %w", err)
	}

	return metadata.InstanceID, nil
}

// SubscribeToChannel adds a subscription to a channel in Redis
func (c *Client) SubscribeToChannel(appID, channelID, socketID, channelData string) error {
	// Add socket ID to the set of subscriptions for this channel
	subscriptionsKey := fmt.Sprintf("ipe:app:%s:channel:%s:subscriptions", appID, channelID)
	err := c.rdb.SAdd(c.ctx, subscriptionsKey, socketID).Err()
	if err != nil {
		return fmt.Errorf("failed to add subscription: %w", err)
	}

	// Store subscription metadata
	metadataKey := fmt.Sprintf("ipe:app:%s:channel:%s:subscription:%s", appID, channelID, socketID)
	metadata := SubscriptionMetadata{
		SocketID:     socketID,
		InstanceID:   c.instanceID,
		ChannelID:    channelID,
		ChannelData:  channelData,
		SubscribedAt: time.Now(),
	}

	data, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("failed to marshal subscription metadata: %w", err)
	}

	err = c.rdb.Set(c.ctx, metadataKey, data, 24*time.Hour).Err()
	if err != nil {
		return fmt.Errorf("failed to store subscription metadata: %w", err)
	}

	// Set expiration on the subscriptions set
	c.rdb.Expire(c.ctx, subscriptionsKey, 24*time.Hour)

	channelsKey := appChannelsKey(appID)
	if err = c.rdb.SAdd(c.ctx, channelsKey, channelID).Err(); err != nil {
		return fmt.Errorf("failed to index channel: %w", err)
	}
	if err = c.rdb.Expire(c.ctx, channelsKey, 24*time.Hour).Err(); err != nil {
		return fmt.Errorf("failed to expire channel index: %w", err)
	}

	socketKey := appSocketChannelsKey(appID, socketID)
	if err = c.rdb.SAdd(c.ctx, socketKey, channelID).Err(); err != nil {
		return fmt.Errorf("failed to index socket channel: %w", err)
	}
	if err = c.rdb.Expire(c.ctx, socketKey, 24*time.Hour).Err(); err != nil {
		return fmt.Errorf("failed to expire socket channels: %w", err)
	}

	logger.Debug("Subscribed to channel in Redis", zap.String("app_id", appID), zap.String("channel_id", channelID), zap.String("socket_id", socketID))
	return nil
}

// UnsubscribeFromChannel removes a subscription from a channel in Redis
func (c *Client) UnsubscribeFromChannel(appID, channelID, socketID string) error {
	subscriptionsKey := appSubscriptionsKey(appID, channelID)
	err := c.rdb.SRem(c.ctx, subscriptionsKey, socketID).Err()
	if err != nil {
		return fmt.Errorf("failed to remove subscription: %w", err)
	}

	// Remove subscription metadata
	metadataKey := appSubscriptionKey(appID, channelID, socketID)
	c.rdb.Del(c.ctx, metadataKey)

	socketKey := appSocketChannelsKey(appID, socketID)
	if err = c.rdb.SRem(c.ctx, socketKey, channelID).Err(); err != nil {
		return fmt.Errorf("failed to remove socket channel: %w", err)
	}
	socketCount, err := c.rdb.SCard(c.ctx, socketKey).Result()
	if err != nil {
		return fmt.Errorf("failed to count socket channels: %w", err)
	}
	if socketCount == 0 {
		if err = c.rdb.Del(c.ctx, socketKey).Err(); err != nil {
			return fmt.Errorf("failed to delete socket channels: %w", err)
		}
	}

	subCount, err := c.rdb.SCard(c.ctx, subscriptionsKey).Result()
	if err != nil {
		return fmt.Errorf("failed to count channel subscriptions: %w", err)
	}
	if subCount == 0 {
		if err = c.rdb.SRem(c.ctx, appChannelsKey(appID), channelID).Err(); err != nil {
			return fmt.Errorf("failed to remove channel index: %w", err)
		}
		if err = c.rdb.Del(c.ctx, subscriptionsKey).Err(); err != nil {
			return fmt.Errorf("failed to delete channel subscriptions: %w", err)
		}
	}

	logger.Debug("Unsubscribed from channel in Redis", zap.String("app_id", appID), zap.String("channel_id", channelID), zap.String("socket_id", socketID))
	return nil
}

// GetChannelSubscriptions returns all socket IDs subscribed to a channel
func (c *Client) GetChannelSubscriptions(appID, channelID string) ([]string, error) {
	subscriptionsKey := fmt.Sprintf("ipe:app:%s:channel:%s:subscriptions", appID, channelID)
	socketIDs, err := c.rdb.SMembers(c.ctx, subscriptionsKey).Result()
	if err != nil {
		return nil, fmt.Errorf("failed to get channel subscriptions: %w", err)
	}

	return socketIDs, nil
}

// GetSubscriptionMetadata returns subscription metadata
func (c *Client) GetSubscriptionMetadata(appID, channelID, socketID string) (*SubscriptionMetadata, error) {
	metadataKey := fmt.Sprintf("ipe:app:%s:channel:%s:subscription:%s", appID, channelID, socketID)
	data, err := c.rdb.Get(c.ctx, metadataKey).Result()
	if err == redisv9.Nil {
		return nil, fmt.Errorf("subscription not found")
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get subscription metadata: %w", err)
	}

	var metadata SubscriptionMetadata
	if err := json.Unmarshal([]byte(data), &metadata); err != nil {
		return nil, fmt.Errorf("failed to unmarshal subscription metadata: %w", err)
	}

	return &metadata, nil
}

// EventChannel is the Redis Pub/Sub key used to fan an event out to other instances.
func EventChannel(appID, channelID string) string {
	return fmt.Sprintf("ipe:app:%s:channel:%s:events", appID, channelID)
}

// ParseEventChannel returns the application channel id carried by a Redis Pub/Sub key.
func ParseEventChannel(appID, redisChannel string) (string, bool) {
	prefix := fmt.Sprintf("ipe:app:%s:channel:", appID)
	const suffix = ":events"
	if len(redisChannel) <= len(prefix)+len(suffix) {
		return "", false
	}
	if !strings.HasPrefix(redisChannel, prefix) || !strings.HasSuffix(redisChannel, suffix) {
		return "", false
	}
	return redisChannel[len(prefix) : len(redisChannel)-len(suffix)], true
}

// PublishEvent publishes an event to Redis Pub/Sub for cross-instance distribution
func (c *Client) PublishEvent(appID, channelID string, event EventMessage) error {
	data, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("failed to marshal event: %w", err)
	}

	err = c.rdb.Publish(c.ctx, EventChannel(appID, channelID), data).Err()
	if err != nil {
		return fmt.Errorf("failed to publish event: %w", err)
	}

	logger.Debug("Published event to Redis Pub/Sub", zap.String("app_id", appID), zap.String("channel_id", channelID), zap.String("event", event.Event))
	return nil
}

// EventSubscription is one Redis connection that receives events for many channels.
// A channel is added with Watch and removed with Unwatch, so an idle channel does
// not leave a connection or goroutine behind.
type EventSubscription struct {
	pubsub *redisv9.PubSub
	msgs   chan *redisv9.Message

	mu      sync.Mutex
	waiters map[string]chan struct{}
}

// ListenEvents opens the shared Pub/Sub connection for this process.
func (c *Client) ListenEvents() *EventSubscription {
	pubsub := c.rdb.Subscribe(c.ctx)
	sub := &EventSubscription{
		pubsub:  pubsub,
		msgs:    make(chan *redisv9.Message, 256),
		waiters: make(map[string]chan struct{}),
	}
	go sub.read(pubsub.ChannelWithSubscriptions(redisv9.WithChannelSize(256)))
	return sub
}

// Messages returns the stream of events for every channel passed to Watch.
func (s *EventSubscription) Messages() <-chan *redisv9.Message {
	return s.msgs
}

func (s *EventSubscription) read(incoming <-chan interface{}) {
	defer close(s.msgs)

	for v := range incoming {
		switch msg := v.(type) {
		case *redisv9.Message:
			select {
			case s.msgs <- msg:
			default:
			}
		case *redisv9.Subscription:
			s.notify(msg.Kind, msg.Channel)
		}
	}
}

// notify wakes the Watch or Unwatch waiting on this Redis control reply.
func (s *EventSubscription) notify(kind, channel string) {
	s.mu.Lock()
	done, ok := s.waiters[waiterKey(kind, channel)]
	if ok {
		delete(s.waiters, waiterKey(kind, channel))
	}
	s.mu.Unlock()
	if ok {
		close(done)
	}
}

func waiterKey(kind, channel string) string {
	return kind + "\x00" + channel
}

func (s *EventSubscription) arm(kind, channel string) chan struct{} {
	done := make(chan struct{})
	s.mu.Lock()
	s.waiters[waiterKey(kind, channel)] = done
	s.mu.Unlock()
	return done
}

func (s *EventSubscription) disarm(kind, channel string) {
	s.mu.Lock()
	delete(s.waiters, waiterKey(kind, channel))
	s.mu.Unlock()
}

func waitConfirm(ctx context.Context, done <-chan struct{}) error {
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Watch starts delivering events published to the given channel.
// It returns after Redis confirms the subscription.
func (s *EventSubscription) Watch(appID, channelID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	name := EventChannel(appID, channelID)
	done := s.arm("subscribe", name)
	defer s.disarm("subscribe", name)

	if err := s.pubsub.Subscribe(ctx, name); err != nil {
		return fmt.Errorf("failed to watch channel events: %w", err)
	}
	if err := waitConfirm(ctx, done); err != nil {
		return fmt.Errorf("failed to watch channel events: %w", err)
	}
	logger.Debug("Watching channel events", zap.String("app_id", appID), zap.String("channel_id", channelID))
	return nil
}

// Unwatch stops delivering events for the given channel and drops it from the Redis subscription.
// It returns only after Redis confirms the unsubscribe, so a later publish is not delivered here.
func (s *EventSubscription) Unwatch(appID, channelID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	name := EventChannel(appID, channelID)
	done := s.arm("unsubscribe", name)
	defer s.disarm("unsubscribe", name)

	if err := s.pubsub.Unsubscribe(ctx, name); err != nil {
		return fmt.Errorf("failed to unwatch channel events: %w", err)
	}
	if err := waitConfirm(ctx, done); err != nil {
		return fmt.Errorf("failed to unwatch channel events: %w", err)
	}
	logger.Debug("Unwatched channel events", zap.String("app_id", appID), zap.String("channel_id", channelID))
	return nil
}

// Close closes the shared Pub/Sub connection.
func (s *EventSubscription) Close() error {
	return s.pubsub.Close()
}

// StorePresenceData stores presence channel data in Redis
func (c *Client) StorePresenceData(appID, channelID, socketID, userID, userInfo string) error {
	presenceKey := fmt.Sprintf("ipe:app:%s:channel:%s:presence", appID, channelID)
	err := c.rdb.HSet(c.ctx, presenceKey, socketID, userID).Err()
	if err != nil {
		return fmt.Errorf("failed to store presence data: %w", err)
	}

	// Store user info separately
	userInfoKey := fmt.Sprintf("ipe:app:%s:channel:%s:presence:%s:info", appID, channelID, socketID)
	err = c.rdb.Set(c.ctx, userInfoKey, userInfo, 24*time.Hour).Err()
	if err != nil {
		return fmt.Errorf("failed to store user info: %w", err)
	}

	c.rdb.Expire(c.ctx, presenceKey, 24*time.Hour)
	return nil
}

// RemovePresenceData removes presence data from Redis
func (c *Client) RemovePresenceData(appID, channelID, socketID string) error {
	presenceKey := fmt.Sprintf("ipe:app:%s:channel:%s:presence", appID, channelID)
	c.rdb.HDel(c.ctx, presenceKey, socketID)

	userInfoKey := fmt.Sprintf("ipe:app:%s:channel:%s:presence:%s:info", appID, channelID, socketID)
	c.rdb.Del(c.ctx, userInfoKey)

	return nil
}

// GetPresenceData returns all presence data for a channel
func (c *Client) GetPresenceData(appID, channelID string) (map[string]string, error) {
	presenceKey := fmt.Sprintf("ipe:app:%s:channel:%s:presence", appID, channelID)
	data, err := c.rdb.HGetAll(c.ctx, presenceKey).Result()
	if err != nil {
		return nil, fmt.Errorf("failed to get presence data: %w", err)
	}

	return data, nil
}

// Close stops telemetry writes and closes the Redis client.
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		close(c.stop)
	})
	return c.rdb.Close()
}

// getEnv gets an environment variable with a default value
func getEnv(key, defaultValue string) string {
	value := os.Getenv(key)
	if value == "" {
		return defaultValue
	}
	return value
}
