package tasks

import (
	"context"
	"encoding/json"
	"fmt"

	"presenti/internal/models"

	"github.com/hibiken/asynq"
)

// FaceJobProcessor is implemented by the face service; kept as an interface so
// the tasks package does not import services (services imports tasks).
type FaceJobProcessor interface {
	ProcessVerification(ctx context.Context, verificationID string) error
	FailVerification(ctx context.Context, verificationID string, reason string) error
}

type FaceHandler struct {
	processor FaceJobProcessor
}

func NewFaceHandler(processor FaceJobProcessor) *FaceHandler {
	return &FaceHandler{processor: processor}
}

func (h *FaceHandler) HandleAnalyze(ctx context.Context, task *asynq.Task) error {
	var payload FaceAnalyzePayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		return fmt.Errorf("decode face analyze payload: %w", err)
	}

	if payload.VerificationID == "" {
		return fmt.Errorf("missing verification id")
	}

	err := h.processor.ProcessVerification(ctx, payload.VerificationID)
	if err == nil {
		return nil
	}

	// Exhausted retries: mark the row as failed so pollers get a terminal state.
	retryCount, _ := asynq.GetRetryCount(ctx)
	maxRetry, hasMax := asynq.GetMaxRetry(ctx)
	if hasMax && retryCount >= maxRetry {
		if failErr := h.processor.FailVerification(
			ctx,
			payload.VerificationID,
			models.FaceReasonInferenceFailed,
		); failErr != nil {
			return fmt.Errorf("process face: %w; mark failed: %v", err, failErr)
		}
	}

	return err
}
