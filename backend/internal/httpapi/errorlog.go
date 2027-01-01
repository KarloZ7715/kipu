package httpapi

import (
	"log"
	"log/slog"
	"strings"
)

// NewErrorLog returns the ErrorLog of the API's http.Server. net/http writes
// panic values and bytes sent by clients to it, and either may hold personal
// data, so every entry becomes a fixed message. A panic keeps its stack trace,
// which shows no string contents.
func NewErrorLog(logger *slog.Logger) *log.Logger {
	return log.New(errorLogWriter{logger}, "", 0)
}

type errorLogWriter struct{ logger *slog.Logger }

// Write receives one whole entry per call.
func (w errorLogWriter) Write(entry []byte) (int, error) {
	text := string(entry)
	if !strings.HasPrefix(text, "http: panic serving ") {
		w.logger.Error("http server error")
		return len(entry), nil
	}
	// The stack follows the panic value, so the last header is the real one.
	var stack string
	if i := strings.LastIndex(text, "\ngoroutine "); i >= 0 {
		stack = text[i+1:]
	}
	w.logger.Error("http handler panicked", "stack", stack)
	return len(entry), nil
}
