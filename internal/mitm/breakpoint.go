package mitm

import (
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

const defaultBreakpointTimeout = 90 * time.Second

// PendingBreakpoint represents a paused HTTP request or response awaiting user edit/resume.
type PendingBreakpoint struct {
	ID         string            `json:"id"`
	FlowID     string            `json:"flow_id"`
	RuleName   string            `json:"rule_name"`
	Phase      string            `json:"phase"` // "request" or "response"
	Method     string            `json:"method"`
	URL        string            `json:"url"`
	StatusCode int               `json:"status_code,omitempty"`
	Headers    map[string]string `json:"headers"`
	Body       string            `json:"body"`
	CreatedAt  int64             `json:"created_at"`
	TimeoutSec int               `json:"timeout_sec"`
}

// BreakpointDecision is submitted by the Web UI to resume or abort a paused transaction.
type BreakpointDecision struct {
	Action     string            `json:"action"` // "resume", "pass", "abort"
	StatusCode int               `json:"status_code,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
	Body       *string           `json:"body,omitempty"`
}

type pendingEntry struct {
	item PendingBreakpoint
	ch   chan BreakpointDecision
}

// BreakpointHub coordinates blocking goroutines with async UI edits.
type BreakpointHub struct {
	mu      sync.Mutex
	pending map[string]*pendingEntry
	seq     atomic.Int64
	timeout time.Duration
	onEvent func(Event)
}

func NewBreakpointHub(onEvent func(Event)) *BreakpointHub {
	return &BreakpointHub{
		pending: make(map[string]*pendingEntry),
		timeout: defaultBreakpointTimeout,
		onEvent: onEvent,
	}
}

func (b *BreakpointHub) SetTimeout(d time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if d > 0 {
		b.timeout = d
	}
}

// Wait pauses the caller until the UI resolves the breakpoint or the timeout expires.
func (b *BreakpointHub) Wait(item PendingBreakpoint) BreakpointDecision {
	b.mu.Lock()
	id := fmt.Sprintf("bp-%d", b.seq.Add(1))
	timeout := b.timeout
	item.ID = id
	item.CreatedAt = time.Now().Unix()
	item.TimeoutSec = int(timeout.Seconds())
	item.Headers = cloneMap(item.Headers)

	entry := &pendingEntry{
		item: item,
		ch:   make(chan BreakpointDecision, 1),
	}
	b.pending[id] = entry
	b.mu.Unlock()

	if b.onEvent != nil {
		b.onEvent(Event{Type: "bp_added", Payload: item})
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	var dec BreakpointDecision
	select {
	case dec = <-entry.ch:
	case <-timer.C:
		dec = BreakpointDecision{Action: "pass"}
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
		if b.onEvent != nil {
			b.onEvent(Event{Type: "bp_resolved", Payload: map[string]string{"id": id, "action": "timeout"}})
		}
	}
	return dec
}

// Resolve unblocks a waiting breakpoint goroutine.
func (b *BreakpointHub) Resolve(id string, dec BreakpointDecision) error {
	b.mu.Lock()
	entry, ok := b.pending[id]
	if ok {
		delete(b.pending, id)
	}
	b.mu.Unlock()
	if !ok {
		return fmt.Errorf("breakpoint %q not found or already resolved", id)
	}
	if dec.Action == "" {
		dec.Action = "resume"
	}
	select {
	case entry.ch <- dec:
	default:
	}
	if b.onEvent != nil {
		b.onEvent(Event{Type: "bp_resolved", Payload: map[string]string{"id": id, "action": dec.Action}})
	}
	return nil
}

// ReleaseAll passes all pending breakpoints (used on shutdown or MITM stop).
func (b *BreakpointHub) ReleaseAll() {
	b.mu.Lock()
	items := make([]*pendingEntry, 0, len(b.pending))
	for id, e := range b.pending {
		items = append(items, e)
		delete(b.pending, id)
	}
	b.mu.Unlock()

	for _, e := range items {
		select {
		case e.ch <- BreakpointDecision{Action: "pass"}:
		default:
		}
	}
}

// List returns all currently paused breakpoints ordered oldest-first.
func (b *BreakpointHub) List() []PendingBreakpoint {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]PendingBreakpoint, 0, len(b.pending))
	for _, e := range b.pending {
		cp := e.item
		cp.Headers = cloneMap(e.item.Headers)
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt < out[j].CreatedAt })
	return out
}

func (b *BreakpointHub) Count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.pending)
}
