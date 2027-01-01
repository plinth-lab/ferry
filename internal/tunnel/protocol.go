package tunnel

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"ferry/internal/config"
)

const (
	ProtocolMagic     = "FRT1"
	ProtocolVersion   = 1
	FrameHeaderSize   = 9
	MaxFramePayload   = 64 * 1024
	MaxDataChunkSize  = 32 * 1024
	AuthClockSkewSecs = 300
)

const (
	FrameAuth        uint8 = 0x01
	FrameAuthResp    uint8 = 0x02
	FramePing        uint8 = 0x03
	FramePong        uint8 = 0x04
	FrameOpen        uint8 = 0x05
	FrameOpenAck     uint8 = 0x06
	FrameData        uint8 = 0x07
	FrameClose       uint8 = 0x08
	FrameReset       uint8 = 0x09
	FrameWindow      uint8 = 0x0A
	FrameSyncTunnels uint8 = 0x0B
	FrameSyncAck     uint8 = 0x0C
)

// Frame is a single multiplexed binary frame on the control connection.
type Frame struct {
	Type     uint8
	StreamID uint32
	Payload  []byte
}

func WriteFrame(w io.Writer, f Frame) error {
	if len(f.Payload) > MaxFramePayload {
		return fmt.Errorf("frame payload too large: %d > %d", len(f.Payload), MaxFramePayload)
	}
	var hdr [FrameHeaderSize]byte
	hdr[0] = f.Type
	binary.BigEndian.PutUint32(hdr[1:5], f.StreamID)
	binary.BigEndian.PutUint32(hdr[5:9], uint32(len(f.Payload)))
	if err := writeAll(w, hdr[:]); err != nil {
		return err
	}
	if len(f.Payload) > 0 {
		return writeAll(w, f.Payload)
	}
	return nil
}

func ReadFrame(r io.Reader) (Frame, error) {
	var hdr [FrameHeaderSize]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return Frame{}, err
	}
	f := Frame{
		Type:     hdr[0],
		StreamID: binary.BigEndian.Uint32(hdr[1:5]),
	}
	n := binary.BigEndian.Uint32(hdr[5:9])
	if n > MaxFramePayload {
		return Frame{}, fmt.Errorf("incoming frame payload exceeds limit: %d", n)
	}
	if n > 0 {
		f.Payload = make([]byte, n)
		if _, err := io.ReadFull(r, f.Payload); err != nil {
			return Frame{}, err
		}
	}
	return f, nil
}

func writeAll(w io.Writer, b []byte) error {
	for len(b) > 0 {
		n, err := w.Write(b)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		b = b[n:]
	}
	return nil
}

// TunnelSpec is sent by a client to register one HTTP or TCP tunnel on ferry-relay.
type TunnelSpec struct {
	ID         string `json:"id"`
	Name       string `json:"name,omitempty"`
	Protocol   string `json:"protocol"` // "http" | "tcp"
	Subdomain  string `json:"subdomain,omitempty"`
	RemotePort int    `json:"remote_port,omitempty"`
}

// AuthRequest authenticates a Ferry client session via HMAC-SHA256 (never sends raw token).
type AuthRequest struct {
	Version    int          `json:"version"`
	DeviceID   string       `json:"device_id"`
	DeviceName string       `json:"device_name,omitempty"`
	Timestamp  int64        `json:"timestamp"`
	Nonce      string       `json:"nonce"`
	Signature  string       `json:"signature"`
	Tunnels    []TunnelSpec `json:"tunnels,omitempty"`
}

// TunnelBinding reports the live public endpoint assigned by ferry-relay for one tunnel.
type TunnelBinding struct {
	TunnelID   string `json:"tunnel_id"`
	Protocol   string `json:"protocol"`
	Status     string `json:"status"` // "active" | "error"
	PublicURL  string `json:"public_url,omitempty"`
	PublicAddr string `json:"public_addr,omitempty"`
	RemotePort int    `json:"remote_port,omitempty"`
	Subdomain  string `json:"subdomain,omitempty"`
	Error      string `json:"error,omitempty"`
}

