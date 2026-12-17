package logger

import (
	"context"
	"log/slog"
)

type TraceHandler struct {
	slog.Handler
}

func NewTraceHandler(handler slog.Handler) slog.Handler {
	return &TraceHandler{Handler: handler}
}

// Handle 为日志记录附加上下文中的追踪 ID。
func (h *TraceHandler) Handle(ctx context.Context, r slog.Record) error {
	if traceID := GetTraceID(ctx); traceID != "" {
		r.AddAttrs(slog.String("traceID", traceID))
	}
	return h.Handler.Handle(ctx, r)
}

// WithAttrs 为日志器绑定字段并保留追踪功能。
func (h *TraceHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &TraceHandler{Handler: h.Handler.WithAttrs(attrs)}
}

// WithGroup 为日志器设置字段分组并保留追踪功能。
func (h *TraceHandler) WithGroup(name string) slog.Handler {
	return &TraceHandler{Handler: h.Handler.WithGroup(name)}
}
