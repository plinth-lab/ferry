package mitm

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"
)

const (
	maxCaptureBodyBytes           = 512 * 1024       // 512 KiB cap per request/response body preview
	DefaultMaxFlowStoreBytes int64 = 32 * 1024 * 1024 // 32 MiB hard total memory cap for FlowStore
	flowRecordBaseOverhead   int64 = 256              // struct + slice/map pointer overhead estimate
	flowHeaderEntryOverhead  int64 = 32               // per-header map entry overhead estimate
)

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
	ReqSize       int64             `json:"req_size"`
	ReqTruncated  bool              `json:"req_truncated,omitempty"`
	RespHeaders   map[string]string `json:"resp_headers,omitempty"`
	RespBody      string            `json:"resp_body,omitempty"`
	RespSize      int64             `json:"resp_size"`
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
	ReqSize     int64  `json:"req_size"`
	RespSize    int64  `json:"resp_size"`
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

// FlowStore is a bounded, concurrency-safe ring buffer of captured flows with
// both record-count and hard total-byte limits (default 32 MiB) plus SSE pub/sub.
type FlowStore struct {
	mu         sync.RWMutex
	maxSize    int
	maxBytes   int64
	totalBytes int64
	records    []*FlowRecord
	byID       map[string]*FlowRecord
	sizes      map[string]int64
	seq        atomic.Int64

	subMu sync.RWMutex
	subs  map[chan Event]struct{}
}

func NewFlowStore(maxSize int) *FlowStore {
	return NewFlowStoreWithLimit(maxSize, DefaultMaxFlowStoreBytes)
}

func NewFlowStoreWithLimit(maxSize int, maxBytes int64) *FlowStore {
	if maxSize <= 0 {
		maxSize = 500
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxFlowStoreBytes
	}
	initCap := maxSize
	if initCap > 64 {
		initCap = 64
	}
	return &FlowStore{
		maxSize:  maxSize,
		maxBytes: maxBytes,
		records:  make([]*FlowRecord, 0, initCap),
		byID:     make(map[string]*FlowRecord, initCap),
		sizes:    make(map[string]int64, initCap),
		subs:     make(map[chan Event]struct{}),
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
	s.trimLocked("")
}

func (s *FlowStore) SetMaxBytes(maxBytes int64) {
	if maxBytes <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.maxBytes = maxBytes
	s.trimLocked("")
}

func (s *FlowStore) TotalBytes() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.totalBytes
}

func (s *FlowStore) MaxBytes() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.maxBytes
}

func (s *FlowStore) Save(rec *FlowRecord) {
	if rec == nil {
		return
	}
	cp := *rec
	cp.ReqHeaders = cloneMap(rec.ReqHeaders)
	cp.RespHeaders = cloneMap(rec.RespHeaders)
	if cp.ID == "" {
		cp.ID, cp.Seq = s.NextID()
	}

	s.mu.Lock()
	fitRecordToBudget(&cp, s.maxBytes)
	sz := estimateRecordBytes(&cp)

	if sz > s.maxBytes {
		// Extreme tiny budget smaller than a single record's fixed metadata:
		// never allow totalBytes to exceed maxBytes.
		if oldSz, ok := s.sizes[cp.ID]; ok {
			s.evictByIDLocked(cp.ID, oldSz)
		}
		s.mu.Unlock()
		return
	}

	if existing, ok := s.byID[cp.ID]; ok {
		oldSz := s.sizes[cp.ID]
		*existing = cp
		s.sizes[cp.ID] = sz
		s.totalBytes = s.totalBytes - oldSz + sz
		s.trimLocked(cp.ID)
	} else {
		ptr := &cp
		s.records = append(s.records, ptr)
		s.byID[cp.ID] = ptr
		s.sizes[cp.ID] = sz
		s.totalBytes += sz
		s.trimLocked(cp.ID)
	}
	summary := cp.Summary()
	s.mu.Unlock()

	s.Publish(Event{Type: "flow", Payload: summary})
}

func (s *FlowStore) evictByIDLocked(id string, oldSz int64) {
	delete(s.byID, id)
	delete(s.sizes, id)
	s.totalBytes -= oldSz
	if s.totalBytes < 0 {
		s.totalBytes = 0
	}
	for i, r := range s.records {
		if r != nil && r.ID == id {
			copy(s.records[i:], s.records[i+1:])
			s.records[len(s.records)-1] = nil
			s.records = s.records[:len(s.records)-1]
			break
		}
	}
}

