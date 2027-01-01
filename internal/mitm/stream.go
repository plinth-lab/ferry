package mitm

import (
	"bytes"
	"errors"
	"compress/gzip"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	streamCopyBufSize       = 32 * 1024 // 32 KiB zero-truncation streaming copy buffer
	binaryPreviewProbeBytes = 4 * 1024  // 4 KiB probe cap for known binary MIME types
)

// multiReadCloser stitches a prefetched byte slice back in front of an open io.ReadCloser
// so oversized bodies seamlessly switch from bounded probing to lossless streaming.
type multiReadCloser struct {
	io.Reader
	closer io.Closer
}

func (m *multiReadCloser) Close() error {
	if m.closer != nil {
		return m.closer.Close()
	}
	return nil
}

// captureReadCloser transparently tees up to limit bytes into a bounded preview buffer
// while forwarding 100% of bytes untouched and counting the exact int64 transfer length.
type captureReadCloser struct {
	rc          io.ReadCloser
	limit       int
	expectedLen int64
	mu          sync.Mutex
	buf       bytes.Buffer
	total     int64
	truncated bool
	eof       bool
	closeOnce sync.Once
	closeErr  error
	doneOnce  sync.Once
	onDone    func(captured []byte, total int64, truncated bool)
}

func newCaptureReadCloser(rc io.ReadCloser, limit int, expectedLen int64, onDone func(captured []byte, total int64, truncated bool)) *captureReadCloser {
	if limit < 0 {
		limit = 0
	}
	return &captureReadCloser{
		rc:          rc,
		limit:       limit,
		expectedLen: expectedLen,
		onDone:      onDone,
	}
}

func (c *captureReadCloser) Read(p []byte) (int, error) {
	if c.rc == nil {
		c.mu.Lock()
		c.eof = true
		c.mu.Unlock()
		c.finish()
		return 0, io.EOF
	}
	n, err := c.rc.Read(p)
	shouldFinish := err == io.EOF
	if n > 0 || err == io.EOF {
		c.mu.Lock()
		if n > 0 {
			c.total += int64(n)
			if c.limit > 0 && c.buf.Len() < c.limit {
				rem := c.limit - c.buf.Len()
				take := n
				if take > rem {
					take = rem
					c.truncated = true
				}
				_, _ = c.buf.Write(p[:take])
			} else if c.total > int64(c.limit) {
				c.truncated = true
			}
			if c.expectedLen >= 0 && c.total >= c.expectedLen {
				shouldFinish = true
			}
		}
		if err == io.EOF {
			c.eof = true
		}
		c.mu.Unlock()
	}
	if shouldFinish {
		c.finish()
	}
	return n, err
}

func (c *captureReadCloser) Close() error {
	c.closeOnce.Do(func() {
		if c.rc != nil {
			c.closeErr = c.rc.Close()
		}
	})
	c.finish()
	return c.closeErr
}

func (c *captureReadCloser) Snapshot() (captured []byte, total int64, truncated bool, reachedEOF bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.buf.Len() > 0 {
		captured = append([]byte(nil), c.buf.Bytes()...)
	}
	return captured, c.total, c.truncated, c.eof
}

func (c *captureReadCloser) finish() {
	c.doneOnce.Do(func() {
		if c.onDone == nil {
			return
		}
		captured, total, truncated, _ := c.Snapshot()
		c.onDone(captured, total, truncated)
	})
}

// readUpTo reads at most limit+1 bytes from r WITHOUT dropping the (limit+1)-th byte.
// If exceeded is true, callers can stitch bytes.NewReader(data) back in front of r for zero-loss streaming.
func readUpTo(r io.Reader, limit int64) (data []byte, exceeded bool, err error) {
	if r == nil {
		return nil, false, nil
	}
	data, err = io.ReadAll(io.LimitReader(r, limit+1))
	if int64(len(data)) > limit {
		return data, true, err
	}
	return data, false, err
}

