// Copyright 2024. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

// Package logger provides structured logging functionality for the IPE application.
package logger

import (
	"sync/atomic"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

const maxLoggedRunes = 500

var globalLogger *zap.Logger

// errorSinkValue holds *errorSinkHolder. A nil interface must not be stored.
var errorSinkValue atomic.Value

type errorSinkHolder struct {
	sink ErrorSink
}

// ErrorEvent is a captured error log without the stack trace.
type ErrorEvent struct {
	Timestamp time.Time
	Message   string
	AppID     string
	Channel   string
	SocketID  string
	Error     string
}

// ErrorSink receives error logs captured by the process logger.
type ErrorSink func(ErrorEvent)

// SetErrorSink registers a callback for Error-level log events.
// A nil sink disables capture.
func SetErrorSink(sink ErrorSink) {
	errorSinkValue.Store(&errorSinkHolder{sink: sink})
}

// Init initializes the global logger
func Init() error {
	config := zap.NewProductionConfig()
	config.EncoderConfig.TimeKey = "timestamp"
	config.EncoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder
	config.EncoderConfig.LevelKey = "level"
	config.EncoderConfig.MessageKey = "message"
	config.EncoderConfig.CallerKey = "caller"
	config.EncoderConfig.EncodeCaller = zapcore.ShortCallerEncoder

	logger, err := config.Build(zap.WrapCore(func(core zapcore.Core) zapcore.Core {
		return zapcore.NewTee(core, errorSinkCore{})
	}))
	if err != nil {
		return err
	}

	globalLogger = logger
	return nil
}

// GetLogger returns the global logger instance
func GetLogger() *zap.Logger {
	if globalLogger == nil {
		// Fallback to development logger if not initialized
		devLogger, _ := zap.NewDevelopment()
		return devLogger
	}
	return globalLogger
}

// LogChannelEvent logs an event with channel, payload, message, and success fields
func LogChannelEvent(channel, payload, message string, success bool) {
	fields := []zap.Field{
		zap.String("channel", channel),
		zap.String("payload", payload),
		zap.String("message", message),
		zap.Bool("success", success),
	}

	if success {
		GetLogger().Info(message, fields...)
	} else {
		GetLogger().Error(message, fields...)
	}
}

// Info logs an info message with optional fields
func Info(msg string, fields ...zap.Field) {
	GetLogger().Info(msg, fields...)
}

// Error logs an error message with optional fields
func Error(msg string, fields ...zap.Field) {
	GetLogger().Error(msg, fields...)
}

// ErrorWithErr logs an error message with an error and optional fields
func ErrorWithErr(msg string, err error, fields ...zap.Field) {
	allFields := make([]zap.Field, 0, len(fields)+1)
	allFields = append(allFields, fields...)
	allFields = append(allFields, zap.Error(err))
	GetLogger().Error(msg, allFields...)
}

// Debug logs a debug message with optional fields
func Debug(msg string, fields ...zap.Field) {
	GetLogger().Debug(msg, fields...)
}

// Warn logs a warning message with optional fields
func Warn(msg string, fields ...zap.Field) {
	GetLogger().Warn(msg, fields...)
}

// Fatal logs a fatal message and exits
func Fatal(msg string, fields ...zap.Field) {
	GetLogger().Fatal(msg, fields...)
}

// errorSinkCore tees Error and above into the sink registered with SetErrorSink.
// With does not accumulate fields; those stay on the production core.
type errorSinkCore struct{}

func (errorSinkCore) Enabled(level zapcore.Level) bool {
	return level >= zapcore.ErrorLevel
}

func (c errorSinkCore) With([]zapcore.Field) zapcore.Core {
	return c
}

func (c errorSinkCore) Check(ent zapcore.Entry, ce *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	if c.Enabled(ent.Level) {
		return ce.AddCore(ent, c)
	}
	return ce
}

func (errorSinkCore) Write(ent zapcore.Entry, fields []zapcore.Field) error {
	sink := loadErrorSink()
	if sink == nil {
		return nil
	}

	enc := zapcore.NewMapObjectEncoder()
	for _, field := range fields {
		field.AddTo(enc)
	}

	channel := loggedString(enc.Fields, "channel")
	if channel == "" {
		channel = loggedString(enc.Fields, "channel_id")
	}
	sink(ErrorEvent{
		Timestamp: ent.Time,
		Message:   capLoggedRunes(ent.Message, maxLoggedRunes),
		AppID:     loggedString(enc.Fields, "app_id"),
		Channel:   channel,
		SocketID:  loggedString(enc.Fields, "socket_id"),
		Error:     capLoggedRunes(loggedError(enc.Fields["error"]), maxLoggedRunes),
	})
	return nil
}

func (errorSinkCore) Sync() error {
	return nil
}

func loadErrorSink() ErrorSink {
	value := errorSinkValue.Load()
	if value == nil {
		return nil
	}
	holder, ok := value.(*errorSinkHolder)
	if !ok || holder == nil {
		return nil
	}
	return holder.sink
}

func loggedString(fields map[string]interface{}, key string) string {
	if fields == nil {
		return ""
	}
	switch v := fields[key].(type) {
	case string:
		return v
	case []byte:
		return string(v)
	default:
		return ""
	}
}

func loggedError(v interface{}) string {
	switch e := v.(type) {
	case string:
		return e
	case error:
		return e.Error()
	case []byte:
		return string(e)
	default:
		return ""
	}
}

func capLoggedRunes(s string, maxLen int) string {
	if maxLen <= 0 || s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen])
}
