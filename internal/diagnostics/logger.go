package diagnostics

import (
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/NIDJEL/vless-vpn/internal/model"
)

var (
	vlessURLPattern  = regexp.MustCompile(`(?i)vless://[^\s]+`)
	socksURLPattern  = regexp.MustCompile(`(?i)socks5?://[^\s]+`)
	socksLinePattern = regexp.MustCompile(`(?i)\b((?:\d{1,3}\.){3}\d{1,3}:\d{1,5}):[^:\s]+:[^\s]+`)
	uuidPattern      = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	tokenPattern     = regexp.MustCompile(`(?i)(token|key|secret|uuid|authorization|username|password|pass)=([^&\s]+)`)
)

type Logger struct {
	mu      sync.RWMutex
	entries []model.DiagnosticEntry
	limit   int
}

func New(limit int) *Logger {
	if limit <= 0 {
		limit = 1000
	}
	return &Logger{limit: limit}
}

func (l *Logger) Add(level, message string) {
	entry := model.DiagnosticEntry{
		Time: time.Now().UTC(), Level: strings.ToLower(level), Message: Sanitize(message),
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.entries) == l.limit {
		copy(l.entries, l.entries[1:])
		l.entries[len(l.entries)-1] = entry
		return
	}
	l.entries = append(l.entries, entry)
}

func (l *Logger) Entries() []model.DiagnosticEntry {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return append([]model.DiagnosticEntry(nil), l.entries...)
}

func (l *Logger) Clear() {
	l.mu.Lock()
	l.entries = nil
	l.mu.Unlock()
}

func Sanitize(value string) string {
	value = vlessURLPattern.ReplaceAllString(value, "vless://[redacted]")
	value = socksURLPattern.ReplaceAllString(value, "socks5://[redacted]")
	value = socksLinePattern.ReplaceAllString(value, "$1:[redacted]")
	value = uuidPattern.ReplaceAllString(value, "[uuid]")
	value = tokenPattern.ReplaceAllString(value, "$1=[redacted]")
	return value
}