// AuthResponse is returned by ferry-relay after verifying AuthRequest.
type AuthResponse struct {
	OK         bool            `json:"ok"`
	Error      string          `json:"error,omitempty"`
	SessionID  string          `json:"session_id,omitempty"`
	BaseDomain string          `json:"base_domain,omitempty"`
	HTTPPort   int             `json:"http_port,omitempty"`
	Bindings   []TunnelBinding `json:"bindings,omitempty"`
}

// SyncTunnelsRequest dynamically reconciles tunnels on an active session.
type SyncTunnelsRequest struct {
	Tunnels []TunnelSpec `json:"tunnels"`
}

// SyncTunnelsResponse returns updated bindings after a dynamic tunnel sync.
type SyncTunnelsResponse struct {
	OK       bool            `json:"ok"`
	Error    string          `json:"error,omitempty"`
	Bindings []TunnelBinding `json:"bindings,omitempty"`
}

// OpenPayload is sent from ferry-relay to client when an external visitor connects.
type OpenPayload struct {
	TunnelID   string `json:"tunnel_id"`
	Protocol   string `json:"protocol"`
	RemoteAddr string `json:"remote_addr,omitempty"`
	Host       string `json:"host,omitempty"`
}

// OpenAckPayload is sent by the client after dialing the target local service.
type OpenAckPayload struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// TunnelsDigest computes a canonical SHA-256 hex digest of requested TunnelSpecs so the
// handshake HMAC authenticates the exact requested tunnel bindings against tampering.
func TunnelsDigest(tunnels []TunnelSpec) string {
	if len(tunnels) == 0 {
		return "-"
	}
	h := sha256.New()
	for _, t := range tunnels {
		fmt.Fprintf(h, "%s|%s|%s|%d\n",
			strings.TrimSpace(t.ID),
			strings.ToLower(strings.TrimSpace(t.Protocol)),
			strings.ToLower(strings.TrimSpace(t.Subdomain)),
			t.RemotePort,
		)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// SignAuth computes HMAC-SHA256(token, "FRT1|deviceID|timestamp|nonce|tunnelsDigest").
func SignAuth(token, deviceID string, ts int64, nonce string, tunnels ...TunnelSpec) string {
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte(fmt.Sprintf("%s|%s|%d|%s|%s", ProtocolMagic, deviceID, ts, nonce, TunnelsDigest(tunnels))))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyAuth validates timestamp skew and constant-time HMAC signature (covering tunnel specs).
func VerifyAuth(token string, req AuthRequest, now time.Time) error {
	if strings.TrimSpace(token) == "" {
		return errors.New("relay token is not configured")
	}
	if req.Version != ProtocolVersion {
		return fmt.Errorf("unsupported tunnel protocol version %d", req.Version)
	}
	if strings.TrimSpace(req.DeviceID) == "" || strings.TrimSpace(req.Nonce) == "" {
		return errors.New("missing device_id or nonce")
	}
	skew := now.Unix() - req.Timestamp
	if skew < 0 {
		skew = -skew
	}
	if skew > AuthClockSkewSecs {
		return fmt.Errorf("auth timestamp expired (skew=%ds)", skew)
	}
	expected := SignAuth(token, req.DeviceID, req.Timestamp, req.Nonce, req.Tunnels...)
	gotBytes, err := hex.DecodeString(strings.TrimSpace(req.Signature))
	if err != nil {
		return errors.New("invalid auth signature encoding")
	}
	expBytes, _ := hex.DecodeString(expected)
	if !hmac.Equal(gotBytes, expBytes) {
		return errors.New("invalid tunnel token")
	}
	return nil
}

func RandomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func NewTunnelRuleID() string {
	return "tun-" + RandomHex(4)
}

// NormalizeLocalAddr normalizes "3000" or ":3000" into "127.0.0.1:3000" and validates host:port.
func NormalizeLocalAddr(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("本地目标地址不能为空（例如 127.0.0.1:3000）")
	}
	if p, err := strconv.Atoi(s); err == nil {
		if p < 1 || p > 65535 {
			return "", fmt.Errorf("本地端口号无效: %d", p)
		}
		return fmt.Sprintf("127.0.0.1:%d", p), nil
	}
	if strings.HasPrefix(s, ":") {
		s = "127.0.0.1" + s
	}
	host, portStr, err := net.SplitHostPort(s)
	if err != nil {
		return "", fmt.Errorf("本地目标地址格式无效 %q（需为 host:port 或端口号）", raw)
	}
	p, err := strconv.Atoi(portStr)
	if err != nil || p < 1 || p > 65535 {
		return "", fmt.Errorf("本地端口号无效: %q", portStr)
	}
	host = strings.TrimSpace(host)
	if host == "" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, strconv.Itoa(p)), nil
}

