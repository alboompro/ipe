// Copyright 2024. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package observe

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const stubHTML = "Painel não incluído neste binário."

func TestOverview(t *testing.T) {
	now := time.Now()
	store := &fakeStore{
		instanceID: "instance-7",
		dropped:    9,
		channels: map[string][]ChannelSummary{
			"app-a": {{ID: "c1"}, {ID: "c2"}},
			"app-b": {{ID: "c3"}},
		},
		connections: map[string][]ConnectionInfo{
			"app-a": {{SocketID: "s1"}},
		},
		messages: []Message{
			{ID: "recent", Timestamp: now.Add(-20 * time.Second)},
			{ID: "old", Timestamp: now.Add(-3 * time.Minute)},
		},
		errors: []ErrorEvent{
			{ID: "recent-err", Timestamp: now.Add(-5 * time.Second)},
			{ID: "old-err", Timestamp: now.Add(-3 * time.Minute)},
		},
	}
	handler := mustHandler(t, store, []App{
		{AppID: "app-a", Name: "Alpha"},
		{AppID: "app-b", Name: "Beta"},
	})
	rec := doRequest(t, handler, http.MethodGet, "/api/overview")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	assertJSONContentType(t, rec)

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("json: %v", err)
	}
	for _, key := range []string{"instance_id", "apps", "messages_last_minute", "errors_last_minute", "dropped"} {
		if _, ok := raw[key]; !ok {
			t.Errorf("missing key %s in %s", key, rec.Body.String())
		}
	}

	var body Overview
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.InstanceID != "instance-7" {
		t.Errorf("instance_id %q", body.InstanceID)
	}
	if body.Dropped != 9 {
		t.Errorf("dropped %d", body.Dropped)
	}
	if body.MessagesLastMinute != 1 {
		t.Errorf("messages_last_minute %d", body.MessagesLastMinute)
	}
	if body.ErrorsLastMinute != 1 {
		t.Errorf("errors_last_minute %d", body.ErrorsLastMinute)
	}
	if len(body.Apps) != 2 {
		t.Fatalf("apps %#v", body.Apps)
	}
	if body.Apps[0].AppID != "app-a" || body.Apps[0].Name != "Alpha" || body.Apps[0].Channels != 2 || body.Apps[0].Connections != 1 {
		t.Errorf("app 0 %#v", body.Apps[0])
	}
	if body.Apps[1].AppID != "app-b" || body.Apps[1].Name != "Beta" || body.Apps[1].Channels != 1 || body.Apps[1].Connections != 0 {
		t.Errorf("app 1 %#v", body.Apps[1])
	}

	var appsRaw []map[string]json.RawMessage
	if err := json.Unmarshal(raw["apps"], &appsRaw); err != nil {
		t.Fatalf("apps: %v", err)
	}
	for _, key := range []string{"app_id", "name", "channels", "connections"} {
		if _, ok := appsRaw[0][key]; !ok {
			t.Errorf("missing app key %s", key)
		}
	}
	if store.messageLimit != MaxMessageLimit {
		t.Errorf("overview message limit %d", store.messageLimit)
	}
	if store.errorLimit != MaxErrorLimit {
		t.Errorf("overview error limit %d", store.errorLimit)
	}
}

