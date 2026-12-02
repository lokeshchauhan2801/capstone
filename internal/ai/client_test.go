package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClientChat(t *testing.T) {
	var got struct {
		path, auth string
		body       chatRequest
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.path, got.auth = r.URL.Path, r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&got.body)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[
			{"id":"c1","type":"function","function":{"name":"search_kb","arguments":"{\"query\":\"refund\"}"}}]}}]}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL+"/v1/", "secret-key", "llama3.1:8b", time.Second)
	if c.Model() != "llama3.1:8b" {
		t.Errorf("Model() = %q", c.Model())
	}
	tools := []Tool{{Type: "function", Function: FunctionSpec{Name: "search_kb", Parameters: json.RawMessage(`{"type":"object"}`)}}}
	msg, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, tools)
	if err != nil {
		t.Fatal(err)
	}
	if got.path != "/v1/chat/completions" || got.auth != "Bearer secret-key" {
		t.Errorf("request to %q with auth %q", got.path, got.auth)
	}
	if got.body.Model != "llama3.1:8b" || len(got.body.Tools) != 1 || got.body.Messages[0].Content != "hi" || got.body.Temperature != 0 {
		t.Errorf("request body = %+v", got.body)
	}
	if len(msg.ToolCalls) != 1 || msg.ToolCalls[0].Function.Name != "search_kb" || msg.ToolCalls[0].Function.Arguments != `{"query":"refund"}` {
		t.Errorf("reply = %+v", msg)
	}
}

func TestClientErrors(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{"model not pulled", 404, `{"error":"model \"llama3.1:8b\" not found"}`, `llm status 404: {"error":"model \"llama3.1:8b\" not found"}`},
		{"bad api key", 401, strings.Repeat("x", 400), "llm status 401: " + strings.Repeat("x", 300) + "..."},
		{"not json", 200, `<html>`, "llm decode"},
		{"no choices", 200, `{"choices":[]}`, ErrNoChoices.Error()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "" {
					t.Error("empty api key must not send an Authorization header")
				}
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()
			_, err := NewClient(srv.URL, "", "m", time.Second).Chat(context.Background(), nil, nil)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}

	t.Run("connection refused", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		url := srv.URL
		srv.Close()
		if _, err := NewClient(url, "", "m", time.Second).Chat(context.Background(), nil, nil); err == nil || !strings.Contains(err.Error(), "llm request") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("context cancelled", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Read the body so the server notices when the client hangs up.
			_, _ = io.Copy(io.Discard, r.Body)
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}))
		defer srv.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		_, err := NewClient(srv.URL, "", "m", time.Minute).Chat(ctx, nil, nil)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error = %v, want deadline exceeded", err)
		}
	})

	t.Run("bad base url", func(t *testing.T) {
		if _, err := NewClient("http://bad host", "", "m", time.Second).Chat(context.Background(), nil, nil); err == nil {
			t.Error("want an error")
		}
	})
}
