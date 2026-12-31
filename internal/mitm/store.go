package mitm

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
)

const maxCaptureBodyBytes = 512 * 1024 // 512 KiB cap per request/response body

// FlowRecord holds a single captured HTTP/HTTPS transaction or TCP tunnel record.
type FlowRecord struct {
	ID            string            `json:"id"`
	Seq           int64             `json:"seq"`
	StartedAt     int64             `json:"started_at"`
	DurationMs    int64             `json:"duration_ms"`
	ClientIP      string            `json:"client_ip,omitempty"`
	Scheme        string            `json:"scheme"`
	Method        string            `json:"method"`
	Host          string            `json:"host"`
	Path          string            `json:"path"`
	URL           string            `json:"url"`
	StatusCode    int               `json:"status_code"`
	ContentType   string            `json:"content_type,omitempty"`
	Decrypted     bool              `json:"decrypted"`
	Modified      bool              `json:"modified"`
	RuleAction    string            `json:"rule_action,omitempty"`
	RuleName      string            `json:"rule_name,omitempty"`
	Error         string            `json:"error,omitempty"`
	ReqHeaders    map[string]string `json:"req_headers,omitempty"`
	ReqBody       string            `json:"req_body,omitempty"`
	ReqSize       int               `json:"req_size"`
	ReqTruncated  bool              `json:"req_truncated,omitempty"`
	RespHeaders   map[string]string `json:"resp_headers,omitempty"`
	RespBody      string            `json:"resp_body,omitempty"`
	RespSize      int               `json:"resp_size"`
	RespTruncated bool              `json:"resp_truncated,omitempty"`
}

// FlowSummary is a lightweight projection used in list views & SSE notifications.
type FlowSummary struct {
	ID          string `json:"id"`
	Seq         int64  `json:"seq"`
	StartedAt   int64  `json:"started_at"`
	DurationMs  int64  `json:"duration_ms"`
	ClientIP    string `json:"client_ip,omitempty"`
	Scheme      string `json:"scheme"`
	Method      string `json:"method"`
	Host        string `json:"host"`
	Path        string `json:"path"`
	URL         string `json:"url"`
	StatusCode  int    `json:"status_code"`
	ContentType string `json:"content_type,omitempty"`
	Decrypted   bool   `json:"decrypted"`
	Modified    bool   `json:"modified"`
	RuleAction  string `json:"rule_action,omitempty"`
	RuleName    string `json:"rule_name,omitempty"`
	Error       string `json:"error,omitempty"`
	ReqSize     int    `json:"req_size"`
	RespSize    int    `json:"resp_size"`
}

func (f *FlowRecord) Summary() FlowSummary {
	return FlowSummary{
		ID:          f.ID,
		Seq:         f.Seq,
		StartedAt:   f.StartedAt,
		DurationMs:  f.DurationMs,
		ClientIP:    f.ClientIP,
		Scheme:      f.Scheme,
		Method:      f.Method,
		Host:        f.Host,
		Path:        f.Path,
		URL:         f.URL,
		StatusCode:  f.StatusCode,
		ContentType: f.ContentType,
		Decrypted:   f.Decrypted,
		Modified:    f.Modified,
		RuleAction:  f.RuleAction,
		RuleName:    f.RuleName,
		Error:       f.Error,
		ReqSize:     f.ReqSize,
		RespSize:    f.RespSize,
	}
}

// Event is pushed over SSE to connected web consoles.
type Event struct {
	Type    string `json:"type"` // "flow", "bp_added", "bp_resolved", "cleared"
	Payload any    `json:"payload,omitempty"`
}

// FlowStore is a bounded thread-safe ring buffer of captured flows with SSE pub/sub.
type FlowStore struct {
	mu      sync.RWMutex
	maxSize int
	records []*FlowRecord
	byID    map[string]*FlowRecord
	seq     atomic.Int64

	subMu sync.RWMutex
	subs  map[chan Event]struct{}
}

