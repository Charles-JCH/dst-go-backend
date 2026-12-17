package agentclient

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxLogLine       = 4 * 1024
	progressInterval = time.Second
)

var (
	ansiPattern     = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	progressPattern = regexp.MustCompile(`(?i)progress:`)
)

type logFilter struct {
	send         func(line string)
	pending      string
	hasPending   bool
	lastProgress time.Time
}

func newLogFilter(send func(line string)) *logFilter {
	return &logFilter{send: send}
}

// Write 清理日志并按时间窗口合并进度，保留输出顺序。
func (f *logFilter) Write(line string) {
	line = cleanLogLine(line)
	if line == "" {
		return
	}

	if !progressPattern.MatchString(line) {
		f.Flush()
		f.send(line)
		return
	}

	now := time.Now()
	if now.Sub(f.lastProgress) < progressInterval {
		f.pending, f.hasPending = line, true
		return
	}
	f.pending, f.hasPending = "", false
	f.lastProgress = now
	f.send(line)
}

// Flush 发送尚未上报的最后一条进度。
func (f *logFilter) Flush() {
	if !f.hasPending {
		return
	}
	line := f.pending
	f.pending, f.hasPending = "", false
	f.lastProgress = time.Now()
	f.send(line)
}

// cleanLogLine 去除控制码，保留最后一次刷新内容并安全截断 UTF-8 文本。
func cleanLogLine(line string) string {
	if i := strings.LastIndex(strings.TrimRight(line, "\r"), "\r"); i >= 0 {
		line = line[i+1:]
	}
	line = strings.TrimRight(ansiPattern.ReplaceAllString(line, ""), "\r \t")
	if len(line) > maxLogLine {
		line = strings.ToValidUTF8(line[:maxLogLine], "") + " …（已截断）"
	}
	if !utf8.ValidString(line) {
		line = strings.ToValidUTF8(line, "")
	}
	return line
}
