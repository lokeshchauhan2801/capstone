package middleware

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func newObservedEngine() (*gin.Engine, *observer.ObservedLogs) {
	gin.SetMode(gin.TestMode)
	core, logs := observer.New(zapcore.DebugLevel)
	log := zap.New(core)
	r := gin.New()
	r.Use(RequestID(), RequestLogger(log), Recovery(log), ErrorHandler(log))
	return r, logs
}

func TestRequestIDAndLogLineMatch(t *testing.T) {
	r, logs := newObservedEngine()
	r.GET("/notes/:id", func(c *gin.Context) {
		c.Set(ctxUserID, uint(7)) // as AuthRequired would
		c.Status(200)
	})

	w := serve(r, httptest.NewRequest("GET", "/notes/1?search=x", nil))
	id := w.Header().Get(RequestIDHeader)
	if len(id) != 32 {
		t.Fatalf("X-Request-ID = %q, want a generated 32-char ID", id)
	}

	entries := logs.FilterMessage("request").All()
	if len(entries) != 1 {
		t.Fatalf("got %d request log lines, want exactly 1", len(entries))
	}
	f := entries[0].ContextMap()
	if f["request_id"] != id {
		t.Errorf("log request_id = %v, header = %s", f["request_id"], id)
	}
	if f["method"] != "GET" || f["path"] != "/notes/1" || f["status"] != int64(200) || f["user_id"] != uint64(7) {
		t.Errorf("log fields = %v", f)
	}
	if _, ok := f["latency"]; !ok {
		t.Error("log line has no latency")
	}
	if entries[0].Level != zapcore.InfoLevel {
		t.Errorf("level = %s, want info", entries[0].Level)
	}
}

func TestRequestIDFromCaller(t *testing.T) {
	r, _ := newObservedEngine()
	r.GET("/", func(c *gin.Context) { c.Status(200) })

	tests := []struct {
		name, in string
		reuse    bool
	}{
		{"valid ID is reused", "abc-123_DEF.9", true},
		{"too long", strings.Repeat("a", 65), false},
		{"unsafe characters", "id\nfake log line", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/", nil)
			req.Header.Set(RequestIDHeader, tt.in)
			got := serve(r, req).Header().Get(RequestIDHeader)
			if (got == tt.in) != tt.reuse {
				t.Errorf("X-Request-ID = %q for input %q", got, tt.in)
			}
		})
	}
}

func TestRequestLoggerLevelsAndNoSecrets(t *testing.T) {
	r, logs := newObservedEngine()
	r.GET("/bad", func(c *gin.Context) { c.Status(400) })
	r.GET("/panic", func(c *gin.Context) { panic("boom") })

	req := httptest.NewRequest("GET", "/bad", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	serve(r, req)
	panicResp := serve(r, httptest.NewRequest("GET", "/panic", nil))

	lines := logs.FilterMessage("request").All()
	if len(lines) != 2 || lines[0].Level != zapcore.WarnLevel || lines[1].Level != zapcore.ErrorLevel {
		t.Fatalf("got %d lines with levels %v", len(lines), lines)
	}
	for _, e := range logs.All() {
		for k, v := range e.ContextMap() {
			if s, ok := v.(string); ok && strings.Contains(s, "secret-token") {
				t.Errorf("token leaked into log field %q", k)
			}
		}
	}

	// The panic log line carries the same request ID as the response.
	p := logs.FilterMessage("panic recovered").All()
	if len(p) != 1 || p[0].ContextMap()["request_id"] != panicResp.Header().Get(RequestIDHeader) {
		t.Errorf("panic log = %v", p)
	}
}
