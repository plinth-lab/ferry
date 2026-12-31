package connect

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/big"

	"golang.org/x/crypto/pbkdf2"
)

const (
	encMagic       = "FRY1"
	encSaltLen     = 16
	encNonceLen    = 12
	encChunkSize   = 64 * 1024
	encPBKDF2Iters = 60000
	encKeyLen      = 32
	encFlagData    = byte(0)
	encFlagFinal   = byte(1)
)

// GeneratePasscode returns a cryptographically random N-digit transfer passcode.
func GeneratePasscode(digits int) string {
	if digits < 4 {
		digits = 4
	}
	if digits > 8 {
		digits = 8
	}
	max := int64(1)
	for i := 0; i < digits; i++ {
		max *= 10
	}
	n, err := rand.Int(rand.Reader, big.NewInt(max))
	if err != nil {
		return "246810"[:digits]
	}
	return fmt.Sprintf("%0*d", digits, n.Int64())
}

func deriveStreamKey(passcode string, salt []byte) []byte {
	return pbkdf2.Key([]byte(passcode), salt, encPBKDF2Iters, encKeyLen, sha256.New)
}

func chunkNonce(baseNonce []byte, idx uint64) []byte {
	nonce := make([]byte, encNonceLen)
	copy(nonce, baseNonce)
	var idxBuf [8]byte
	binary.BigEndian.PutUint64(idxBuf[:], idx)
	for i := 0; i < 8; i++ {
		nonce[4+i] ^= idxBuf[i]
	}
	return nonce
}

func chunkAAD(flag byte, idx uint64) []byte {
	var aad [13]byte
	copy(aad[0:4], encMagic)
	aad[4] = flag
	binary.BigEndian.PutUint64(aad[5:13], idx)
	return aad[:]
}

// EncryptStream encrypts plaintext from r into w using chunked AES-256-GCM derived from passcode.
func EncryptStream(r io.Reader, w io.Writer, passcode string) error {
	if passcode == "" {
		return errors.New("加密传输需要提供提取码")
	}
	salt := make([]byte, encSaltLen)
	baseNonce := make([]byte, encNonceLen)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return err
	}
	if _, err := io.ReadFull(rand.Reader, baseNonce); err != nil {
		return err
	}

	key := deriveStreamKey(passcode, salt)
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}

	// Write 36-byte header: magic(4) + salt(16) + baseNonce(12) + chunkSize(4)
	var hdr [36]byte
	copy(hdr[0:4], encMagic)
	copy(hdr[4:20], salt)
	copy(hdr[20:32], baseNonce)
	binary.BigEndian.PutUint32(hdr[32:36], encChunkSize)
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}

	buf := make([]byte, encChunkSize)
	var chunkIdx uint64
	var frameHdr [5]byte

	for {
		n, readErr := io.ReadFull(r, buf)
		if n > 0 {
			isFinal := readErr == io.EOF || readErr == io.ErrUnexpectedEOF
			flag := encFlagData
			if isFinal {
				flag = encFlagFinal
			}
			ct := gcm.Seal(nil, chunkNonce(baseNonce, chunkIdx), buf[:n], chunkAAD(flag, chunkIdx))
			frameHdr[0] = flag
			binary.BigEndian.PutUint32(frameHdr[1:5], uint32(len(ct)))
			if _, err := w.Write(frameHdr[:]); err != nil {
				return err
			}
			if _, err := w.Write(ct); err != nil {
				return err
			}
			chunkIdx++
			if isFinal {
				return nil
			}
		}
		if readErr == io.EOF {
			// Empty file or exact multiple of chunk size: emit authenticated final empty frame
			ct := gcm.Seal(nil, chunkNonce(baseNonce, chunkIdx), nil, chunkAAD(encFlagFinal, chunkIdx))
			frameHdr[0] = encFlagFinal
			binary.BigEndian.PutUint32(frameHdr[1:5], uint32(len(ct)))
			if _, err := w.Write(frameHdr[:]); err != nil {
				return err
			}
			if _, err := w.Write(ct); err != nil {
				return err
			}
			return nil
		}
		if readErr != nil && readErr != io.ErrUnexpectedEOF {
			return readErr
		}
	}
}

// DecryptStream decrypts a FRY1 encrypted stream from r into w using passcode, returning plaintext bytes written.
func DecryptStream(r io.Reader, w io.Writer, passcode string, maxPlainBytes int64) (int64, error) {
	if passcode == "" {
		return 0, errors.New("缺少解密提取码")
	}
	var hdr [36]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, errors.New("加密文件头损坏或不完整")
	}
	if string(hdr[0:4]) != encMagic {
		return 0, errors.New("不支持的加密传输格式")
	}
	salt := hdr[4:20]
	baseNonce := hdr[20:32]
	chunkSize := binary.BigEndian.Uint32(hdr[32:36])
	if chunkSize == 0 || chunkSize > 4*1024*1024 {
		return 0, errors.New("加密分块参数异常")
	}

	key := deriveStreamKey(passcode, salt)
	block, err := aes.NewCipher(key)
	if err != nil {
		return 0, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return 0, err
	}

	var chunkIdx uint64
	var totalPlain int64
	var frameHdr [5]byte
	maxCipherChunk := int(chunkSize) + gcm.Overhead()

	for {
		if _, err := io.ReadFull(r, frameHdr[:]); err != nil {
			return totalPlain, errors.New("加密数据流意外中断")
		}
		flag := frameHdr[0]
		cLen := int(binary.BigEndian.Uint32(frameHdr[1:5]))
		if cLen < gcm.Overhead() || cLen > maxCipherChunk {
			return totalPlain, errors.New("加密帧长度异常")
		}
		ct := make([]byte, cLen)
		if _, err := io.ReadFull(r, ct); err != nil {
			return totalPlain, errors.New("加密分块读取不完整")
		}
		pt, err := gcm.Open(nil, chunkNonce(baseNonce, chunkIdx), ct, chunkAAD(flag, chunkIdx))
		if err != nil {
			return totalPlain, errors.New("提取码错误或文件被篡改，解密失败")
		}
		if len(pt) > 0 {
			totalPlain += int64(len(pt))
			if maxPlainBytes > 0 && totalPlain > maxPlainBytes {
				return totalPlain, errors.New("文件超过大小限制")
			}
			if _, err := w.Write(pt); err != nil {
				return totalPlain, err
			}
		}
		chunkIdx++
		if flag == encFlagFinal {
			return totalPlain, nil
		}
	}
}
