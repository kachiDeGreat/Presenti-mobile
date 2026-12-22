package faceinfer

import (
	"context"
	"math"
	"testing"
)

func TestDevEngineReturnsCompleteResult(t *testing.T) {
	engine := &DevEngine{}
	result, err := engine.AnalyzeVideo(context.Background(), "/nonexistent/video.mp4")
	if err != nil {
		t.Fatalf("AnalyzeVideo: %v", err)
	}

	if !result.OK || result.FaceCountMax != 1 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if len(result.Embedding) == 0 {
		t.Fatal("expected an embedding")
	}
	if result.Liveness < 0.9 {
		t.Fatalf("dev liveness = %v", result.Liveness)
	}

	required := []string{
		ActionLookStraight,
		ActionLookLeft,
		ActionLookRight,
		ActionLookUp,
		ActionLookDown,
	}
	seen := make(map[string]bool, len(result.ActionsDetected))
	for _, action := range result.ActionsDetected {
		seen[action] = true
	}
	for _, action := range required {
		if !seen[action] {
			t.Fatalf("dev engine did not report action %q", action)
		}
	}

	if len(result.Poses) == 0 || result.Poses[0] != ActionLookStraight {
		t.Fatalf("dev poses must begin with %q, got %v", ActionLookStraight, result.Poses)
	}

	// The dev timeline must satisfy every ordered pair drawn from the
	// vocabulary so smoke runs work regardless of the random challenge.
	vocab := ChallengeActionVocabulary()
	for _, first := range vocab {
		for _, second := range vocab {
			if first == second {
				continue
			}

			if !ChallengeSatisfied([]string{first, second}, result.Poses) {
				t.Fatalf("dev timeline does not satisfy [%s, %s]", first, second)
			}
		}
	}
}

func TestNewEngineRejectsUnknownKind(t *testing.T) {
	if _, err := NewEngine("bogus", "", "", "", 0, ""); err == nil {
		t.Fatal("expected an error for an unknown engine kind")
	}
}

func rotateLandmarks(lm [5][2]float32, degrees float64) [5][2]float32 {
	rad := degrees * math.Pi / 180
	cosA, sinA := float32(math.Cos(rad)), float32(math.Sin(rad))

	var out [5][2]float32
	for i := range lm {
		out[i][0] = lm[i][0]*cosA - lm[i][1]*sinA
		out[i][1] = lm[i][0]*sinA + lm[i][1]*cosA
	}
	return out
}

func TestLandmarkPitch(t *testing.T) {
	if pitch := landmarkPitch(sfaceDstLandmarks); math.Abs(float64(pitch)) > 0.01 {
		t.Fatalf("template pitch = %v, want ~0", pitch)
	}

	lookUp := sfaceDstLandmarks
	lookUp[2][1] -= 8 // nose tip moves toward the eye line
	if pitch := landmarkPitch(lookUp); pitch >= -pitchTurnMin {
		t.Fatalf("look-up pitch = %v, want <= -%v", pitch, pitchTurnMin)
	}

	lookDown := sfaceDstLandmarks
	lookDown[2][1] += 8
	if pitch := landmarkPitch(lookDown); pitch <= pitchTurnMin {
		t.Fatalf("look-down pitch = %v, want >= %v", pitch, pitchTurnMin)
	}

	// Roll must not masquerade as pitch or yaw.
	rolled := rotateLandmarks(sfaceDstLandmarks, 20)
	if pitch := landmarkPitch(rolled); math.Abs(float64(pitch)) > 0.02 {
		t.Fatalf("rolled pitch = %v, want ~0", pitch)
	}
	if yaw := landmarkYaw(rolled); math.Abs(float64(yaw)) > 0.02 {
		t.Fatalf("rolled yaw = %v, want ~0", yaw)
	}
}

