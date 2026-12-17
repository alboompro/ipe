// Copyright 2024. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package logger_test

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"go.uber.org/zap"
	"ipe/logger"
)

func TestErrorSinkCapturesErrorFields(t *testing.T) {
	if err := logger.Init(); err != nil {
		t.Fatalf("init: %v", err)
	}

	var mu sync.Mutex
	var events []logger.ErrorEvent
	logger.SetErrorSink(func(ev logger.ErrorEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	})
	t.Cleanup(func() {
		logger.SetErrorSink(nil)
	})

	logger.Error("boom",
		zap.String("channel_id", "room"),
		zap.String("socket_id", "s1"),
		zap.String("app_id", "1"),
		zap.Error(errors.New("nope")),
	)
	logger.Info("quiet", zap.String("app_id", "1"))
	logger.Debug("hidden", zap.String("app_id", "1"))

	mu.Lock()
	got := append([]logger.ErrorEvent(nil), events...)
	mu.Unlock()
	if len(got) != 1 {
		t.Fatalf("sink calls = %d, want 1: %#v", len(got), got)
	}
	ev := got[0]
	if ev.Message != "boom" {
		t.Errorf("message = %q", ev.Message)
	}
	if ev.Channel != "room" {
		t.Errorf("channel = %q", ev.Channel)
	}
	if ev.SocketID != "s1" {
		t.Errorf("socket = %q", ev.SocketID)
	}
	if ev.AppID != "1" {
		t.Errorf("app = %q", ev.AppID)
	}
	if !strings.Contains(ev.Error, "nope") {
		t.Errorf("error = %q", ev.Error)
	}
	if ev.Timestamp.IsZero() {
		t.Error("timestamp is zero")
	}

	logger.SetErrorSink(nil)
	logger.Error("after disable")
	mu.Lock()
	left := len(events)
	mu.Unlock()
	if left != 1 {
		t.Fatalf("sink called after disable: %d events", left)
	}
}

func TestErrorSinkCapsMessageAndError(t *testing.T) {
	if err := logger.Init(); err != nil {
		t.Fatalf("init: %v", err)
	}

	var mu sync.Mutex
	var got logger.ErrorEvent
	logger.SetErrorSink(func(ev logger.ErrorEvent) {
		mu.Lock()
		got = ev
		mu.Unlock()
	})
	t.Cleanup(func() {
		logger.SetErrorSink(nil)
	})

	message := strings.Repeat("é", 600)
	errText := strings.Repeat("ñ", 600)
	logger.Error(message, zap.Error(errors.New(errText)), zap.String("channel", "room"))

	mu.Lock()
	defer mu.Unlock()
	if len([]rune(got.Message)) != 500 {
		t.Errorf("message runes = %d", len([]rune(got.Message)))
	}
	if len([]rune(got.Error)) != 500 {
		t.Errorf("error runes = %d", len([]rune(got.Error)))
	}
	if got.Channel != "room" {
		t.Errorf("channel = %q", got.Channel)
	}
	if !strings.HasPrefix(message, got.Message) {
		t.Error("capped message is not a prefix of the original")
	}
}