func isStreamingRequest(req *http.Request) bool {
	if req == nil {
		return false
	}
	accept := strings.ToLower(req.Header.Get("Accept"))
	return strings.Contains(accept, "text/event-stream") ||
		strings.Contains(accept, "application/x-ndjson") ||
		strings.Contains(accept, "application/stream+json")
}

func isStreamingResponse(req *http.Request, resp *http.Response) bool {
	if resp == nil {
		return false
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/event-stream") ||
		strings.Contains(ct, "application/x-ndjson") ||
		strings.Contains(ct, "application/stream+json") ||
		strings.Contains(ct, "multipart/x-mixed-replace") ||
		strings.Contains(ct, "application/grpc") {
		return true
	}
	if isStreamingRequest(req) && resp.ContentLength < 0 && resp.StatusCode == http.StatusOK {
		return true
	}
	return false
}

func isBinaryContentType(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(ct))
	if ct == "" {
		return false
	}
	if idx := strings.Index(ct, ";"); idx >= 0 {
		ct = strings.TrimSpace(ct[:idx])
	}
	if strings.HasPrefix(ct, "video/") ||
		strings.HasPrefix(ct, "audio/") ||
		strings.HasPrefix(ct, "font/") ||
		(strings.HasPrefix(ct, "image/") && ct != "image/svg+xml") {
		return true
	}
	switch ct {
	case "application/octet-stream",
		"application/zip",
		"application/gzip",
		"application/x-gzip",
		"application/x-tar",
		"application/x-7z-compressed",
		"application/x-rar-compressed",
		"application/pdf",
		"application/wasm",
		"application/vnd.android.package-archive":
		return true
	}
	return false
}

func captureLimitForContentType(ct string) int {
	if isBinaryContentType(ct) {
		return binaryPreviewProbeBytes
	}
	return maxCaptureBodyBytes
}

func bodyAllowedForResponse(reqMethod string, statusCode int) bool {
	if strings.EqualFold(reqMethod, http.MethodHead) {
		return false
	}
	if statusCode >= 100 && statusCode <= 199 {
		return false
	}
	if statusCode == http.StatusNoContent || statusCode == http.StatusNotModified {
		return false
	}
	return true
}

func tryGunzipPrefix(data []byte, limit int) ([]byte, bool) {
	if len(data) == 0 || limit <= 0 {
		return nil, false
	}
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	defer gz.Close()
	out, _ := io.ReadAll(io.LimitReader(gz, int64(limit)))
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

func trimIncompleteTrailingUTF8(b []byte) []byte {
	n := len(b)
	if n == 0 {
		return b
	}
	// At most 3 bytes can belong to a truncated trailing UTF-8 sequence.
	for back := 1; back <= 3 && back <= n; back++ {
		start := b[n-back]
		if utf8.RuneStart(start) {
			r, size := utf8.DecodeRune(b[n-back:])
			if r == utf8.RuneError && size == 1 {
				return b[:n-back]
			}
			return b
		}
	}
	return b
}

func formatBodyForStoreWithSize(b []byte, totalSize int64, truncated bool) string {
	if len(b) == 0 {
		if totalSize > 0 {
			return fmt.Sprintf("<binary payload: %d bytes>", totalSize)
		}
		return ""
	}
	if totalSize < int64(len(b)) {
		totalSize = int64(len(b))
	}
	if len(b) > maxCaptureBodyBytes {
		b = b[:maxCaptureBodyBytes]
		truncated = true
	}
	if truncated {
		b = trimIncompleteTrailingUTF8(b)
	}
	if !utf8.Valid(b) {
		return fmt.Sprintf("<binary payload: %d bytes>", totalSize)
	}
	return string(b)
}

// copyWithFlush streams src to an http.ResponseWriter with immediate Flush() per chunk
// so SSE / chunked streams never stall inside net/http response buffers.
// Returns non-nil error if src terminates unexpectedly (non-EOF) so caller can abort the stream
// instead of letting net/http emit a deceptive terminating chunk.
func copyWithFlush(w http.ResponseWriter, src io.Reader) error {
	flusher, hasFlusher := w.(http.Flusher)
	if hasFlusher {
		flusher.Flush()
	}
	if src == nil {
		return nil
	}
	buf := make([]byte, streamCopyBufSize)
	for {
		n, rerr := src.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return nil
			}
			if hasFlusher {
				flusher.Flush()
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				return nil
			}
			return rerr
		}
	}
}

