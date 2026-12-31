package mitm

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// CA manages the local root certificate authority and dynamic per-host leaf certificate signing.
// Leaf certificates follow Apple iOS 13+ requirements (<= 398 days validity, SAN extension, ServerAuth EKU).
type CA struct {
	dir         string
	certPath    string
	keyPath     string
	rootCert    *x509.Certificate
	rootKey     *rsa.PrivateKey
	rootPEM     []byte
	fingerprint string

	mu    sync.RWMutex
	cache map[string]*tls.Certificate
}

// LoadOrCreateCA loads an existing root CA from dir or generates a new RSA-2048 CA.
func LoadOrCreateCA(dir string) (*CA, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create ca dir: %w", err)
	}
	ca := &CA{
		dir:      dir,
		certPath: filepath.Join(dir, "ferry-ca.crt"),
		keyPath:  filepath.Join(dir, "ferry-ca.key"),
		cache:    make(map[string]*tls.Certificate),
	}

	if err := ca.load(); err == nil {
		return ca, nil
	}
	if err := ca.generate(); err != nil {
		return nil, err
	}
	return ca, nil
}

func (c *CA) load() error {
	certPEM, err := os.ReadFile(c.certPath)
	if err != nil {
		return err
	}
	keyPEM, err := os.ReadFile(c.keyPath)
	if err != nil {
		return err
	}
	cb, _ := pem.Decode(certPEM)
	if cb == nil {
		return fmt.Errorf("invalid CA cert pem")
	}
	cert, err := x509.ParseCertificate(cb.Bytes)
	if err != nil {
		return err
	}
	kb, _ := pem.Decode(keyPEM)
	if kb == nil {
		return fmt.Errorf("invalid CA key pem")
	}
	key, err := x509.ParsePKCS1PrivateKey(kb.Bytes)
	if err != nil {
		if kAny, err2 := x509.ParsePKCS8PrivateKey(kb.Bytes); err2 == nil {
			if rk, ok := kAny.(*rsa.PrivateKey); ok {
				key = rk
			} else {
				return fmt.Errorf("unsupported CA key type")
			}
		} else {
			return err
		}
	}
	c.rootCert = cert
	c.rootKey = key
	c.rootPEM = certPEM
	c.fingerprint = certFingerprint(cert.Raw)
	return nil
}

func (c *CA) generate() error {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return fmt.Errorf("generate CA RSA key: %w", err)
	}
	serial, err := randSerial()
	if err != nil {
		return err
	}
	now := time.Now().Add(-10 * time.Minute)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   "Ferry Local Root CA",
			Organization: []string{"Ferry"},
			Country:      []string{"CN"},
		},
		NotBefore:             now,
		NotAfter:              now.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            1,
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return fmt.Errorf("create CA certificate: %w", err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		return err
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})

	if err := os.WriteFile(c.certPath, certPEM, 0o644); err != nil {
		return fmt.Errorf("write CA cert: %w", err)
	}
	if err := os.WriteFile(c.keyPath, keyPEM, 0o600); err != nil {
		return fmt.Errorf("write CA key: %w", err)
	}

	c.rootCert = parsed
	c.rootKey = key
	c.rootPEM = certPEM
	c.fingerprint = certFingerprint(der)
	return nil
}

func randSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	n, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return nil, fmt.Errorf("generate serial: %w", err)
	}
	return n, nil
}

func certFingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	h := strings.ToUpper(hex.EncodeToString(sum[:]))
	var b strings.Builder
	for i := 0; i < len(h); i += 2 {
		if i > 0 {
			b.WriteByte(':')
		}
		b.WriteString(h[i : i+2])
	}
	return b.String()
}

func (c *CA) CertPEM() []byte     { return append([]byte(nil), c.rootPEM...) }
func (c *CA) KeyPEM() []byte {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.rootKey == nil {
		return nil
	}
	return pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(c.rootKey)})
}

// ImportPEM replaces the active Root CA with an imported cert/key pair (e.g. reused from Desktop Ferry).
func (c *CA) ImportPEM(certPEM, keyPEM []byte) error {
	cb, _ := pem.Decode(certPEM)
	if cb == nil {
		return fmt.Errorf("无效的 CA 证书 PEM")
	}
	cert, err := x509.ParseCertificate(cb.Bytes)
	if err != nil {
		return fmt.Errorf("解析 CA 证书失败: %w", err)
	}
	kb, _ := pem.Decode(keyPEM)
	if kb == nil {
		return fmt.Errorf("无效的 CA 私钥 PEM")
	}
	key, err := x509.ParsePKCS1PrivateKey(kb.Bytes)
	if err != nil {
		keyAny, err2 := x509.ParsePKCS8PrivateKey(kb.Bytes)
		if err2 != nil {
			return fmt.Errorf("解析 CA 私钥失败: %w", err)
		}
		rsaKey, ok := keyAny.(*rsa.PrivateKey)
		if !ok {
			return fmt.Errorf("CA 私钥必须为 RSA 类型")
		}
		key = rsaKey
	}
	if err := os.WriteFile(c.certPath, certPEM, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(c.keyPath, keyPEM, 0o600); err != nil {
		return err
	}
	c.mu.Lock()
	c.rootCert = cert
	c.rootKey = key
	c.rootPEM = append([]byte(nil), certPEM...)
	c.fingerprint = certFingerprint(cert.Raw)
	c.cache = make(map[string]*tls.Certificate)
	c.mu.Unlock()
	return nil
}
func (c *CA) CertPath() string    { return c.certPath }
func (c *CA) Fingerprint() string { return c.fingerprint }
func (c *CA) NotAfter() int64     { return c.rootCert.NotAfter.Unix() }

// CertForHost returns a cached or newly signed TLS leaf certificate valid for host.
func (c *CA) CertForHost(host string) (*tls.Certificate, error) {
	h := stripPort(host)
	if h == "" {
		return nil, fmt.Errorf("empty host for leaf cert")
	}

	c.mu.RLock()
	if cached, ok := c.cache[h]; ok {
		c.mu.RUnlock()
		return cached, nil
	}
	c.mu.RUnlock()

	c.mu.Lock()
	defer c.mu.Unlock()
	if cached, ok := c.cache[h]; ok {
		return cached, nil
	}

	// Keep cache bounded to avoid unbounded memory growth.
	if len(c.cache) > 512 {
		c.cache = make(map[string]*tls.Certificate, 64)
	}

	leafKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("generate leaf key: %w", err)
	}
	serial, err := randSerial()
	if err != nil {
		return nil, err
	}

	now := time.Now().Add(-5 * time.Minute)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   h,
			Organization: []string{"Ferry MITM"},
		},
		NotBefore:             now,
		NotAfter:              now.AddDate(0, 0, 365), // <= 398 days for iOS 13+ / macOS Catalina+
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}

	if ip := net.ParseIP(h); ip != nil {
		tmpl.IPAddresses = []net.IP{ip}
	} else {
		tmpl.DNSNames = []string{h}
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, c.rootCert, &leafKey.PublicKey, c.rootKey)
	if err != nil {
		return nil, fmt.Errorf("sign leaf cert for %s: %w", h, err)
	}

	tlsCert := &tls.Certificate{
		Certificate: [][]byte{der, c.rootCert.Raw},
		PrivateKey:  leafKey,
	}
	c.cache[h] = tlsCert
	return tlsCert, nil
}

func stripPort(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return strings.Trim(h, "[]")
	}
	return strings.Trim(hostport, "[]")
}