func TestOverviewNoApps(t *testing.T) {
	handler := mustHandler(t, &fakeStore{instanceID: "solo"}, nil)
	rec := doRequest(t, handler, http.MethodGet, "/api/overview")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"apps":[]`) {
		t.Fatalf("body %s", rec.Body.String())
	}
}

func TestAppIDRequired(t *testing.T) {
	handler := mustHandler(t, &fakeStore{}, nil)
	paths := []string{
		"/api/channels",
		"/api/channels?app_id=",
		"/api/channels/room",
		"/api/connections",
	}
	for _, path := range paths {
		rec := doRequest(t, handler, http.MethodGet, path)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s status %d body %s", path, rec.Code, rec.Body.String())
		}
		assertJSONContentType(t, rec)
		if got := decodeError(t, rec); got != "app_id is required" {
			t.Fatalf("%s error %q", path, got)
		}
	}
}

func TestChannelsSorted(t *testing.T) {
	store := &fakeStore{
		channels: map[string][]ChannelSummary{
			"1": {
				{ID: "b", Kind: KindPublic, Subscribers: 1},
				{ID: "c", Kind: KindPrivate, Subscribers: 5},
				{ID: "a", Kind: KindPresence, Subscribers: 5},
			},
		},
	}
	handler := mustHandler(t, store, nil)
	rec := doRequest(t, handler, http.MethodGet, "/api/channels?app_id=1")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	var got []ChannelSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("json: %v", err)
	}
	want := []string{"a", "c", "b"}
	if len(got) != len(want) {
		t.Fatalf("got %#v", got)
	}
	for i := range want {
		if got[i].ID != want[i] {
			t.Fatalf("order %#v", got)
		}
	}
}

func TestChannelDetail(t *testing.T) {
	now := time.Now()
	store := &fakeStore{
		details: map[string]ChannelDetail{
			"1/room": {
				ID:          "room",
				Kind:        KindPublic,
				Subscribers: 2,
				Members: []Member{
					{SocketID: "later", SubscribedAt: now},
					{SocketID: "earlier", SubscribedAt: now.Add(-time.Minute)},
				},
			},
		},
	}
	handler := mustHandler(t, store, nil)
	rec := doRequest(t, handler, http.MethodGet, "/api/channels/room?app_id=1")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	var got ChannelDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("json: %v", err)
	}
	if len(got.Members) != 2 || got.Members[0].SocketID != "earlier" || got.Members[1].SocketID != "later" {
		t.Fatalf("members %#v", got.Members)
	}
}

func TestChannelNotFound(t *testing.T) {
	store := &fakeStore{
		detailErr: map[string]error{"1/missing": ErrNotFound},
	}
	handler := mustHandler(t, store, nil)
	rec := doRequest(t, handler, http.MethodGet, "/api/channels/missing?app_id=1")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	assertJSONContentType(t, rec)
	if got := decodeError(t, rec); got != "channel not found" {
		t.Fatalf("error %q", got)
	}
	if strings.Contains(rec.Body.String(), stubHTML) {
		t.Fatalf("404 returned html: %s", rec.Body.String())
	}
}

func TestStoreError(t *testing.T) {
	store := &fakeStore{
		detailErr: map[string]error{"1/room": errors.New("redis down")},
	}
	handler := mustHandler(t, store, nil)
	rec := doRequest(t, handler, http.MethodGet, "/api/channels/room?app_id=1")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status %d", rec.Code)
	}
	if got := decodeError(t, rec); got != "redis down" {
		t.Fatalf("error %q", got)
	}
}

func TestConnectionsSorted(t *testing.T) {
	now := time.Now()
	store := &fakeStore{
		connections: map[string][]ConnectionInfo{
			"1": {
				{SocketID: "old", CreatedAt: now.Add(-time.Hour), Channels: nil},
				{SocketID: "new", CreatedAt: now, Channels: []string{"a"}},
			},
		},
	}
	handler := mustHandler(t, store, nil)
	rec := doRequest(t, handler, http.MethodGet, "/api/connections?app_id=1")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"channels":null`) {
		t.Fatalf("null channels: %s", rec.Body.String())
	}
	var got []ConnectionInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("json: %v", err)
	}
	if len(got) != 2 || got[0].SocketID != "new" || got[1].SocketID != "old" {
		t.Fatalf("order %#v", got)
	}
	if got[1].Channels == nil {
		t.Fatal("channels decoded as null")
	}
}

