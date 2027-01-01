package tunnel

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	initialStreamWindow   = 256 * 1024 // 256 KiB per-stream credit window
	windowUpdateThreshold = 64 * 1024  // send FrameWindow once 64 KiB consumed
)

var (
	ErrSessionClosed = errors.New("tunnel mux session closed")
	ErrStreamReset   = errors.New("tunnel mux stream reset")
)

// MuxSession multiplexes full-duplex credit-controlled streams over a single net.Conn.
type MuxSession struct {
	conn     net.Conn
	isServer bool

	writeMu sync.Mutex

	streamsMu   sync.Mutex
	streams     map[uint32]*MuxStream
	openPending map[uint32]chan OpenAckPayload
	nextID      atomic.Uint32

	pingMu   sync.Mutex
	pingSeq  atomic.Uint32
	pingWait map[uint32]chan struct{}

	onOpen  func(stream *MuxStream, payload OpenPayload)
	onFrame func(f Frame)

	closedOnce sync.Once
	closedCh   chan struct{}
	closeErrMu sync.Mutex
	closeErr   error
}

// NewMuxSession starts a background frame reader over an already-authenticated conn.
func NewMuxSession(conn net.Conn, isServer bool, onOpen func(*MuxStream, OpenPayload), onFrame func(Frame)) *MuxSession {
	s := &MuxSession{
		conn:        conn,
		isServer:    isServer,
		streams:     make(map[uint32]*MuxStream),
		openPending: make(map[uint32]chan OpenAckPayload),
		pingWait:    make(map[uint32]chan struct{}),
		onOpen:      onOpen,
		onFrame:     onFrame,
		closedCh:    make(chan struct{}),
	}
	if isServer {
		s.nextID.Store(1) // odd IDs for server-initiated streams
	} else {
		s.nextID.Store(2) // even IDs for client-initiated streams
	}
	go s.readLoop()
	return s
}

func (s *MuxSession) Done() <-chan struct{} { return s.closedCh }

func (s *MuxSession) IsClosed() bool {
	select {
	case <-s.closedCh:
		return true
	default:
		return false
	}
}

func (s *MuxSession) CloseErr() error {
	s.closeErrMu.Lock()
	defer s.closeErrMu.Unlock()
	if s.closeErr != nil {
		return s.closeErr
	}
	return ErrSessionClosed
}

func (s *MuxSession) Close() error {
	return s.closeWithErr(ErrSessionClosed)
}

func (s *MuxSession) closeWithErr(err error) error {
	var connErr error
	s.closedOnce.Do(func() {
		s.closeErrMu.Lock()
		s.closeErr = err
		s.closeErrMu.Unlock()
		close(s.closedCh)
		connErr = s.conn.Close()

		s.streamsMu.Lock()
		streams := make([]*MuxStream, 0, len(s.streams))
		for _, st := range s.streams {
			streams = append(streams, st)
		}
		s.streams = make(map[uint32]*MuxStream)
		for id, ch := range s.openPending {
			close(ch)
			delete(s.openPending, id)
		}
		s.streamsMu.Unlock()

		for _, st := range streams {
			st.forceReset()
		}

		s.pingMu.Lock()
		for id, ch := range s.pingWait {
			close(ch)
			delete(s.pingWait, id)
		}
		s.pingMu.Unlock()
	})
	return connErr
}

func (s *MuxSession) WriteFrame(f Frame) error {
	if s.IsClosed() {
		return ErrSessionClosed
	}
	s.writeMu.Lock()
	err := WriteFrame(s.conn, f)
	s.writeMu.Unlock()
	if err != nil {
		_ = s.closeWithErr(err)
	}
	return err
}

