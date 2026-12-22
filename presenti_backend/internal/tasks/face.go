package tasks

import (
	"encoding/json"

	"github.com/hibiken/asynq"
)

func NewFaceAnalyzeTask(verificationID string) (*asynq.Task, error) {
	payload, err := json.Marshal(FaceAnalyzePayload{VerificationID: verificationID})
	if err != nil {
		return nil, err
	}

	return asynq.NewTask(TypeFaceAnalyze, payload), nil
}
