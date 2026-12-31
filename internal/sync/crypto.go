package sync

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/argon2"
)

const (
	argonTime    = 2
	argonMemory  = 32 * 1024 // 32 MiB (mobile-friendly while strong against offline brute force)
	argonThreads = 2
	argonKeyLen  = 32
)

type encryptedEnvelope struct {
	Version int    `json:"v"`
	KDF     string `json:"kdf"`
	Alg     string `json:"alg"`
	Salt    string `json:"salt"`
	Nonce   string `json:"nonce"`
	Data    string `json:"data"`
}

// EncryptPayload encrypts plaintext with Argon2id + AES-256-GCM into a portable JSON envelope.
func EncryptPayload(plaintext []byte, passphrase string) ([]byte, error) {
	if passphrase == "" {
		return nil, errors.New("端到端加密口令不能为空")
	}
	salt := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}
	key := argon2.IDKey([]byte(passphrase), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}
	sealed := gcm.Seal(nil, nonce, plaintext, []byte("ferry-sync-v1"))
	env := encryptedEnvelope{
		Version: 1,
		KDF:     "argon2id",
		Alg:     "aes-256-gcm",
		Salt:    base64.StdEncoding.EncodeToString(salt),
		Nonce:   base64.StdEncoding.EncodeToString(nonce),
		Data:    base64.StdEncoding.EncodeToString(sealed),
	}
	return json.Marshal(env)
}

// DecryptPayload decrypts a JSON envelope produced by EncryptPayload.
func DecryptPayload(envelopeBytes []byte, passphrase string) ([]byte, error) {
	if passphrase == "" {
		return nil, errors.New("端到端加密口令不能为空")
	}
	var env encryptedEnvelope
	if err := json.Unmarshal(envelopeBytes, &env); err != nil {
		return nil, fmt.Errorf("解析加密包失败: %w", err)
	}
	if env.Version != 1 || env.KDF != "argon2id" || env.Alg != "aes-256-gcm" {
		return nil, fmt.Errorf("不支持的加密格式 (v=%d, kdf=%s, alg=%s)", env.Version, env.KDF, env.Alg)
	}
	salt, err := base64.StdEncoding.DecodeString(env.Salt)
	if err != nil || len(salt) < 8 {
		return nil, errors.New("加密盐值损坏")
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil {
		return nil, errors.New("加密随机数损坏")
	}
	ciphertext, err := base64.StdEncoding.DecodeString(env.Data)
	if err != nil {
		return nil, errors.New("密文数据损坏")
	}
	key := argon2.IDKey([]byte(passphrase), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, errors.New("加密随机数长度无效")
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, []byte("ferry-sync-v1"))
	if err != nil {
		return nil, errors.New("解密失败：同步加密口令不正确或远端文件已损坏")
	}
	return plain, nil
}
