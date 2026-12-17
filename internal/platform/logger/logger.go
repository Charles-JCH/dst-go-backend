package logger

import (
	"fmt"
	"gopkg.in/natefinch/lumberjack.v2"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Config struct {
	Level             string
	Format            string
	IsConsoleEnabled  bool
	IsFileEnabled     bool
	Dir               string
	Filename          string
	MaxSize           int
	MaxBackups        int
	MaxAge            int
	IsCompressEnabled bool
	IsSourceEnabled   bool
}

func NewLogger(cfg *Config) (*slog.Logger, error) {
	level := parseLevel(cfg.Level)

	var writers []io.Writer

	if cfg.IsConsoleEnabled {
		writers = append(writers, os.Stdout)
	}

	if cfg.IsFileEnabled && cfg.Filename != "" {
		if err := os.MkdirAll(cfg.Dir, os.ModePerm); err != nil {
			return nil, fmt.Errorf("日志目录创建失败 path=%q: %w", cfg.Dir, err)
		}
		logFilePath := filepath.Join(cfg.Dir, cfg.Filename)
		fileWriter := &lumberjack.Logger{
			Filename:   logFilePath,
			MaxSize:    cfg.MaxSize,
			MaxBackups: cfg.MaxBackups,
			MaxAge:     cfg.MaxAge,
			Compress:   cfg.IsCompressEnabled,
		}
		writers = append(writers, fileWriter)
	}

	var writer io.Writer
	if len(writers) == 0 {
		writer = io.Discard
	} else {
		writer = io.MultiWriter(writers...)
	}

	opts := &slog.HandlerOptions{
		Level:     level,
		AddSource: cfg.IsSourceEnabled,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				if t, ok := a.Value.Any().(time.Time); ok {
					return slog.String(slog.TimeKey, t.Format("2006-01-02 15:04:05.000"))
				}
			}
			return a
		},
	}

	var baseHandler slog.Handler
	if strings.ToLower(cfg.Format) == "json" {
		baseHandler = slog.NewJSONHandler(writer, opts)
	} else {
		baseHandler = slog.NewTextHandler(writer, opts)
	}

	handler := NewTraceHandler(baseHandler)
	logger := slog.New(handler)

	return logger, nil
}

// parseLevel 将日志级别配置转换为 slog 级别。
func parseLevel(level string) slog.Level {
	switch strings.ToLower(level) {
	case "debug":
		return slog.LevelDebug
	case "info":
		return slog.LevelInfo
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
