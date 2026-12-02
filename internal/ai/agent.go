package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// ErrTooManySteps means the model kept calling tools past MaxSteps. It is
// the safety net against a runaway loop (and runaway cost).
var ErrTooManySteps = errors.New("agent stopped: too many steps")

// ToolFunc runs a tool with the model's JSON arguments. A returned error is
// sent back to the model as the tool result, so it can correct itself.
type ToolFunc func(ctx context.Context, args json.RawMessage) (string, error)

// AgentTool is a tool the agent offers the model. When a Final tool
// succeeds, the agent stops: its job is done.
type AgentTool struct {
	Spec  FunctionSpec
	Run   ToolFunc
	Final bool
}

// Agent runs the model/tool loop.
type Agent struct {
	Client   ChatClient
	Tools    []AgentTool
	MaxSteps int
}

// Result is how a run ended.
type Result struct {
	Steps     int     // model calls made
	FinalTool string  // name of the Final tool that ended the run, if any
	Answer    Message // the model's last message
}

// Run sends messages to the model and executes the tools it asks for,
// feeding results back, until a Final tool succeeds, the model answers
// without calling a tool, or MaxSteps model calls have been made.
func (a *Agent) Run(ctx context.Context, messages []Message) (Result, error) {
	tools := make([]Tool, 0, len(a.Tools))
	byName := make(map[string]AgentTool, len(a.Tools))
	for _, t := range a.Tools {
		tools = append(tools, Tool{Type: "function", Function: t.Spec})
		byName[t.Spec.Name] = t
	}
	history := append([]Message(nil), messages...)

	for step := 1; step <= a.MaxSteps; step++ {
		reply, err := a.Client.Chat(ctx, history, tools)
		if err != nil {
			return Result{Steps: step}, err
		}
		history = append(history, reply)
		if len(reply.ToolCalls) == 0 {
			return Result{Steps: step, Answer: reply}, nil
		}

		for _, call := range reply.ToolCalls {
			out, final := a.runTool(ctx, byName, call)
			history = append(history, Message{Role: "tool", ToolCallID: call.ID, Content: out})
			if final {
				return Result{Steps: step, FinalTool: call.Function.Name, Answer: reply}, nil
			}
		}
	}
	return Result{Steps: a.MaxSteps}, ErrTooManySteps
}

// runTool executes one call. Every failure becomes a message for the model;
// it reports whether a Final tool succeeded.
func (a *Agent) runTool(ctx context.Context, tools map[string]AgentTool, call ToolCall) (string, bool) {
	t, ok := tools[call.Function.Name]
	if !ok {
		return fmt.Sprintf("error: unknown tool %q", call.Function.Name), false
	}
	args := json.RawMessage(call.Function.Arguments)
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	if !json.Valid(args) {
		return "error: arguments must be a JSON object", false
	}
	out, err := t.Run(ctx, args)
	if err != nil {
		return "error: " + err.Error(), false
	}
	return out, t.Final
}
