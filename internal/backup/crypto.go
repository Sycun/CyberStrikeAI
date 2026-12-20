package backup

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	EncryptedFileExt    = ".csai-backup"
	MinPassphraseLength = 8

	encryptedMagic       = "CSAIBKP1"
	encryptedHeaderBytes = 8 + 16 + 4 + 4 + 1 + 4 + 8 // 45 bytes
	kdfSaltBytes         = 16
	noncePrefixBytes     = 8

	defaultArgon2Time    uint32 = 3
	defaultArgon2MemKiB  uint32 = 64 * 1024
	defaultArgon2Threads uint8  = 4
	defaultChunkSize     uint32 = 64 * 1024

	minArgon2Time    uint32 = 1
	maxArgon2Time    uint32 = 16
	minArgon2MemKiB  uint32 = 8 * 1024
	maxArgon2MemKiB  uint32 = 512 * 1024
	minArgon2Threads uint8  = 1
	maxArgon2Threads uint8  = 16
	minChunkSize     uint32 = 4 * 1024
	maxChunkSize     uint32 = 4 * 1024 * 1024
)

// ValidatePassphrase enforces a minimum passphrase length for encrypted backups.
func ValidatePassphrase(passphrase string) error {
	if len(strings.TrimSpace(passphrase)) < MinPassphraseLength {
		return fmt.Errorf("backup encryption passphrase must contain at least %d non-whitespace characters", MinPassphraseLength)
	}
	return nil
}

// IsEncryptedArchive reports whether the leading bytes match the CSAI encrypted backup header.
func IsEncryptedArchive(head []byte) bool {
	return len(head) >= len(encryptedMagic) && string(head[:len(encryptedMagic)]) == encryptedMagic
}

type encryptedHeader struct {
	salt        [kdfSaltBytes]byte
	argonTime   uint32
	argonMemKiB uint32
	argonThread uint8
	chunkSize   uint32
	noncePrefix [noncePrefixBytes]byte
}

func (h encryptedHeader) marshal() []byte {
	buf := make([]byte, encryptedHeaderBytes)
	copy(buf[0:8], encryptedMagic)
	copy(buf[8:24], h.salt[:])
	binary.BigEndian.PutUint32(buf[24:28], h.argonTime)
	binary.BigEndian.PutUint32(buf[28:32], h.argonMemKiB)
	buf[32] = h.argonThread
	binary.BigEndian.PutUint32(buf[33:37], h.chunkSize)
	copy(buf[37:45], h.noncePrefix[:])
	return buf
}

func parseEncryptedHeader(buf []byte) (encryptedHeader, error) {
	var h encryptedHeader
	if len(buf) != encryptedHeaderBytes || !IsEncryptedArchive(buf) {
		return h, errors.New("not a valid encrypted backup archive")
	}
	copy(h.salt[:], buf[8:24])
	h.argonTime = binary.BigEndian.Uint32(buf[24:28])
	h.argonMemKiB = binary.BigEndian.Uint32(buf[28:32])
	h.argonThread = buf[32]
	h.chunkSize = binary.BigEndian.Uint32(buf[33:37])
	copy(h.noncePrefix[:], buf[37:45])
	if h.argonTime < minArgon2Time || h.argonTime > maxArgon2Time ||
		h.argonMemKiB < minArgon2MemKiB || h.argonMemKiB > maxArgon2MemKiB ||
		h.argonThread < minArgon2Threads || h.argonThread > maxArgon2Threads ||
		h.chunkSize < minChunkSize || h.chunkSize > maxChunkSize {
		return h, errors.New("invalid encrypted backup header parameters")
	}
	return h, nil
}

func buildChunkNonce(prefix [noncePrefixBytes]byte, seq uint32) []byte {
	nonce := make([]byte, 12)
	copy(nonce[0:8], prefix[:])
	binary.BigEndian.PutUint32(nonce[8:12], seq)
	return nonce
}

func buildChunkAAD(headerBytes []byte, seq uint32, final byte) []byte {
	aad := make([]byte, len(headerBytes)+5)
	copy(aad, headerBytes)
	binary.BigEndian.PutUint32(aad[len(headerBytes):len(headerBytes)+4], seq)
	aad[len(headerBytes)+4] = final
	return aad
}

type encryptingWriter struct {
	dst         io.Writer
	gcm         cipher.AEAD
	headerBytes []byte
	noncePrefix [noncePrefixBytes]byte
	chunkSize   int
	buf         []byte
	seq         uint32
	closed      bool
}

// NewEncryptingWriter creates a streaming AES-256-GCM writer keyed via Argon2id.
func NewEncryptingWriter(dst io.Writer, passphrase string) (io.WriteCloser, error) {
	return newEncryptingWriterWithParams(dst, passphrase, defaultArgon2Time, defaultArgon2MemKiB, defaultArgon2Threads, defaultChunkSize)
}

