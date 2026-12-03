package aitest

import (
	"context"
	"errors"
	"testing"
)

func TestScripted(t *testing.T) {
	ctx := context.Background()
	s := New(Text("a"), Call("1", "tool", map[string]int{"n": 1}))
	if m, _ := s.Chat(ctx, nil, nil); m.Content != "a" {
		t.Errorf("first = %+v", m)
	}
	if m, _ := s.Chat(ctx, nil, nil); m.ToolCalls[0].Function.Arguments != `{"n":1}` {
		t.Errorf("second = %+v", m)
	}
	if _, err := s.Chat(ctx, nil, nil); !errors.Is(err, ErrScriptDone) {
		t.Errorf("third: %v", err)
	}
	s.Repeat = true
	if m, _ := s.Chat(ctx, nil, nil); m.ToolCalls == nil || s.CallCount() != 4 {
		t.Errorf("repeat = %+v, calls %d", m, s.CallCount())
	}
	s.Err = errors.New("down")
	if _, err := s.Chat(ctx, nil, nil); err == nil {
		t.Error("want Err")
	}
	if _, err := New().Chat(ctx, nil, nil); !errors.Is(err, ErrScriptDone) {
		t.Errorf("empty script: %v", err)
	}
	defer func() {
		if recover() == nil {
			t.Error("Call with bad args should panic")
		}
	}()
	Call("x", "t", make(chan int))
}