func TestMessageLimitClamp(t *testing.T) {
	now := time.Now()
	cases := []struct {
		query string
		want  int
	}{
		{query: "", want: DefaultMessageLimit},
		{query: "0", want: DefaultMessageLimit},
		{query: "-3", want: DefaultMessageLimit},
		{query: "10", want: 10},
		{query: "9999", want: MaxMessageLimit},
	}
	for _, tc := range cases {
		store := &fakeStore{
			messages: []Message{{
				ID:           "m1",
				Timestamp:    now,
				LocalSockets: nil,
			}},
		}
		handler := mustHandler(t, store, nil)
		target := "/api/messages"
		if tc.query != "" {
			target += "?limit=" + tc.query
		}
		rec := doRequest(t, handler, http.MethodGet, target)
		if rec.Code != http.StatusOK {
			t.Fatalf("limit %q status %d", tc.query, rec.Code)
		}
		if store.messageLimit != tc.want {
			t.Fatalf("limit %q: got %d want %d", tc.query, store.messageLimit, tc.want)
		}
		if strings.Contains(rec.Body.String(), `"local_sockets":null`) {
			t.Fatalf("null local_sockets: %s", rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"local_sockets":[]`) {
			t.Fatalf("missing empty local_sockets: %s", rec.Body.String())
		}
	}
}

func TestMessagesSorted(t *testing.T) {
	now := time.Now()
	store := &fakeStore{
		messages: []Message{
			{ID: "older", Timestamp: now.Add(-time.Minute), LocalSockets: []string{}},
			{ID: "newer", Timestamp: now, LocalSockets: []string{}},
		},
	}
	handler := mustHandler(t, store, nil)
	rec := doRequest(t, handler, http.MethodGet, "/api/messages")
	var got []Message
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("json: %v", err)
	}
	if len(got) != 2 || got[0].ID != "newer" || got[1].ID != "older" {
		t.Fatalf("order %#v", got)
	}
}

func TestErrorLimitClamp(t *testing.T) {
	cases := []struct {
		query string
		want  int
	}{
		{query: "", want: DefaultErrorLimit},
		{query: "0", want: DefaultErrorLimit},
		{query: "9999", want: MaxErrorLimit},
	}
	for _, tc := range cases {
		store := &fakeStore{}
		handler := mustHandler(t, store, nil)
		target := "/api/errors"
		if tc.query != "" {
			target += "?limit=" + tc.query
		}
		rec := doRequest(t, handler, http.MethodGet, target)
		if rec.Code != http.StatusOK {
			t.Fatalf("limit %q status %d body %s", tc.query, rec.Code, rec.Body.String())
		}
		if store.errorLimit != tc.want {
			t.Fatalf("limit %q: got %d want %d", tc.query, store.errorLimit, tc.want)
		}
		if strings.TrimSpace(rec.Body.String()) != "[]" {
			t.Fatalf("limit %q body %s", tc.query, rec.Body.String())
		}
	}
}

func TestErrorsSorted(t *testing.T) {
	now := time.Now()
	store := &fakeStore{
		errors: []ErrorEvent{
			{ID: "older", Timestamp: now.Add(-time.Minute)},
			{ID: "newer", Timestamp: now},
		},
	}
	handler := mustHandler(t, store, nil)
	rec := doRequest(t, handler, http.MethodGet, "/api/errors")
	var got []ErrorEvent
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("json: %v", err)
	}
	if len(got) != 2 || got[0].ID != "newer" || got[1].ID != "older" {
		t.Fatalf("order %#v", got)
	}
}

func TestStream(t *testing.T) {
	now := time.Now()
	store := &fakeStore{
		messages: []Message{
			{ID: "new", Timestamp: now, LocalSockets: []string{}},
			{ID: "old", Timestamp: now.Add(-time.Minute), LocalSockets: nil},
		},
		errors: []ErrorEvent{{ID: "err1", Timestamp: now}},
	}
	handler := mustHandler(t, store, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := httptest.NewRequest(http.MethodGet, "/api/stream", nil).WithContext(ctx)
	rec := newFlushRecorder()
	done := make(chan struct{})
	go func() {
		handler.ServeHTTP(rec, req)
		close(done)
	}()

	select {
	case <-rec.flushed:
	case <-done:
		t.Fatal("handler returned before flush")
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for flush")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not return after cancel")
	}

	body := rec.recorder.Body.String()
	if !strings.Contains(body, "event: message\n") {
		t.Fatalf("body %s", body)
	}
	if !rec.recorder.Flushed {
		t.Fatal("expected flush")
	}
	oldAt := strings.Index(body, `"id":"old"`)
	newAt := strings.Index(body, `"id":"new"`)
	if oldAt < 0 || newAt < 0 || oldAt > newAt {
		t.Fatalf("want oldest message first: %s", body)
	}
	if !strings.Contains(body, "event: error\n") {
		t.Fatalf("missing error event: %s", body)
	}
	if rec.recorder.Header().Get("Content-Type") != "text/event-stream" {
		t.Errorf("content-type %q", rec.recorder.Header().Get("Content-Type"))
	}
	if rec.recorder.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("cache-control %q", rec.recorder.Header().Get("Cache-Control"))
	}
	if rec.recorder.Header().Get("Connection") != "keep-alive" {
		t.Errorf("connection %q", rec.recorder.Header().Get("Connection"))
	}
	if store.messageLimit != streamMessageBatch || store.errorLimit != streamErrorBatch {
		t.Fatalf("stream limits messages=%d errors=%d", store.messageLimit, store.errorLimit)
	}
}

func TestSPA(t *testing.T) {
	handler := mustHandler(t, &fakeStore{}, nil)
	for _, path := range []string{"/", "/painel/ao-vivo"} {
		rec := doRequest(t, handler, http.MethodGet, path)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status %d", path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), stubHTML) {
			t.Fatalf("%s body %s", path, rec.Body.String())
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
			t.Fatalf("%s content-type %q", path, rec.Header().Get("Content-Type"))
		}
	}
}

func TestAPIUnknownNotHTML(t *testing.T) {
	handler := mustHandler(t, &fakeStore{}, nil)
	rec := doRequest(t, handler, http.MethodGet, "/api/does-not-exist")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), stubHTML) {
		t.Fatalf("api miss returned html: %s", rec.Body.String())
	}
	assertJSONContentType(t, rec)
	if got := decodeError(t, rec); got != "not found" {
		t.Fatalf("error %q", got)
	}
}

func TestEnabled(t *testing.T) {
	t.Run("default", func(t *testing.T) {
		t.Setenv("OBSERVE_ENABLED", "")
		t.Setenv("OBSERVE_ADDR", "")
		on, addr := Enabled()
		if !on || addr != ":9090" {
			t.Fatalf("got %v %s", on, addr)
		}
	})
	for _, value := range []string{"false", "FALSE", " 0 ", "no", "No"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("OBSERVE_ENABLED", value)
			on, _ := Enabled()
			if on {
				t.Fatalf("%q should disable", value)
			}
		})
	}
	t.Run("custom addr", func(t *testing.T) {
		t.Setenv("OBSERVE_ENABLED", "true")
		t.Setenv("OBSERVE_ADDR", ":1234")
		on, addr := Enabled()
		if !on || addr != ":1234" {
			t.Fatalf("got %v %s", on, addr)
		}
	})
}

func TestChannelKind(t *testing.T) {
	cases := map[string]string{
		"presence-room": KindPresence,
		"private-room":  KindPrivate,
		"room":          KindPublic,
		"Presence-room": KindPublic,
	}
	for id, want := range cases {
		if got := channelKind(id); got != want {
			t.Errorf("%s: got %s want %s", id, got, want)
		}
	}
}

func TestNilRedisClient(t *testing.T) {
	store := NewRedisStore(nil)
	if store.InstanceID() != "" {
		t.Fatalf("instance %q", store.InstanceID())
	}
	if store.Dropped() != 0 {
		t.Fatalf("dropped %d", store.Dropped())
	}
	ctx := context.Background()
	channels, err := store.ListChannels(ctx, "1")
	if err != nil || channels == nil || len(channels) != 0 {
		t.Fatalf("channels %#v %v", channels, err)
	}
	if _, err := store.ChannelDetail(ctx, "1", "room"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("detail err %v", err)
	}
	connections, err := store.ListConnections(ctx, "1")
	if err != nil || connections == nil || len(connections) != 0 {
		t.Fatalf("connections %#v %v", connections, err)
	}
	messages, err := store.RecentMessages(ctx, "", "", 10)
	if err != nil || messages == nil || len(messages) != 0 {
		t.Fatalf("messages %#v %v", messages, err)
	}
	errorEvents, err := store.RecentErrors(ctx, 10)
	if err != nil || errorEvents == nil || len(errorEvents) != 0 {
		t.Fatalf("errors %#v %v", errorEvents, err)
	}
}

type fakeStore struct {
	mu           sync.Mutex
	instanceID   string
	dropped      int64
	channels     map[string][]ChannelSummary
	connections  map[string][]ConnectionInfo
	details      map[string]ChannelDetail
	detailErr    map[string]error
	messages     []Message
	errors       []ErrorEvent
	messageLimit int
	errorLimit   int
}

func (f *fakeStore) InstanceID() string { return f.instanceID }

func (f *fakeStore) Dropped() int64 { return f.dropped }

func (f *fakeStore) ListChannels(_ context.Context, appID string) ([]ChannelSummary, error) {
	if f.channels == nil {
		return []ChannelSummary{}, nil
	}
	items := f.channels[appID]
	if items == nil {
		return []ChannelSummary{}, nil
	}
	return items, nil
}

func (f *fakeStore) ChannelDetail(_ context.Context, appID, channelID string) (ChannelDetail, error) {
	key := appID + "/" + channelID
	if f.detailErr != nil {
		if err, ok := f.detailErr[key]; ok {
			return ChannelDetail{}, err
		}
	}
	if f.details != nil {
		if detail, ok := f.details[key]; ok {
			return detail, nil
		}
	}
	return ChannelDetail{}, ErrNotFound
}

func (f *fakeStore) ListConnections(_ context.Context, appID string) ([]ConnectionInfo, error) {
	if f.connections == nil {
		return []ConnectionInfo{}, nil
	}
	items := f.connections[appID]
	if items == nil {
		return []ConnectionInfo{}, nil
	}
	return items, nil
}

func (f *fakeStore) RecentMessages(_ context.Context, appID, channel string, limit int) ([]Message, error) {
	f.mu.Lock()
	f.messageLimit = limit
	f.mu.Unlock()
	out := make([]Message, 0)
	for _, message := range f.messages {
		if appID != "" && message.AppID != appID {
			continue
		}
		if channel != "" && message.Channel != channel {
			continue
		}
		out = append(out, message)
	}
	return out, nil
}

func (f *fakeStore) RecentErrors(_ context.Context, limit int) ([]ErrorEvent, error) {
	f.mu.Lock()
	f.errorLimit = limit
	f.mu.Unlock()
	if f.errors == nil {
		return []ErrorEvent{}, nil
	}
	out := make([]ErrorEvent, len(f.errors))
	copy(out, f.errors)
	return out, nil
}

type flushRecorder struct {
	recorder *httptest.ResponseRecorder
	once     sync.Once
	flushed  chan struct{}
}

func newFlushRecorder() *flushRecorder {
	return &flushRecorder{
		recorder: httptest.NewRecorder(),
		flushed:  make(chan struct{}),
	}
}

func (f *flushRecorder) Header() http.Header {
	return f.recorder.Header()
}

func (f *flushRecorder) Write(body []byte) (int, error) {
	return f.recorder.Write(body)
}

func (f *flushRecorder) WriteHeader(status int) {
	f.recorder.WriteHeader(status)
}

func (f *flushRecorder) Flush() {
	f.recorder.Flush()
	f.once.Do(func() { close(f.flushed) })
}

func mustHandler(t *testing.T, store Store, apps []App) http.Handler {
	t.Helper()
	handler, err := newHandler(store, apps)
	if err != nil {
		t.Fatalf("newHandler: %v", err)
	}
	return handler
}

func doRequest(t *testing.T, handler http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func assertJSONContentType(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("content-type %q", got)
	}
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("json: %v body %s", err, rec.Body.String())
	}
	return body.Error
}

var _ Store = (*fakeStore)(nil)