// writeRawHTTPResponse writes an HTTP/1.x response directly onto a hijacked net.Conn / tls.Conn.
// When streamMode is true, headers and every chunk are flushed immediately onto the wire without
// Go's internal 4 KiB bufio.Writer delay inside http.Response.Write (critical for SSE & large files).
// Returns closeAfter=true when the client connection must be closed after this response.
func writeRawHTTPResponse(conn net.Conn, req *http.Request, resp *http.Response, streamMode bool) (closeAfter bool) {
	if !streamMode {
		if err := resp.Write(conn); err != nil {
			return true
		}
		return req.Close || resp.Close
	}

	bodyAllowed := bodyAllowedForResponse(req.Method, resp.StatusCode)
	useChunked := bodyAllowed && resp.ContentLength < 0 && req.ProtoAtLeast(1, 1)
	closeConn := req.Close || resp.Close

	hdr := resp.Header.Clone()
	stripHopByHopHeaders(hdr)
	if useChunked {
		hdr.Del("Content-Length")
		hdr.Set("Transfer-Encoding", "chunked")
	} else if bodyAllowed && resp.ContentLength >= 0 {
		hdr.Del("Transfer-Encoding")
		hdr.Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	} else if bodyAllowed {
		// HTTP/1.0 unknown length: delimited by EOF on connection close.
		hdr.Del("Transfer-Encoding")
		hdr.Del("Content-Length")
		closeConn = true
	} else {
		hdr.Del("Transfer-Encoding")
	}
	if closeConn {
		hdr.Set("Connection", "close")
	}

	statusText := resp.Status
	codeStr := strconv.Itoa(resp.StatusCode)
	if strings.HasPrefix(statusText, codeStr) {
		statusText = strings.TrimSpace(statusText[len(codeStr):])
	}
	if statusText == "" {
		statusText = http.StatusText(resp.StatusCode)
	}

	var hb bytes.Buffer
	fmt.Fprintf(&hb, "HTTP/1.1 %03d %s\r\n", resp.StatusCode, statusText)
	_ = hdr.Write(&hb)
	hb.WriteString("\r\n")
	if _, err := conn.Write(hb.Bytes()); err != nil {
		return true
	}

	if !bodyAllowed {
		return closeConn
	}
	if resp.Body == nil {
		if useChunked {
			if _, err := conn.Write([]byte("0\r\n\r\n")); err != nil {
				return true
			}
		}
		return closeConn
	}

	readBuf := make([]byte, streamCopyBufSize)
	var chunkFrame bytes.Buffer
	var written int64
	for {
		n, rerr := resp.Body.Read(readBuf)
		if n > 0 {
			written += int64(n)
			if useChunked {
				chunkFrame.Reset()
				fmt.Fprintf(&chunkFrame, "%x\r\n", n)
				chunkFrame.Write(readBuf[:n])
				chunkFrame.WriteString("\r\n")
				if _, werr := conn.Write(chunkFrame.Bytes()); werr != nil {
					return true
				}
			} else {
				if _, werr := conn.Write(readBuf[:n]); werr != nil {
					return true
				}
			}
		}
		if rerr == io.EOF {
			if useChunked {
				if _, werr := conn.Write([]byte("0\r\n\r\n")); werr != nil {
					return true
				}
			} else if resp.ContentLength >= 0 && written != resp.ContentLength {
				// Upstream ended prematurely relative to Content-Length; close socket so client sees truncation.
				return true
			}
			return closeConn
		}
		if rerr != nil {
			// Upstream read error mid-stream: do NOT emit 0\r\n\r\n; close connection so client detects failure.
			return true
		}
	}
}
