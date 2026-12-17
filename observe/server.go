// Copyright 2024. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package observe

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	defaultAddr = ":9090"

	// streamMessageBatch is how many recent messages an SSE client receives.
	streamMessageBatch = 50
	// streamErrorBatch is how many recent errors an SSE client receives.
	streamErrorBatch = 20

	streamInterval = time.Second
)

//go:embed all:dist
var distFS embed.FS

// ListenAndServe runs the observability HTTP API and embedded SPA on addr.
// ReadTimeout and WriteTimeout are unset so server-sent event streams can stay open.
// ReadHeaderTimeout and IdleTimeout match the main server.
func ListenAndServe(addr string, store Store, apps []App) error {
	handler, err := newHandler(store, apps)
	if err != nil {
		return err
	}
	// ReadTimeout and WriteTimeout stay unset so SSE streams are not killed.
	// ReadHeaderTimeout and IdleTimeout match the main server.
	server := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	return server.ListenAndServe()
}

// Enabled reports whether the observability server should start and which address it binds.
// OBSERVE_ENABLED disables the server when its trimmed lower-case value is "false", "0", or "no".
// Any other value, including empty, leaves the server enabled.
// OBSERVE_ADDR overrides the listen address and defaults to ":9090".
func Enabled() (bool, string) {
	addr := strings.TrimSpace(os.Getenv("OBSERVE_ADDR"))
	if addr == "" {
		addr = defaultAddr
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("OBSERVE_ENABLED"))) {
	case "false", "0", "no":
		return false, addr
	default:
		return true, addr
	}
}

type obsHandler struct {
	store Store
	apps  []App
	files fs.FS
}

func newHandler(store Store, apps []App) (http.Handler, error) {
	files, err := fs.Sub(distFS, "dist")
	if err != nil {
		return nil, fmt.Errorf("embed dist: %w", err)
	}
	h := &obsHandler{store: store, apps: apps, files: files}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/overview", h.serveOverview)
	mux.HandleFunc("GET /api/channels", h.serveChannels)
	mux.HandleFunc("GET /api/channels/{channel}", h.serveChannel)
	mux.HandleFunc("GET /api/connections", h.serveConnections)
	mux.HandleFunc("GET /api/messages", h.serveMessages)
	mux.HandleFunc("GET /api/errors", h.serveErrors)
	mux.HandleFunc("GET /api/stream", h.serveStream)
	mux.HandleFunc("GET /api", serveNotFound)
	mux.HandleFunc("GET /api/", serveNotFound)
	mux.HandleFunc("GET /", h.serveSPA)
	return mux, nil
}

func (h *obsHandler) serveOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	stats := make([]AppStat, 0, len(h.apps))
	for _, app := range h.apps {
		channels, err := h.store.ListChannels(ctx, app.AppID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		connections, err := h.store.ListConnections(ctx, app.AppID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		stats = append(stats, AppStat{
			AppID:       app.AppID,
			Name:        app.Name,
			Channels:    len(channels),
			Connections: len(connections),
		})
	}

	messages, err := h.store.RecentMessages(ctx, "", "", MaxMessageLimit)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	errorEvents, err := h.store.RecentErrors(ctx, MaxErrorLimit)
	if err != nil {
		writeStoreError(w, err)
		return
	}

	cutoff := time.Now().Add(-time.Minute)
	writeJSON(w, http.StatusOK, Overview{
		InstanceID:         h.store.InstanceID(),
		Apps:               stats,
		MessagesLastMinute: countMessagesSince(messages, cutoff),
		ErrorsLastMinute:   countErrorsSince(errorEvents, cutoff),
		Dropped:            h.store.Dropped(),
	})
}

func (h *obsHandler) serveChannels(w http.ResponseWriter, r *http.Request) {
	appID, ok := requiredAppID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "app_id is required")
		return
	}
	channels, err := h.store.ListChannels(r.Context(), appID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, orderedChannels(channels))
}