func TestClassifyDelta(t *testing.T) {
	cases := []struct {
		dy, dp float32
		want   string
	}{
		{0, 0, ActionLookStraight},
		{0, 0.045, ActionLookStraight},
		{0, -0.045, ActionLookStraight},
		{-0.2, 0, ActionLookLeft},
		{0.2, 0, ActionLookRight},
		{0, -0.2, ActionLookUp},
		{0, 0.2, ActionLookDown},
		{0.12, 0, ""},               // yaw dead band between straight and turn
		{-0.12, 0, ""},              // yaw dead band
		{0.2, 0.2, ActionLookRight}, // clear turn: yaw wins over noisy pitch
		{0.2, -0.2, ActionLookRight},
		{0.865, 0.772, ActionLookRight}, // profile frame: landmark pitch noise
		{-0.35, 0.21, ActionLookLeft},
		{0, 0.048, ""},  // pitch dead band 0.045-0.05
		{0, -0.048, ""}, // pitch dead band
		{0, 0.06, ActionLookDown},
		{0, -0.06, ActionLookUp},
		{0.08, 0.06, ActionLookDown}, // small yaw does not block a pitch turn
	}

	for _, tc := range cases {
		if got := classifyDelta(tc.dy, tc.dp); got != tc.want {
			t.Errorf("classifyDelta(%v, %v) = %q, want %q", tc.dy, tc.dp, got, tc.want)
		}
	}
}

func TestEstimateBaseline(t *testing.T) {
	// Fewer than baselineMinFrames near-frontal frames: fall back to template.
	if y, p := EstimateBaseline([]float32{0.04, 0.05}, []float32{0.06, 0.07}); y != 0 || p != 0 {
		t.Fatalf("short baseline = (%v, %v), want (0, 0)", y, p)
	}

	// Median of near-frontal candidates; excursions are ignored.
	yaw := []float32{0.03, 0.04, 0.02, -0.20, 0.03}
	pitch := []float32{0.06, 0.07, 0.05, 0.06, -0.25}
	y, p := EstimateBaseline(yaw, pitch)
	if math.Abs(float64(y-0.03)) > 1e-6 || math.Abs(float64(p-0.06)) > 1e-6 {
		t.Fatalf("baseline = (%v, %v), want (0.03, 0.06)", y, p)
	}
}

// TestClassifyTimelineOnRecordedClip uses the frame measurements from the
// down-then-up verification clip. Its neutral pitch sits ~+0.03 above the
// template, which is why classification is relative to the per-video baseline.
func TestClassifyTimelineOnRecordedClip(t *testing.T) {
	yaw := []float32{0.044, 0.091, 0.056, 0.043, 0.044, 0.071, 0.036, 0.011, 0.041}
	pitch := []float32{0.069, 0.107, 0.097, 0.070, -0.080, -0.210, -0.089, -0.033, 0.032}

	baseYaw, basePitch := EstimateBaseline(yaw, pitch)
	if math.Abs(float64(basePitch-0.032)) > 1e-4 {
		t.Fatalf("basePitch = %v, want ~0.032", basePitch)
	}
	if math.Abs(float64(baseYaw-0.043)) > 1e-4 {
		t.Fatalf("baseYaw = %v, want ~0.043", baseYaw)
	}

	poses := ClassifyTimeline(yaw, pitch)
	want := []string{
		ActionLookStraight, // preamble
		ActionLookDown, ActionLookDown,
		ActionLookStraight,
		ActionLookUp, ActionLookUp, ActionLookUp, ActionLookUp,
		ActionLookStraight,
	}
	if len(poses) != len(want) {
		t.Fatalf("poses len = %d, want %d (%v)", len(poses), len(want), poses)
	}
	for i := range want {
		if poses[i] != want[i] {
			t.Fatalf("pose[%d] = %q, want %q (all: %v)", i, poses[i], want[i], poses)
		}
	}

	if !ChallengeSatisfied([]string{ActionLookDown, ActionLookUp}, poses) {
		t.Fatal("down-then-up challenge should be satisfied")
	}
	if ChallengeSatisfied([]string{ActionLookUp, ActionLookDown}, poses) {
		t.Fatal("up-then-down challenge must not be satisfied by a down-then-up clip")
	}
}