func NewFlowStore(maxSize int) *FlowStore {
	if maxSize <= 0 {
		maxSize = 500
	}
	return &FlowStore{
		maxSize: maxSize,
		records: make([]*FlowRecord, 0, maxSize),
		byID:    make(map[string]*FlowRecord, maxSize),
		subs:    make(map[chan Event]struct{}),
	}
}

func (s *FlowStore) NextID() (string, int64) {
	n := s.seq.Add(1)
	return fmt.Sprintf("f-%d", n), n
}

func (s *FlowStore) SetMaxSize(maxSize int) {
	if maxSize <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.maxSize = maxSize
	s.trimLocked()
}

func (s *FlowStore) Save(rec *FlowRecord) {
	if rec == nil {
		return
	}
	cp := *rec
	cp.ReqHeaders = cloneMap(rec.ReqHeaders)
	cp.RespHeaders = cloneMap(rec.RespHeaders)

	s.mu.Lock()
	if existing, ok := s.byID[cp.ID]; ok {
		*existing = cp
	} else {
		ptr := &cp
		s.records = append(s.records, ptr)
		s.byID[cp.ID] = ptr
		s.trimLocked()
	}
	s.mu.Unlock()

	s.Publish(Event{Type: "flow", Payload: cp.Summary()})
}

func (s *FlowStore) trimLocked() {
	if len(s.records) <= s.maxSize {
		return
	}
	drop := len(s.records) - s.maxSize
	for i := 0; i < drop; i++ {
		delete(s.byID, s.records[i].ID)
	}
	s.records = append([]*FlowRecord(nil), s.records[drop:]...)
}

func (s *FlowStore) List(filter string) []FlowSummary {
	kw := strings.ToLower(strings.TrimSpace(filter))
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]FlowSummary, 0, len(s.records))
	for i := len(s.records) - 1; i >= 0; i-- {
		r := s.records[i]
		if kw != "" {
			if !strings.Contains(strings.ToLower(r.URL), kw) &&
				!strings.Contains(strings.ToLower(r.Host), kw) &&
				!strings.Contains(strings.ToLower(r.Method), kw) &&
				!strings.Contains(strings.ToLower(r.RuleName), kw) &&
				!strings.Contains(fmt.Sprintf("%d", r.StatusCode), kw) {
				continue
			}
		}
		out = append(out, r.Summary())
	}
	return out
}

func (s *FlowStore) Get(id string) (*FlowRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.byID[id]
	if !ok {
		return nil, false
	}
	cp := *r
	cp.ReqHeaders = cloneMap(r.ReqHeaders)
	cp.RespHeaders = cloneMap(r.RespHeaders)
	return &cp, true
}

func (s *FlowStore) AllRecords() []*FlowRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*FlowRecord, len(s.records))
	for i, r := range s.records {
		cp := *r
		cp.ReqHeaders = cloneMap(r.ReqHeaders)
		cp.RespHeaders = cloneMap(r.RespHeaders)
		out[i] = &cp
	}
	return out
}

func (s *FlowStore) Clear() {
	s.mu.Lock()
	s.records = s.records[:0]
	s.byID = make(map[string]*FlowRecord, s.maxSize)
	s.mu.Unlock()
	s.Publish(Event{Type: "cleared"})
}

func (s *FlowStore) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.records)
}

func (s *FlowStore) Subscribe() chan Event {
	ch := make(chan Event, 64)
	s.subMu.Lock()
	s.subs[ch] = struct{}{}
	s.subMu.Unlock()
	return ch
}

func (s *FlowStore) Unsubscribe(ch chan Event) {
	s.subMu.Lock()
	delete(s.subs, ch)
	s.subMu.Unlock()
}

func (s *FlowStore) Publish(ev Event) {
	s.subMu.RLock()
	defer s.subMu.RUnlock()
	for ch := range s.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func flattenHeaders(h http.Header) map[string]string {
	if len(h) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(h))
	for k, vals := range h {
		out[k] = strings.Join(vals, ", ")
	}
	return out
}

func cloneMap(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