func newEncryptingWriterWithParams(dst io.Writer, passphrase string, argonTime, argonMemKiB uint32, argonThreads uint8, chunkSize uint32) (io.WriteCloser, error) {
	if err := ValidatePassphrase(passphrase); err != nil {
		return nil, err
	}
	hdr := encryptedHeader{
		argonTime:   argonTime,
		argonMemKiB: argonMemKiB,
		argonThread: argonThreads,
		chunkSize:   chunkSize,
	}
	if _, err := io.ReadFull(rand.Reader, hdr.salt[:]); err != nil {
		return nil, err
	}
	if _, err := io.ReadFull(rand.Reader, hdr.noncePrefix[:]); err != nil {
		return nil, err
	}
	key := argon2.IDKey([]byte(passphrase), hdr.salt[:], hdr.argonTime, hdr.argonMemKiB, hdr.argonThread, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	headerBytes := hdr.marshal()
	if _, err := dst.Write(headerBytes); err != nil {
		return nil, err
	}
	return &encryptingWriter{
		dst:         dst,
		gcm:         gcm,
		headerBytes: headerBytes,
		noncePrefix: hdr.noncePrefix,
		chunkSize:   int(hdr.chunkSize),
		buf:         make([]byte, 0, hdr.chunkSize),
	}, nil
}

func (w *encryptingWriter) Write(p []byte) (int, error) {
	if w.closed {
		return 0, errors.New("encrypted backup writer already closed")
	}
	total := len(p)
	for len(p) > 0 {
		space := w.chunkSize - len(w.buf)
		n := len(p)
		if n > space {
			n = space
		}
		w.buf = append(w.buf, p[:n]...)
		p = p[n:]
		if len(w.buf) == w.chunkSize {
			if err := w.flushChunk(false); err != nil {
				return total - len(p), err
			}
		}
	}
	return total, nil
}

func (w *encryptingWriter) flushChunk(final bool) error {
	if !final && w.seq == math.MaxUint32 {
		return errors.New("encrypted backup exceeds maximum chunk count")
	}
	finalFlag := byte(0)
	if final {
		finalFlag = 1
	}
	nonce := buildChunkNonce(w.noncePrefix, w.seq)
	aad := buildChunkAAD(w.headerBytes, w.seq, finalFlag)
	sealed := w.gcm.Seal(nil, nonce, w.buf, aad)
	var frame [5]byte
	binary.BigEndian.PutUint32(frame[0:4], uint32(len(sealed)))
	frame[4] = finalFlag
	if _, err := w.dst.Write(frame[:]); err != nil {
		return err
	}
	if _, err := w.dst.Write(sealed); err != nil {
		return err
	}
	w.buf = w.buf[:0]
	if !final {
		w.seq++
	}
	return nil
}

func (w *encryptingWriter) Close() error {
	if w.closed {
		return nil
	}
	w.closed = true
	return w.flushChunk(true)
}

type decryptingReader struct {
	src         io.Reader
	gcm         cipher.AEAD
	headerBytes []byte
	noncePrefix [noncePrefixBytes]byte
	chunkSize   int
	pending     []byte
	seq         uint32
	done        bool
}

// NewDecryptingReader opens a streaming AES-256-GCM backup archive with the supplied passphrase.
func NewDecryptingReader(src io.Reader, passphrase string) (io.Reader, error) {
	if strings.TrimSpace(passphrase) == "" {
		return nil, errors.New("a backup decryption passphrase is required")
	}
	headerBytes := make([]byte, encryptedHeaderBytes)
	if _, err := io.ReadFull(src, headerBytes); err != nil {
		return nil, errors.New("failed to read encrypted backup header (archive is empty or corrupted)")
	}
	hdr, err := parseEncryptedHeader(headerBytes)
	if err != nil {
		return nil, err
	}
	key := argon2.IDKey([]byte(passphrase), hdr.salt[:], hdr.argonTime, hdr.argonMemKiB, hdr.argonThread, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &decryptingReader{
		src:         src,
		gcm:         gcm,
		headerBytes: headerBytes,
		noncePrefix: hdr.noncePrefix,
		chunkSize:   int(hdr.chunkSize),
	}, nil
}

func (r *decryptingReader) Read(p []byte) (int, error) {
	for len(r.pending) == 0 {
		if r.done {
			return 0, io.EOF
		}
		var frame [5]byte
		if _, err := io.ReadFull(r.src, frame[:]); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return 0, errors.New("encrypted backup is incomplete or truncated")
			}
			return 0, err
		}
		ctLen := int(binary.BigEndian.Uint32(frame[0:4]))
		finalFlag := frame[4]
		if finalFlag != 0 && finalFlag != 1 {
			return 0, errors.New("invalid encrypted backup chunk flag")
		}
		maxCT := r.chunkSize + r.gcm.Overhead()
		if ctLen < r.gcm.Overhead() || ctLen > maxCT {
			return 0, errors.New("invalid encrypted backup chunk length")
		}
		ct := make([]byte, ctLen)
		if _, err := io.ReadFull(r.src, ct); err != nil {
			return 0, errors.New("encrypted backup is incomplete or truncated")
		}
		nonce := buildChunkNonce(r.noncePrefix, r.seq)
		aad := buildChunkAAD(r.headerBytes, r.seq, finalFlag)
		plain, err := r.gcm.Open(nil, nonce, ct, aad)
		if err != nil {
			if r.seq == 0 {
				return 0, errors.New("incorrect backup passphrase or corrupted archive")
			}
			return 0, errors.New("encrypted backup verification failed (contents may have been tampered with)")
		}
		if finalFlag == 1 {
			var extra [1]byte
			n, err := r.src.Read(extra[:])
			if n > 0 || (err != nil && !errors.Is(err, io.EOF)) {
				return 0, errors.New("encrypted backup has trailing data after the end")
			}
			r.done = true
		} else {
			if r.seq == math.MaxUint32 {
				return 0, errors.New("encrypted backup chunk sequence overflow")
			}
			r.seq++
		}
		r.pending = plain
	}
	n := copy(p, r.pending)
	r.pending = r.pending[n:]
	return n, nil
}
