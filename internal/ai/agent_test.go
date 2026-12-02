package ai_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/lokeshchauhan2801/capstone/internal/ai"
	"github.com/lokeshchauhan2801/capstone/internal/ai/aitest"
)

func echoTool(name string, final bool, calls *[]string) ai.AgentTool {
	return ai.AgentTool{
		Spec:  ai.FunctionSpec{Name: name, Parameters: json.RawMessage(`{"type":"object"}`)},
		Final: final,
		Run: func(_ context.Context, args json.RawMessage) (string, error) {
			*calls = append(*calls, name+string(args))
			if strings.Contains(string(args), "fail") {
				return "", errors.New("bad input")
			}
			return name + " ok", nil
		},
	}
}

func TestAgentRun(t *testing.T) {
	ctx := context.Background()
	user := []ai.Message{{Role: "user", Content: "help"}}

	t.Run("plain answer ends the run", func(t *testing.T) {
		llm := aitest.New(aitest.Text("done"))
		res, err := (&ai.Agent{Client: llm, MaxSteps: 3}).Run(ctx, user)
		if err != nil || res.Steps != 1 || res.Answer.Content != "done" || res.FinalTool != "" {
			t.Errorf("Run() = %+v, %v", res, err)
		}
	})

	t.Run("tool results go back to the model; a final tool ends the run", func(t *testing.T) {
		var calls []string
		llm := aitest.New(
			aitest.Call("1", "search", map[string]string{"q": "x"}),
			aitest.Call("2", "submit", map[string]string{"a": "b"}),
		)
		agent := &ai.Agent{Client: llm, MaxSteps: 5, Tools: []ai.AgentTool{echoTool("search", false, &calls), echoTool("submit", true, &calls)}}
		res, err := agent.Run(ctx, user)
		if err != nil || res.Steps != 2 || res.FinalTool != "submit" {
			t.Fatalf("Run() = %+v, %v", res, err)
		}
		second := llm.Calls[1]
		last := second[len(second)-1]
		if last.Role != "tool" || last.ToolCallID != "1" || last.Content != "search ok" {
			t.Errorf("tool result sent = %+v", last)
		}
		if len(llm.Tools[0]) != 2 || llm.Tools[0][0].Type != "function" {
			t.Errorf("tools sent = %+v", llm.Tools[0])
		}
		if len(user) != 1 {
			t.Error("Run modified the caller's messages")
		}
	})

	t.Run("errors are reported to the model, not fatal", func(t *testing.T) {
		var calls []string
		llm := aitest.New(
			aitest.Call("1", "nope", map[string]string{}),
			ai.Message{Role: "assistant", ToolCalls: []ai.ToolCall{{ID: "2", Function: ai.FunctionCall{Name: "search", Arguments: "{not json"}}}},
			aitest.Call("3", "submit", map[string]string{"x": "fail"}),
			ai.Message{Role: "assistant", ToolCalls: []ai.ToolCall{{ID: "4", Function: ai.FunctionCall{Name: "submit", Arguments: ""}}}},
		)
		agent := &ai.Agent{Client: llm, MaxSteps: 5, Tools: []ai.AgentTool{echoTool("search", false, &calls), echoTool("submit", true, &calls)}}
		res, err := agent.Run(ctx, user)
		if err != nil || res.FinalTool != "submit" || res.Steps != 4 {
			t.Fatalf("Run() = %+v, %v", res, err)
		}
		results := []string{}
		for _, conv := range llm.Calls[1:] {
			results = append(results, conv[len(conv)-1].Content)
		}
		want := []string{`error: unknown tool "nope"`, "error: arguments must be a JSON object", "error: bad input"}
		if strings.Join(results, "|") != strings.Join(want, "|") {
			t.Errorf("tool results = %q, want %q", results, want)
		}
		if calls[len(calls)-1] != "submit{}" {
			t.Errorf("empty arguments should become {}: %v", calls)
		}
	})

	t.Run("runaway loop stops at MaxSteps", func(t *testing.T) {
		var calls []string
		llm := aitest.New(aitest.Call("1", "search", map[string]string{"q": "again"}))
		llm.Repeat = true
		agent := &ai.Agent{Client: llm, MaxSteps: 4, Tools: []ai.AgentTool{echoTool("search", false, &calls)}}
		res, err := agent.Run(ctx, user)
		if !errors.Is(err, ai.ErrTooManySteps) || res.Steps != 4 || llm.CallCount() != 4 {
			t.Errorf("Run() = %+v, %v; calls %d", res, err, llm.CallCount())
		}
	})

	t.Run("llm error stops the run", func(t *testing.T) {
		llm := aitest.New()
		llm.Err = errors.New("llm status 500")
		if _, err := (&ai.Agent{Client: llm, MaxSteps: 3}).Run(ctx, user); err == nil || err.Error() != "llm status 500" {
			t.Errorf("error = %v", err)
		}
	})
}

func TestScriptedRunsOut(t *testing.T) {
	llm := aitest.New(aitest.Text("only"))
	_, _ = llm.Chat(context.Background(), nil, nil)
	if _, err := llm.Chat(context.Background(), nil, nil); !errors.Is(err, aitest.ErrScriptDone) {
		t.Errorf("error = %v", err)
	}
}