func TestCalibrate(t *testing.T) {
	yaw := []float32{0.02, 0.02, 0.02, -0.23, 0.22, 0.02, 0.02}
	pitch := []float32{0.05, 0.05, 0.05, 0.05, 0.05, 0.12, -0.20}

	baseYaw, basePitch, amplitude := Calibrate(yaw, pitch)
	if math.Abs(float64(baseYaw-0.02)) > 1e-6 || math.Abs(float64(basePitch-0.05)) > 1e-6 {
		t.Fatalf("neutral = (%v, %v), want (0.02, 0.05)", baseYaw, basePitch)
	}

	checks := map[string]float64{"left": 0.25, "right": 0.20, "down": 0.07, "up": 0.25}
	for dir, want := range checks {
		if math.Abs(amplitude[dir]-want) > 1e-4 {
			t.Errorf("amplitude[%s] = %v, want %v", dir, amplitude[dir], want)
		}
	}
}

func TestChallengeSatisfied(t *testing.T) {
	cases := []struct {
		name     string
		required []string
		poses    []string
		want     bool
	}{
		{
			name:     "ordered pair",
			required: []string{ActionLookLeft, ActionLookRight},
			poses:    []string{ActionLookStraight, ActionLookLeft, ActionLookRight},
			want:     true,
		},
		{
			name:     "wrong order",
			required: []string{ActionLookLeft, ActionLookRight},
			poses:    []string{ActionLookStraight, ActionLookRight, ActionLookLeft},
			want:     false,
		},
		{
			name:     "multi-frame action and gaps",
			required: []string{ActionLookUp, ActionLookDown},
			poses:    []string{"", ActionLookStraight, ActionLookUp, ActionLookUp, "", ActionLookLeft, ActionLookDown},
			want:     true,
		},
		{
			name:     "missing straight preamble",
			required: []string{ActionLookLeft},
			poses:    []string{ActionLookLeft, ActionLookRight},
			want:     false,
		},
		{
			name:     "starts blank then straight",
			required: []string{ActionLookDown},
			poses:    []string{"", "", ActionLookStraight, ActionLookDown},
			want:     true,
		},
		{
			name:     "no detected pose",
			required: []string{ActionLookLeft},
			poses:    []string{"", ""},
			want:     false,
		},
		{
			name:     "repeated action satisfies single requirement",
			required: []string{ActionLookLeft},
			poses:    []string{ActionLookStraight, ActionLookLeft, ActionLookLeft},
			want:     true,
		},
		{
			name:     "empty challenge",
			required: nil,
			poses:    nil,
			want:     true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ChallengeSatisfied(tc.required, tc.poses); got != tc.want {
				t.Fatalf("ChallengeSatisfied(%v, %v) = %v, want %v", tc.required, tc.poses, got, tc.want)
			}
		})
	}
}

func TestPlausibleFaceBox(t *testing.T) {
	// 270x480 frame: real face from the sample clip.
	if !plausibleFaceBox(71, 128, 130, 133, 270, 480) {
		t.Fatal("real face box should be plausible")
	}

	// Giant torso false positive from the same clip (199x334 = 51% of frame).
	if plausibleFaceBox(3, 130, 199, 334, 270, 480) {
		t.Fatal("giant false-positive box should be rejected")
	}

	// Centre outside frame.
	if plausibleFaceBox(-300, 0, 100, 100, 270, 480) {
		t.Fatal("box centred outside the frame should be rejected")
	}

	if plausibleFaceBox(0, 0, 0, 10, 270, 480) {
		t.Fatal("zero-width box should be rejected")
	}
}

func TestBoxContainment(t *testing.T) {
	// Real face nested inside the torso false positive.
	got := boxContainment(71, 128, 130, 133, 3, 130, 199, 334)
	if got < 0.9 {
		t.Fatalf("expected real face to be ~fully contained, got %v", got)
	}

	// Side-by-side faces overlap only a little.
	if got := boxContainment(10, 10, 100, 100, 90, 10, 100, 100); got > 0.3 {
		t.Fatalf("side-by-side faces should not be treated as nested, got %v", got)
	}
}

func TestSecondaryFaceCredibility(t *testing.T) {
	if isCredibleSecondaryFace(0.60) || isCredibleSecondaryFace(0.69) {
		t.Fatal("borderline detections must not count as a second person")
	}
	if !isCredibleSecondaryFace(0.70) || !isCredibleSecondaryFace(0.85) {
		t.Fatal("credible detections should count as a second person")
	}
}
