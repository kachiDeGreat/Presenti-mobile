//go:build onnx

package faceinfer

import (
	"math"
	"os"
	"testing"
)

func TestLandmarkYaw(t *testing.T) {
	frontal := [5][2]float32{
		{40, 50}, {80, 50}, {60, 70}, {45, 90}, {75, 90},
	}
	if yaw := landmarkYaw(frontal); math.Abs(float64(yaw)) > 0.01 {
		t.Fatalf("frontal yaw = %v", yaw)
	}

	turned := frontal
	turned[2][0] = 75 // nose shifted toward one side
	if yaw := landmarkYaw(turned); yaw <= yawTurnMin {
		t.Fatalf("turned yaw = %v, want > %v", yaw, yawTurnMin)
	}

	mirrored := turned
	mirrored[2][0] = 45
	if yaw := landmarkYaw(mirrored); yaw >= -yawTurnMin {
		t.Fatalf("mirrored turned yaw = %v, want < -%v", yaw, yawTurnMin)
	}
}

func TestNMSAndHelpers(t *testing.T) {
	dets := []detection{
		{x: 0, y: 0, w: 10, h: 10, score: 0.9},
		{x: 1, y: 1, w: 10, h: 10, score: 0.8},
		{x: 50, y: 50, w: 10, h: 10, score: 0.7},
	}
	kept := nmsDetections(dets, 0.3)
	if len(kept) != 2 {
		t.Fatalf("kept %d detections, want 2", len(kept))
	}
	if kept[0].score != 0.9 || kept[1].score != 0.7 {
		t.Fatalf("unexpected kept scores: %+v", kept)
	}

	if got := median([]float64{0.2, 0.9, 0.4}); got != 0.4 {
		t.Fatalf("median = %v", got)
	}
	if got := reflectIndex(-1, 5); got != 1 {
		t.Fatalf("reflectIndex(-1,5) = %d", got)
	}
	if got := reflectIndex(5, 5); got != 3 {
		t.Fatalf("reflectIndex(5,5) = %d", got)
	}
}

// TestONNXEngineImages runs the real models when the model directory and
// runtime library are supplied via environment. It is skipped otherwise.
func TestONNXEngineImages(t *testing.T) {
	lib := os.Getenv("FACE_ONNXRUNTIME_LIB")
	modelsDir := os.Getenv("FACE_MODELS_TEST_DIR")
	if lib == "" || modelsDir == "" {
		t.Skip("FACE_ONNXRUNTIME_LIB and FACE_MODELS_TEST_DIR not set")
	}
	if _, err := NewEngine("onnx", "test", modelsDir, "ffmpeg", 6, lib); err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
}
