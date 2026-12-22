package services

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"math"
)

var ErrFaceCrypto = errors.New("face embedding encryption failed")

// EncryptEmbedding seals a face embedding with AES-256-GCM using a fresh
// 12-byte nonce per write.
func EncryptEmbedding(key, plaintext []byte) (ciphertext []byte, nonce []byte, err error) {
	if len(key) != 32 {
		return nil, nil, ErrFaceCrypto
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, ErrFaceCrypto
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, ErrFaceCrypto
	}

	nonce = make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, nil, ErrFaceCrypto
	}

	ciphertext = gcm.Seal(nil, nonce, plaintext, nil)
	return ciphertext, nonce, nil
}

func DecryptEmbedding(key, ciphertext, nonce []byte) ([]byte, error) {
	if len(key) != 32 {
		return nil, ErrFaceCrypto
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrFaceCrypto
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrFaceCrypto
	}

	if len(nonce) != gcm.NonceSize() {
		return nil, ErrFaceCrypto
	}

	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, ErrFaceCrypto
	}

	return plaintext, nil
}

// EncodeEmbedding serialises a float32 vector in little-endian order.
func EncodeEmbedding(embedding []float32) []byte {
	out := make([]byte, 4*len(embedding))
	for i, value := range embedding {
		binary.LittleEndian.PutUint32(out[i*4:i*4+4], math.Float32bits(value))
	}
	return out
}

func DecodeEmbedding(data []byte) []float32 {
	if len(data)%4 != 0 {
		return nil
	}
	out := make([]float32, len(data)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(data[i*4 : i*4+4]))
	}
	return out
}

// CosineSimilarity returns the cosine similarity between two vectors in
// [-1, 1]. Invalid or zero-length vectors return 0.
func CosineSimilarity(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}

	var dot, normA, normB float64
	for i := range a {
		av := float64(a[i])
		bv := float64(b[i])
		dot += av * bv
		normA += av * av
		normB += bv * bv
	}

	if normA == 0 || normB == 0 {
		return 0
	}

	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}
