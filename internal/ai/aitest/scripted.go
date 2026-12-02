// Package aitest provides a scripted fake LLM for tests, so the agent can
// be tested quickly, offline and deterministically.
package aitest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/lokeshchauhan2801/capstone/internal/ai"
)

// ErrScriptDone is returned when the model is called more times than the
// script has replies.
var ErrScriptDone = errors.New("scripted llm: no more replies")

// Scripted returns its replies in order, one per Chat call, and records
// every conversation it was sent. If Repeat is true the last reply repeats
// forever (to simulate a runaway model).
type Scripted struct {
	mu      sync.Mutex
	replies []ai.Message
	Repeat  bool
	Err     error // returned by every call when set
	Calls   [][]ai.Message
	Tools   [][]ai.Tool
}

func New(replies ...ai.Message) *Scripted {
	return &Scripted{replies: replies}
}

func (s *Scripted) Chat(_ context.Context, messages []ai.Message, tools []ai.Tool) (ai.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Calls = append(s.Calls, append([]ai.Message(nil), messages...))
	s.Tools = append(s.Tools, tools)
	if s.Err != nil {
		return ai.Message{}, s.Err
	}
	n := len(s.Calls) - 1
	if n >= len(s.replies) {
		if !s.Repeat || len(s.replies) == 0 {
			return ai.Message{}, ErrScriptDone
		}
		n = len(s.replies) - 1
	}
	return s.replies[n], nil
}

// CallCount returns how many times Chat was called.
func (s *Scripted) CallCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.Calls)
}

// Text is an assistant reply without tool calls.
func Text(content string) ai.Message {
	return ai.Message{Role: "assistant", Content: content}
}

// Call is an assistant reply that calls one tool with args (marshalled to JSON).
func Call(id, tool string, args any) ai.Message {
	b, err := json.Marshal(args)
	if err != nil {
		panic(fmt.Sprintf("aitest.Call: %v", err))
	}
	return ai.Message{Role: "assistant", ToolCalls: []ai.ToolCall{{
		ID: id, Type: "function", Function: ai.FunctionCall{Name: tool, Arguments: string(b)},
	}}}
}