func (h *obsHandler) serveChannel(w http.ResponseWriter, r *http.Request) {
	appID, ok := requiredAppID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "app_id is required")
		return
	}
	detail, err := h.store.ChannelDetail(r.Context(), appID, r.PathValue("channel"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	detail.Members = orderedMembers(detail.Members)
	writeJSON(w, http.StatusOK, detail)
}

func (h *obsHandler) serveConnections(w http.ResponseWriter, r *http.Request) {
	appID, ok := requiredAppID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "app_id is required")
		return
	}
	connections, err := h.store.ListConnections(r.Context(), appID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, orderedConnections(connections))
}

func (h *obsHandler) serveMessages(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit := clampLimit(query.Get("limit"), DefaultMessageLimit, MaxMessageLimit)
	messages, err := h.store.RecentMessages(r.Context(), query.Get("app_id"), query.Get("channel"), limit)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pageMessages(messages, limit))
}

func (h *obsHandler) serveErrors(w http.ResponseWriter, r *http.Request) {
	limit := clampLimit(r.URL.Query().Get("limit"), DefaultErrorLimit, MaxErrorLimit)
	errorEvents, err := h.store.RecentErrors(r.Context(), limit)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pageErrors(errorEvents, limit))
}

type streamSession struct {
	w           http.ResponseWriter
	flusher     http.Flusher
	seenMsgs    map[string]struct{}
	seenErrs    map[string]struct{}
	headersSent bool
}

func (h *obsHandler) serveStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	ctx := r.Context()
	session := &streamSession{
		w:        w,
		flusher:  flusher,
		seenMsgs: make(map[string]struct{}),
		seenErrs: make(map[string]struct{}),
	}
	wrote, err := h.sendStream(ctx, session)
	if err != nil {
		if !wrote && ctx.Err() == nil {
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	ticker := time.NewTicker(streamInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if ctx.Err() != nil {
				return
			}
			if _, err := h.sendStream(ctx, session); err != nil {
				return
			}
		}
	}
}

func (h *obsHandler) sendStream(ctx context.Context, session *streamSession) (bool, error) {
	messages, err := h.store.RecentMessages(ctx, "", "", streamMessageBatch)
	if err != nil {
		return false, err
	}
	errorEvents, err := h.store.RecentErrors(ctx, streamErrorBatch)
	if err != nil {
		return false, err
	}
	if !session.headersSent {
		session.w.Header().Set("Content-Type", "text/event-stream")
		session.w.Header().Set("Cache-Control", "no-cache")
		session.w.Header().Set("Connection", "keep-alive")
		session.headersSent = true
	}

	wroteMessages, err := writeUnseenMessages(session, latestMessagesOldestFirst(messages, streamMessageBatch))
	if err != nil {
		return wroteMessages > 0, err
	}
	wroteErrors, err := writeUnseenErrors(session, latestErrorsOldestFirst(errorEvents, streamErrorBatch))
	wrote := wroteMessages > 0 || wroteErrors > 0
	if err != nil {
		return wrote, err
	}
	if !wrote {
		session.flusher.Flush()
	}
	return wrote, nil
}

func writeUnseenMessages(session *streamSession, messages []Message) (int, error) {
	n := 0
	for i := range messages {
		if _, ok := session.seenMsgs[messages[i].ID]; ok {
			continue
		}
		if err := writeSSE(session.w, session.flusher, "message", messages[i]); err != nil {
			return n, err
		}
		session.seenMsgs[messages[i].ID] = struct{}{}
		n++
	}
	return n, nil
}

func writeUnseenErrors(session *streamSession, errorEvents []ErrorEvent) (int, error) {
	n := 0
	for i := range errorEvents {
		if _, ok := session.seenErrs[errorEvents[i].ID]; ok {
			continue
		}
		if err := writeSSE(session.w, session.flusher, "error", errorEvents[i]); err != nil {
			return n, err
		}
		session.seenErrs[errorEvents[i].ID] = struct{}{}
		n++
	}
	return n, nil
}

func writeSSE(w http.ResponseWriter, flusher http.Flusher, event string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, body); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

func (h *obsHandler) serveSPA(w http.ResponseWriter, r *http.Request) {
	cleaned := path.Clean("/" + r.URL.Path)
	if cleaned == "/api" || strings.HasPrefix(cleaned, "/api/") {
		serveNotFound(w, r)
		return
	}
	name := strings.TrimPrefix(cleaned, "/")
	if name == "" {
		name = "index.html"
	}
	if serveEmbedded(h.files, w, r, name) {
		return
	}
	if name != "index.html" && serveEmbedded(h.files, w, r, "index.html") {
		return
	}
	http.NotFound(w, r)
}

