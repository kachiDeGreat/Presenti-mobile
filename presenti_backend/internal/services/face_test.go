package services

import (
	"bytes"
	"testing"

	"presenti/internal/config"
	"presenti/internal/faceinfer"
	"presenti/internal/models"
)

func TestEncryptDecryptEmbeddingRoundTrip(t *testing.T) {
	key := bytes.Repeat([]byte{0x42}, 32)
	plain := EncodeEmbedding([]float32{0.1, -0.2, 0.3, 0.4})

	ciphertext, nonce, err := EncryptEmbedding(key, plain)
	if err != nil {
		t.Fatalf("EncryptEmbedding: %v", err)
	}
	if bytes.Contains(ciphertext, plain) {
		t.Fatal("ciphertext contains plaintext")
	}

	decrypted, err := DecryptEmbedding(key, ciphertext, nonce)
	if err != nil {
		t.Fatalf("DecryptEmbedding: %v", err)
	}
	if !bytes.Equal(decrypted, plain) {
		t.Fatal("decrypted embedding does not match plaintext")
	}

	// A fresh nonce is generated per encryption.
	_, secondNonce, err := EncryptEmbedding(key, plain)
	if err != nil {
		t.Fatalf("EncryptEmbedding second call: %v", err)
	}
	if bytes.Equal(nonce, secondNonce) {
		t.Fatal("nonce was reused")
	}
}

func TestDecryptEmbeddingRejectsTampering(t *testing.T) {
	key := bytes.Repeat([]byte{0x11}, 32)
	ciphertext, nonce, err := EncryptEmbedding(key, []byte("embedding"))
	if err != nil {
		t.Fatalf("EncryptEmbedding: %v", err)
	}
	ciphertext[0] ^= 0xff

	if _, err := DecryptEmbedding(key, ciphertext, nonce); err == nil {
		t.Fatal("expected tampered ciphertext to be rejected")
	}
}

func TestCosineSimilarity(t *testing.T) {
	if got := CosineSimilarity([]float32{1, 0}, []float32{1, 0}); got < 0.9999 {
		t.Fatalf("identical vectors similarity = %v", got)
	}
	if got := CosineSimilarity([]float32{1, 0}, []float32{0, 1}); got > 0.0001 {
		t.Fatalf("orthogonal vectors similarity = %v", got)
	}
	if got := CosineSimilarity([]float32{1}, []float32{1, 2}); got != 0 {
		t.Fatalf("mismatched lengths similarity = %v", got)
	}
}

func TestPickChallengeActions(t *testing.T) {
	vocabulary := make(map[string]bool)
	for _, action := range faceinfer.ChallengeActionVocabulary() {
		vocabulary[action] = true
	}

	seen := make(map[string]int)

	for i := 0; i < 200; i++ {
		actions := pickChallengeActions(challengeActionCount)
		if len(actions) != challengeActionCount {
			t.Fatalf("expected %d actions, got %v", challengeActionCount, actions)
		}

		used := make(map[string]bool)
		for _, action := range actions {
			if action == faceinfer.ActionLookStraight {
				t.Fatalf("look_straight must never be issued: %v", actions)
			}
			if !vocabulary[action] {
				t.Fatalf("action %q is not in the vocabulary", action)
			}
			if used[action] {
				t.Fatalf("duplicate action in challenge: %v", actions)
			}
			used[action] = true
		}

		seen[actions[0]+">"+actions[1]]++
	}

	// With 12 possible ordered pairs, 200 draws should not collapse to one.
	if len(seen) < 6 {
		t.Fatalf("challenge distribution looks broken: %v", seen)
	}
}

func TestEvaluateQualityAndLiveness(t *testing.T) {
	svc := &FaceService{cfg: &config.Config{FaceLivenessThreshold: 0.75}}
	good := &faceinfer.AnalyzeResult{
		OK:           true,
		FaceCountMax: 1,
		Quality:      0.9,
		Liveness:     0.95,
		Embedding:    []float32{1},
	}

	if reason := svc.evaluateQualityAndLiveness(good); reason != "" {
		t.Fatalf("good result rejected: %s", reason)
	}

	multiple := *good
	multiple.FaceCountMax = 2
	if reason := svc.evaluateQualityAndLiveness(&multiple); reason != models.FaceReasonMultipleFaces {
		t.Fatalf("multiple faces reason = %q", reason)
	}

	noFace := *good
	noFace.Embedding = nil
	if reason := svc.evaluateQualityAndLiveness(&noFace); reason != models.FaceReasonNoFace {
		t.Fatalf("no face reason = %q", reason)
	}

	lowQuality := *good
	lowQuality.Quality = 0.2
	if reason := svc.evaluateQualityAndLiveness(&lowQuality); reason != models.FaceReasonLowQuality {
		t.Fatalf("low quality reason = %q", reason)
	}

	spoof := *good
	spoof.Liveness = 0.1
	if reason := svc.evaluateQualityAndLiveness(&spoof); reason != models.FaceReasonLivenessFailed {
		t.Fatalf("liveness reason = %q", reason)
	}
}

func TestPickEnrollChallengeActions(t *testing.T) {
	want := map[string]bool{}
	for _, action := range faceinfer.ChallengeActionVocabulary() {
		want[action] = true
	}

	for i := 0; i < 20; i++ {
		actions := pickChallengeActions(len(want))
		if len(actions) != len(want) {
			t.Fatalf("expected %d actions, got %v", len(want), actions)
		}

		seen := map[string]bool{}
		for _, action := range actions {
			if !want[action] {
				t.Fatalf("action %q is not in the vocabulary", action)
			}
			if seen[action] {
				t.Fatalf("duplicate action in enroll challenge: %v", actions)
			}
			seen[action] = true
		}
	}
}