func (s *FlowStore) trimLocked(protectID string) {
	remaining := len(s.records)
	if remaining == 0 || (remaining <= s.maxSize && s.totalBytes <= s.maxBytes) {
		return
	}

	evictedAny := false
	for i := 0; i < len(s.records) && (remaining > s.maxSize || s.totalBytes > s.maxBytes); i++ {
		r := s.records[i]
		if r == nil {
			continue
		}
		// Prefer evicting older non-protected records first when updating an active stream flow.
		if protectID != "" && r.ID == protectID && remaining > 1 {
			continue
		}
		delete(s.byID, r.ID)
		s.totalBytes -= s.sizes[r.ID]
		delete(s.sizes, r.ID)
		s.records[i] = nil
		remaining--
		evictedAny = true
	}

	// Hard-limit fallback: never allow totalBytes > maxBytes or remaining > maxSize.
	if s.totalBytes > s.maxBytes || remaining > s.maxSize {
		for i := 0; i < len(s.records) && (remaining > s.maxSize || s.totalBytes > s.maxBytes); i++ {
			r := s.records[i]
			if r == nil {
				continue
			}
			delete(s.byID, r.ID)
			s.totalBytes -= s.sizes[r.ID]
			delete(s.sizes, r.ID)
			s.records[i] = nil
			remaining--
			evictedAny = true
		}
	}

	if s.totalBytes < 0 {
		s.totalBytes = 0
	}
	if !evictedAny {
		return
	}

	w := 0
	for _, r := range s.records {
		if r != nil {
			s.records[w] = r
			w++
		}
	}
	clear(s.records[w:])
	s.records = s.records[:w]

	// Shrink backing slice if heavily over-allocated after bulk eviction.
	if cap(s.records) > 128 && cap(s.records) > s.maxSize*2 && len(s.records)*4 < cap(s.records) {
		shrunk := make([]*FlowRecord, len(s.records), max(len(s.records)*2, 64))
		copy(shrunk, s.records)
		s.records = shrunk
	}
}

func estimateRecordBytes(r *FlowRecord) int64 {
	if r == nil {
		return 0
	}
	n := flowRecordBaseOverhead +
		int64(len(r.ID)) +
		int64(len(r.ClientIP)) +
		int64(len(r.Scheme)) +
		int64(len(r.Method)) +
		int64(len(r.Host)) +
		int64(len(r.Path)) +
		int64(len(r.URL)) +
		int64(len(r.ContentType)) +
		int64(len(r.RuleAction)) +
		int64(len(r.RuleName)) +
		int64(len(r.Error)) +
		int64(len(r.ReqBody)) +
		int64(len(r.RespBody))
	for k, v := range r.ReqHeaders {
		n += int64(len(k)) + int64(len(v)) + flowHeaderEntryOverhead
	}
	for k, v := range r.RespHeaders {
		n += int64(len(k)) + int64(len(v)) + flowHeaderEntryOverhead
	}
	return n
}

func fitRecordToBudget(rec *FlowRecord, budget int64) {
	if rec == nil || budget <= 0 {
		return
	}
	excess := estimateRecordBytes(rec) - budget
	if excess <= 0 {
		return
	}
	if len(rec.RespBody) > 0 {
		keep := int64(len(rec.RespBody)) - excess
		if keep < 0 {
			keep = 0
		}
		rec.RespBody = truncateUTF8String(rec.RespBody, int(keep))
		rec.RespTruncated = true
		excess = estimateRecordBytes(rec) - budget
		if excess <= 0 {
			return
		}
	}
	if len(rec.ReqBody) > 0 {
		keep := int64(len(rec.ReqBody)) - excess
		if keep < 0 {
			keep = 0
		}
		rec.ReqBody = truncateUTF8String(rec.ReqBody, int(keep))
		rec.ReqTruncated = true
		excess = estimateRecordBytes(rec) - budget
		if excess <= 0 {
			return
		}
	}
	if len(rec.RespHeaders) > 0 && excess > 0 {
		rec.RespHeaders = nil
		excess = estimateRecordBytes(rec) - budget
		if excess <= 0 {
			return
		}
	}
	if len(rec.ReqHeaders) > 0 && excess > 0 {
		rec.ReqHeaders = nil
	}
}

func truncateUTF8String(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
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
	clear(s.records)
	s.records = s.records[:0]
	initCap := s.maxSize
	if initCap > 64 {
		initCap = 64
	}
	s.byID = make(map[string]*FlowRecord, initCap)
	s.sizes = make(map[string]int64, initCap)
	s.totalBytes = 0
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