// Ping sends a heartbeat frame and returns the round-trip latency.
func (s *MuxSession) Ping(ctx context.Context) (time.Duration, error) {
	if s.IsClosed() {
		return 0, ErrSessionClosed
	}
	seq := s.pingSeq.Add(1)
	ch := make(chan struct{})
	s.pingMu.Lock()
	if s.IsClosed() {
		s.pingMu.Unlock()
		return 0, ErrSessionClosed
	}
	s.pingWait[seq] = ch
	s.pingMu.Unlock()

	defer func() {
		s.pingMu.Lock()
		delete(s.pingWait, seq)
		s.pingMu.Unlock()
	}()

	start := time.Now()
	if err := s.WriteFrame(Frame{Type: FramePing, StreamID: seq}); err != nil {
		return 0, err
	}
	select {
	case <-ch:
		if s.IsClosed() {
			return 0, ErrSessionClosed
		}
		return time.Since(start), nil
	case <-s.closedCh:
		return 0, ErrSessionClosed
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

// OpenStream opens a new multiplexed stream to the peer and waits for FrameOpenAck.
func (s *MuxSession) OpenStream(ctx context.Context, payload OpenPayload) (*MuxStream, error) {
	if s.IsClosed() {
		return nil, ErrSessionClosed
	}
	id := s.nextID.Add(2)
	st := newMuxStream(s, id)
	ackCh := make(chan OpenAckPayload, 1)

	s.streamsMu.Lock()
	if s.IsClosed() {
		s.streamsMu.Unlock()
		return nil, ErrSessionClosed
	}
	s.streams[id] = st
	s.openPending[id] = ackCh
	s.streamsMu.Unlock()

	cleanup := func() {
		s.streamsMu.Lock()
		delete(s.openPending, id)
		s.streamsMu.Unlock()
	}

	if err := s.WriteFrame(Frame{
		Type:     FrameOpen,
		StreamID: id,
		Payload:  marshalJSON(payload),
	}); err != nil {
		cleanup()
		s.removeStream(id)
		return nil, err
	}

	select {
	case ack, ok := <-ackCh:
		cleanup()
		if !ok {
			s.removeStream(id)
			return nil, ErrSessionClosed
		}
		if !ack.OK {
			s.removeStream(id)
			if ack.Error == "" {
				ack.Error = "remote refused stream"
			}
			return nil, errors.New(ack.Error)
		}
		return st, nil
	case <-s.closedCh:
		cleanup()
		s.removeStream(id)
		return nil, ErrSessionClosed
	case <-ctx.Done():
		cleanup()
		s.removeStream(id)
		_ = s.WriteFrame(Frame{Type: FrameReset, StreamID: id})
		return nil, ctx.Err()
	}
}

func (s *MuxSession) removeStream(id uint32) {
	s.streamsMu.Lock()
	delete(s.streams, id)
	s.streamsMu.Unlock()
}

func (s *MuxSession) getStream(id uint32) *MuxStream {
	s.streamsMu.Lock()
	st := s.streams[id]
	s.streamsMu.Unlock()
	return st
}

func (s *MuxSession) readLoop() {
	for {
		f, err := ReadFrame(s.conn)
		if err != nil {
			_ = s.closeWithErr(err)
			return
		}
		switch f.Type {
		case FramePing:
			_ = s.WriteFrame(Frame{Type: FramePong, StreamID: f.StreamID})
		case FramePong:
			s.pingMu.Lock()
			if ch, ok := s.pingWait[f.StreamID]; ok {
				delete(s.pingWait, f.StreamID)
				close(ch)
			}
			s.pingMu.Unlock()
		case FrameOpen:
			var payload OpenPayload
			if err := json.Unmarshal(f.Payload, &payload); err != nil {
				_ = s.WriteFrame(Frame{
					Type:     FrameOpenAck,
					StreamID: f.StreamID,
					Payload:  marshalJSON(OpenAckPayload{OK: false, Error: "invalid open payload"}),
				})
				continue
			}
			st := newMuxStream(s, f.StreamID)
			s.streamsMu.Lock()
			s.streams[f.StreamID] = st
			s.streamsMu.Unlock()
			if s.onOpen != nil {
				go s.onOpen(st, payload)
			} else {
				s.removeStream(f.StreamID)
				_ = s.WriteFrame(Frame{
					Type:     FrameOpenAck,
					StreamID: f.StreamID,
					Payload:  marshalJSON(OpenAckPayload{OK: false, Error: "open handler unavailable"}),
				})
			}
		case FrameOpenAck:
			var ack OpenAckPayload
			_ = json.Unmarshal(f.Payload, &ack)
			s.streamsMu.Lock()
			if ch, ok := s.openPending[f.StreamID]; ok {
				delete(s.openPending, f.StreamID)
				ch <- ack
				close(ch)
			}
			s.streamsMu.Unlock()
		case FrameData:
			if st := s.getStream(f.StreamID); st != nil {
				st.pushData(f.Payload)
			}
		case FrameWindow:
			if len(f.Payload) >= 4 {
				delta := int(binary.BigEndian.Uint32(f.Payload[:4]))
				if st := s.getStream(f.StreamID); st != nil && delta > 0 {
					st.addSendWindow(delta)
				}
			}
		case FrameClose:
			if st := s.getStream(f.StreamID); st != nil {
				st.markRemoteEOF()
			}
		case FrameReset:
			if st := s.getStream(f.StreamID); st != nil {
				st.forceReset()
				s.removeStream(f.StreamID)
			}
		default:
			if s.onFrame != nil {
				s.onFrame(f)
			}
		}
	}
}

// MuxStream is one full-duplex logical byte stream inside a MuxSession.
type MuxStream struct {
	sess *MuxSession
	id   uint32

	rxMu      sync.Mutex
	rxCond    *sync.Cond
	rxBuf     bytes.Buffer
	rxEOF     bool
	rxReset   bool
	rxUnacked int

	txMu     sync.Mutex
	txCond   *sync.Cond
	txWin    int
	txClosed bool
	txReset  bool

	closeWriteOnce sync.Once
	closeOnce      sync.Once
}

func newMuxStream(sess *MuxSession, id uint32) *MuxStream {
	st := &MuxStream{
		sess:  sess,
		id:    id,
		txWin: initialStreamWindow,
	}
	st.rxCond = sync.NewCond(&st.rxMu)
	st.txCond = sync.NewCond(&st.txMu)
	return st
}

func (st *MuxStream) ID() uint32 { return st.id }

func (st *MuxStream) pushData(data []byte) {
	st.rxMu.Lock()
	if !st.rxReset && !st.rxEOF && len(data) > 0 {
		_, _ = st.rxBuf.Write(data)
	}
	st.rxCond.Signal()
	st.rxMu.Unlock()
}

func (st *MuxStream) markRemoteEOF() {
	st.rxMu.Lock()
	st.rxEOF = true
	st.rxCond.Broadcast()
	st.rxMu.Unlock()
	st.maybeCleanup()
}

func (st *MuxStream) addSendWindow(delta int) {
	st.txMu.Lock()
	st.txWin += delta
	st.txCond.Signal()
	st.txMu.Unlock()
}

func (st *MuxStream) forceReset() {
	st.rxMu.Lock()
	st.rxReset = true
	st.rxCond.Broadcast()
	st.rxMu.Unlock()

	st.txMu.Lock()
	st.txReset = true
	st.txClosed = true
	st.txCond.Broadcast()
	st.txMu.Unlock()
}

func (st *MuxStream) maybeCleanup() {
	st.rxMu.Lock()
	rxDone := st.rxEOF || st.rxReset
	st.rxMu.Unlock()
	st.txMu.Lock()
	txDone := st.txClosed || st.txReset
	st.txMu.Unlock()
	if rxDone && txDone {
		st.sess.removeStream(st.id)
	}
}

func (st *MuxStream) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	st.rxMu.Lock()
	for st.rxBuf.Len() == 0 && !st.rxEOF && !st.rxReset {
		st.rxCond.Wait()
	}
	if st.rxBuf.Len() == 0 {
		reset := st.rxReset
		st.rxMu.Unlock()
		if reset {
			return 0, io.EOF
		}
		return 0, io.EOF
	}
	n, _ := st.rxBuf.Read(p)
	st.rxUnacked += n
	var ackDelta int
	if !st.rxEOF && !st.rxReset && (st.rxUnacked >= windowUpdateThreshold || (st.rxBuf.Len() == 0 && st.rxUnacked > 0)) {
		ackDelta = st.rxUnacked
		st.rxUnacked = 0
	}
	st.rxMu.Unlock()

	if ackDelta > 0 {
		var buf [4]byte
		binary.BigEndian.PutUint32(buf[:], uint32(ackDelta))
		_ = st.sess.WriteFrame(Frame{Type: FrameWindow, StreamID: st.id, Payload: buf[:]})
	}
	return n, nil
}

func (st *MuxStream) Write(p []byte) (int, error) {
	total := 0
	for len(p) > 0 {
		st.txMu.Lock()
		for st.txWin <= 0 && !st.txClosed && !st.txReset {
			st.txCond.Wait()
		}
		if st.txClosed || st.txReset {
			st.txMu.Unlock()
			return total, ErrStreamReset
		}
		chunk := len(p)
		if chunk > MaxDataChunkSize {
			chunk = MaxDataChunkSize
		}
		if chunk > st.txWin {
			chunk = st.txWin
		}
		st.txWin -= chunk
		st.txMu.Unlock()

		payload := make([]byte, chunk)
		copy(payload, p[:chunk])
		if err := st.sess.WriteFrame(Frame{Type: FrameData, StreamID: st.id, Payload: payload}); err != nil {
			return total, err
		}
		total += chunk
		p = p[chunk:]
	}
	return total, nil
}

// CloseWrite half-closes the send direction cleanly (sends FrameClose EOF to peer).
func (st *MuxStream) CloseWrite() error {
	var err error
	st.closeWriteOnce.Do(func() {
		st.txMu.Lock()
		alreadyReset := st.txReset
		st.txClosed = true
		st.txCond.Broadcast()
		st.txMu.Unlock()
		if !alreadyReset && !st.sess.IsClosed() {
			err = st.sess.WriteFrame(Frame{Type: FrameClose, StreamID: st.id})
		}
		st.maybeCleanup()
	})
	return err
}

func (st *MuxStream) Close() error {
	st.closeOnce.Do(func() {
		_ = st.CloseWrite()
		st.rxMu.Lock()
		needReset := !st.rxEOF && !st.rxReset
		st.rxReset = true
		st.rxCond.Broadcast()
		st.rxMu.Unlock()
		if needReset && !st.sess.IsClosed() {
			_ = st.sess.WriteFrame(Frame{Type: FrameReset, StreamID: st.id})
		}
		st.sess.removeStream(st.id)
	})
	return nil
}

func (st *MuxStream) SendOpenAck(ok bool, errMsg string) error {
	return st.sess.WriteFrame(Frame{
		Type:     FrameOpenAck,
		StreamID: st.id,
		Payload:  marshalJSON(OpenAckPayload{OK: ok, Error: errMsg}),
	})
}

func (st *MuxStream) String() string {
	return fmt.Sprintf("MuxStream(%d)", st.id)
}

type muxAddr string

func (a muxAddr) Network() string { return "ferry-mux" }
func (a muxAddr) String() string  { return string(a) }

func (st *MuxStream) LocalAddr() net.Addr {
	if st.sess != nil && st.sess.conn != nil {
		return st.sess.conn.LocalAddr()
	}
	return muxAddr(fmt.Sprintf("stream-%d", st.id))
}

func (st *MuxStream) RemoteAddr() net.Addr {
	if st.sess != nil && st.sess.conn != nil {
		return st.sess.conn.RemoteAddr()
	}
	return muxAddr(fmt.Sprintf("stream-%d", st.id))
}

func (st *MuxStream) SetDeadline(_ time.Time) error      { return nil }
func (st *MuxStream) SetReadDeadline(_ time.Time) error  { return nil }
func (st *MuxStream) SetWriteDeadline(_ time.Time) error { return nil }
