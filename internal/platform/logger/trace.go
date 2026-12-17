package logger

import "context"

const traceIDKey contextKey = "trace_id"

const TraceHeaderKey = "X-Trace-ID"

type contextKey string

// WithTraceID 将追踪 ID 写入上下文。
func WithTraceID(ctx context.Context, traceID string) context.Context {
	return context.WithValue(ctx, traceIDKey, traceID)
}

// GetTraceID 从上下文读取追踪 ID。
func GetTraceID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if traceID, ok := ctx.Value(traceIDKey).(string); ok {
		return traceID
	}
	return ""
}
