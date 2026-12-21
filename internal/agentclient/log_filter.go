package agentclient

import (
	"regexp"
	"strings"
	"time"
)

const (
	maxLogLine       = 4 * 1024
	truncatedSuffix  = " …（已截断）"
	progressInterval = time.Second
)

var (
	ansiPattern     = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	progressPattern = regexp.MustCompile(`(?i)progress:`)
)

type logWriter struct {
	onLog       LogFunc
	line        [maxLogLine]byte
	size        int
	isTruncated bool
}

type logFilter struct {
	send         func(line string)
	pending      string
	hasPending   bool
	lastProgress time.Time
}

func newLogFilter(send func(line string)) *logFilter {
	return &logFilter{send: send}
}

// Write 按回车或换行切分脚本输出，超长行只上报一次，继续读到下一个分隔符。
func (w *logWriter) Write(p []byte) (int, error) {
	for _, b := range p {
		switch {
		case b == '\r' || b == '\n':
			w.Flush()
			w.isTruncated = false
		case w.isTruncated:
			continue
		case w.size == maxLogLine:
			copy(w.line[maxLogLine-len(truncatedSuffix):], truncatedSuffix)
			w.Flush()
			w.isTruncated = true
		default:
			w.line[w.size] = b
			w.size++
		}
	}
	return len(p), nil
}

// Flush 上报当前非空行，去掉截断时可能残缺的 UTF-8 字符。
func (w *logWriter) Flush() {
	if w.size == 0 {
		return
	}
	w.onLog(strings.ToValidUTF8(string(w.line[:w.size]), ""))
	w.size = 0
}

// Write 清理日志并按时间窗口合并进度，保留输出顺序。
func (f *logFilter) Write(line string) {
	line = strings.TrimRight(ansiPattern.ReplaceAllString(line, ""), " \t")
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