func serveEmbedded(files fs.FS, w http.ResponseWriter, r *http.Request, name string) bool {
	file, err := files.Open(name)
	if err != nil {
		return false
	}
	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil || info.IsDir() {
		return false
	}
	seeker, ok := file.(io.ReadSeeker)
	if !ok {
		return false
	}
	http.ServeContent(w, r, name, info.ModTime(), seeker)
	return true
}

func serveNotFound(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotFound, "not found")
}

func requiredAppID(r *http.Request) (string, bool) {
	appID := r.URL.Query().Get("app_id")
	if appID == "" {
		return "", false
	}
	return appID, true
}

func clampLimit(raw string, fallback, upper int) int {
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return fallback
	}
	if n > upper {
		return upper
	}
	return n
}

type errorResponse struct {
	Error string `json:"error"`
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}

func writeStoreError(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, "channel not found")
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		return
	}
}

func countMessagesSince(messages []Message, cutoff time.Time) int {
	n := 0
	for i := range messages {
		if !messages[i].Timestamp.Before(cutoff) {
			n++
		}
	}
	return n
}

func countErrorsSince(errorEvents []ErrorEvent, cutoff time.Time) int {
	n := 0
	for i := range errorEvents {
		if !errorEvents[i].Timestamp.Before(cutoff) {
			n++
		}
	}
	return n
}

func orderedChannels(in []ChannelSummary) []ChannelSummary {
	out := make([]ChannelSummary, len(in))
	copy(out, in)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Subscribers != out[j].Subscribers {
			return out[i].Subscribers > out[j].Subscribers
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func orderedMembers(in []Member) []Member {
	out := make([]Member, len(in))
	copy(out, in)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].SubscribedAt.Before(out[j].SubscribedAt)
	})
	return out
}

func orderedConnections(in []ConnectionInfo) []ConnectionInfo {
	out := make([]ConnectionInfo, len(in))
	copy(out, in)
	for i := range out {
		out[i].Channels = cloneStrings(out[i].Channels)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out
}

func pageMessages(in []Message, limit int) []Message {
	out := orderedMessages(in, true)
	return trimMessages(out, limit)
}

func latestMessagesOldestFirst(in []Message, limit int) []Message {
	out := orderedMessages(in, true)
	out = trimMessages(out, limit)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Timestamp.Before(out[j].Timestamp)
	})
	return out
}

func orderedMessages(in []Message, newestFirst bool) []Message {
	out := make([]Message, len(in))
	copy(out, in)
	for i := range out {
		out[i].LocalSockets = cloneStrings(out[i].LocalSockets)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if newestFirst {
			return out[i].Timestamp.After(out[j].Timestamp)
		}
		return out[i].Timestamp.Before(out[j].Timestamp)
	})
	return out
}

func trimMessages(in []Message, limit int) []Message {
	if limit >= 0 && len(in) > limit {
		return in[:limit]
	}
	return in
}

func pageErrors(in []ErrorEvent, limit int) []ErrorEvent {
	out := orderedErrors(in, true)
	if limit >= 0 && len(out) > limit {
		return out[:limit]
	}
	return out
}

func latestErrorsOldestFirst(in []ErrorEvent, limit int) []ErrorEvent {
	out := orderedErrors(in, true)
	if limit >= 0 && len(out) > limit {
		out = out[:limit]
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Timestamp.Before(out[j].Timestamp)
	})
	return out
}

func orderedErrors(in []ErrorEvent, newestFirst bool) []ErrorEvent {
	out := make([]ErrorEvent, len(in))
	copy(out, in)
	sort.SliceStable(out, func(i, j int) bool {
		if newestFirst {
			return out[i].Timestamp.After(out[j].Timestamp)
		}
		return out[i].Timestamp.Before(out[j].Timestamp)
	})
	return out
}

func cloneStrings(in []string) []string {
	out := make([]string, len(in))
	copy(out, in)
	return out
}