// IsLoopbackLocalAddr returns true only when addr targets local loopback (127.0.0.0/8, ::1, localhost).
func IsLoopbackLocalAddr(addr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false
	}
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// NormalizeSubdomain validates DNS-safe subdomain labels for HTTP tunnels.
func NormalizeSubdomain(raw string) (string, error) {
	s := strings.ToLower(strings.Trim(strings.TrimSpace(raw), "."))
	if s == "" {
		return "", errors.New("HTTP 隧道子域名不能为空（例如 api 或 demo）")
	}
	if len(s) > 63 {
		return "", errors.New("子域名长度不能超过 63 字符")
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-'
		if !ok {
			return "", fmt.Errorf("子域名仅支持小写字母、数字和连字符（非法字符 %q）", c)
		}
	}
	if s[0] == '-' || s[len(s)-1] == '-' {
		return "", errors.New("子域名不能以连字符开头或结尾")
	}
	return s, nil
}

// ValidateTunnelRule validates and normalizes a TunnelRule before persisting.
func ValidateTunnelRule(r config.TunnelRule) (config.TunnelRule, error) {
	out := r
	out.ID = strings.TrimSpace(out.ID)
	if out.ID == "" {
		out.ID = NewTunnelRuleID()
	}
	out.Name = strings.TrimSpace(out.Name)
	out.Protocol = strings.ToLower(strings.TrimSpace(out.Protocol))
	if out.Protocol == "" {
		out.Protocol = "http"
	}
	if out.Protocol != "http" && out.Protocol != "tcp" {
		return out, fmt.Errorf("隧道协议仅支持 http 或 tcp（收到 %q）", out.Protocol)
	}
	addr, err := NormalizeLocalAddr(out.LocalAddr)
	if err != nil {
		return out, err
	}
	if !IsLoopbackLocalAddr(addr) && !out.AllowNonLoopback {
		return out, fmt.Errorf("出于安全默认仅允许转发本机回环地址（127.0.0.1 / ::1 / localhost）；若确需转发 %s 请显式开启「允许非回环目标」", addr)
	}
	out.LocalAddr = addr
	out.HostHeader = strings.TrimSpace(out.HostHeader)

	if out.Protocol == "http" {
		sub, err := NormalizeSubdomain(out.Subdomain)
		if err != nil {
			return out, err
		}
		out.Subdomain = sub
		out.RemotePort = 0
		if out.Name == "" {
			out.Name = sub
		}
	} else {
		if out.RemotePort < 0 || out.RemotePort > 65535 {
			return out, fmt.Errorf("远端 TCP 端口需在 0-65535 之间（0 表示自动分配）")
		}
		out.Subdomain = ""
		out.HostHeader = ""
		if out.Name == "" {
			if out.RemotePort > 0 {
				out.Name = fmt.Sprintf("tcp-%d", out.RemotePort)
			} else {
				out.Name = "tcp-" + out.ID
			}
		}
	}
	return out, nil
}

func marshalJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
