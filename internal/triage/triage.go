// Package triage is the AI triage agent: given a ticket, it searches the
// knowledge base and submits a draft (category, priority, suggested reply).
// It can only search and submit a draft; it cannot send anything to the
// customer or change a ticket. A person approves every draft.
package triage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/lokeshchauhan2801/capstone/internal/ai"
	"github.com/lokeshchauhan2801/capstone/internal/model"
)

const (
	kbResults     = 3
	excerptLength = 600
	maxReplyChars = 4000
)

// ErrNoDraft means the model finished without submitting a valid draft.
var ErrNoDraft = errors.New("triage finished without submitting a draft")

// Draft is the agent's proposal for a ticket.
type Draft struct {
	Category string `json:"category"`
	Priority string `json:"priority"`
	Reply    string `json:"reply"`
	Summary  string `json:"summary"`
	Steps    int    `json:"steps"`
}

// KBSearcher finds knowledge-base articles for the search_kb tool.
type KBSearcher interface {
	Search(ctx context.Context, query string, limit int) ([]model.KBArticle, error)
}

// Triager runs the agent for one ticket at a time.
type Triager struct {
	client   ai.ChatClient
	kb       KBSearcher
	maxSteps int
}

func New(client ai.ChatClient, kb KBSearcher, maxSteps int) *Triager {
	return &Triager{client: client, kb: kb, maxSteps: maxSteps}
}

// Triage runs the agent on a ticket and its public messages (internal notes
// are never shown to the model). It returns the submitted draft, or an
// error: ErrNoDraft, ai.ErrTooManySteps, or an LLM error.
func (t *Triager) Triage(ctx context.Context, ticket model.Ticket, messages []model.Message) (Draft, error) {
	var draft *Draft
	agent := ai.Agent{
		Client:   t.client,
		MaxSteps: t.maxSteps,
		Tools: []ai.AgentTool{
			{Spec: searchKBSpec, Run: t.searchKB},
			{Spec: submitDraftSpec, Final: true, Run: func(_ context.Context, args json.RawMessage) (string, error) {
				d, err := parseDraft(args)
				if err != nil {
					return "", err
				}
				draft = &d
				return "draft saved for staff review", nil
			}},
		},
	}

	res, err := agent.Run(ctx, []ai.Message{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: ticketPrompt(ticket, messages)},
	})
	if err != nil {
		return Draft{}, err
	}
	if draft == nil {
		return Draft{}, ErrNoDraft
	}
	draft.Steps = res.Steps
	return *draft, nil
}

type searchArgs struct {
	Query string `json:"query"`
}

type kbHit struct {
	ID      uint   `json:"id"`
	Title   string `json:"title"`
	Excerpt string `json:"excerpt"`
}

func (t *Triager) searchKB(ctx context.Context, args json.RawMessage) (string, error) {
	var a searchArgs
	if err := json.Unmarshal(args, &a); err != nil || strings.TrimSpace(a.Query) == "" {
		return "", errors.New(`search_kb needs {"query": "<words>"}`)
	}
	articles, err := t.kb.Search(ctx, a.Query, kbResults)
	if err != nil {
		return "", fmt.Errorf("search failed: %w", err)
	}
	if len(articles) == 0 {
		return "no matching articles", nil
	}
	hits := make([]kbHit, 0, len(articles))
	for _, art := range articles {
		hits = append(hits, kbHit{ID: art.ID, Title: art.Title, Excerpt: truncate(art.Body, excerptLength)})
	}
	b, _ := json.Marshal(hits)
	return string(b), nil
}

// parseDraft validates submit_draft arguments. Errors go back to the model
// so it can fix them (for example a category that does not exist).
func parseDraft(args json.RawMessage) (Draft, error) {
	var d Draft
	if err := json.Unmarshal(args, &d); err != nil {
		return Draft{}, errors.New("arguments must be a JSON object with category, priority, reply and summary")
	}
	d.Category = strings.ToLower(strings.TrimSpace(d.Category))
	d.Priority = strings.ToLower(strings.TrimSpace(d.Priority))
	d.Reply = strings.TrimSpace(d.Reply)
	d.Summary = strings.TrimSpace(d.Summary)

	var problems []string
	if !model.ValidCategory(d.Category) {
		problems = append(problems, fmt.Sprintf("category %q is not one of %s", d.Category, strings.Join(model.Categories, ", ")))
	}
	if !model.ValidPriority(d.Priority) {
		problems = append(problems, fmt.Sprintf("priority %q is not one of %s", d.Priority, strings.Join(model.Priorities, ", ")))
	}
	if d.Reply == "" {
		problems = append(problems, "reply must not be empty")
	}
	if len(d.Reply) > maxReplyChars {
		problems = append(problems, fmt.Sprintf("reply must be at most %d characters", maxReplyChars))
	}
	if len(problems) > 0 {
		return Draft{}, errors.New(strings.Join(problems, "; "))
	}
	return d, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
