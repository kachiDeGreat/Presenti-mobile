// Package faceinfer holds the face inference service engine contracts and the
// development engine. The production ONNX engine (YuNet + SFace + MiniFAS) is
// built separately once model files are provisioned.
package faceinfer

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Actions are the challenge actions a verification video must demonstrate.
// Keep these identifiers stable; they travel over the wire.
//
// ActionLookStraight is never issued as a challenge action. It is the implicit
// alignment precondition: the timeline must start with a frontal pose before
// the issued actions begin. The four directed actions are drawn from randomly
// (in a random order) when a challenge is created.
const (
	ActionLookStraight = "look_straight"
	ActionLookLeft     = "look_left"
	ActionLookRight    = "look_right"
	ActionLookUp       = "look_up"
	ActionLookDown     = "look_down"
)

// ChallengeActionVocabulary is the pool of directed actions a challenge is
// drawn from. ActionLookStraight is deliberately excluded.
func ChallengeActionVocabulary() []string {
	return []string{
		ActionLookLeft,
		ActionLookRight,
		ActionLookUp,
		ActionLookDown,
	}
}

// Pose classification is relative to a per-video neutral baseline so a
// worker's resting posture, face shape and camera height cancel out.
//
// Baseline: near-frontal candidate frames (within the absolute template band)
// are pooled and their median pose is the neutral. The shift from the template
// pose is clamped so a clip that starts turned cannot redefine "straight".
//
// Deltas: pitch moves far less than yaw on 5-landmark geometry -- looking down
// is mostly a chin tuck/eye movement that barely shifts the nose tip -- so the
// pitch bands are much tighter than the yaw bands.
const (
	baselinePitchAbsMax float32 = 0.10
	baselineYawAbsMax   float32 = 0.10
	baselineClamp       float32 = 0.10
	baselineMinFrames           = 3

	pitchStraightMax float32 = 0.045
	pitchTurnMin     float32 = 0.05
	yawStraightMax   float32 = 0.10
	yawTurnMin       float32 = 0.15
)

// Minimum excursion a user must demonstrate during enrollment for each
// direction. They match the verification turn thresholds: an enrollment that
// never crosses them cannot pass the challenge anyway.
const (
	MinEnrollPitchAmplitude = 0.05
	MinEnrollYawAmplitude   = 0.15
)

// sfaceDstLandmarks is the standard 5-point alignment template (same as OpenCV
// FaceRecognizerSF): right eye, left eye, nose tip, right mouth corner, left
// mouth corner. Also the reference pose for pitch and yaw offsets.
var sfaceDstLandmarks = [5][2]float32{
	{38.2946, 51.6963},
	{73.5318, 51.5014},
	{56.0252, 71.7366},
	{41.5493, 92.3655},
	{70.7299, 92.2041},
}

// frontalPitchBaseline is the raw pitch ratio of the alignment template.
var frontalPitchBaseline = rawPitchRatio(sfaceDstLandmarks)

// AnalyzeResult is the wire contract between the inference service and the API.
type AnalyzeResult struct {
	OK              bool      `json:"ok"`
	Reason          string    `json:"reason,omitempty"`
	FaceCountMax    int       `json:"face_count_max"`
	Quality         float64   `json:"quality"`
	Liveness        float64   `json:"liveness"`
	Embedding       []float32 `json:"embedding,omitempty"`
	ActionsDetected []string  `json:"actions_detected,omitempty"`
	// Poses is the ordered per-frame head pose timeline, one entry per sampled
	// frame ("" when no pose could be classified). It drives ordered challenge
	// verification.
	Poses []string `json:"poses,omitempty"`
	// Yaw and Pitch are the raw per-frame pose measurements the timeline was
	// derived from, aligned with Poses. Enrollment uses them to store the
	// user's neutral pose and movement amplitudes.
	Yaw            []float32 `json:"yaw,omitempty"`
	Pitch          []float32 `json:"pitch,omitempty"`
	FramesAnalyzed int       `json:"frames_analyzed"`
	ModelVersion   string    `json:"model_version"`
}

// Engine analyzes a video file and returns the face evidence needed by the API
// to make the enroll/verify decision.
type Engine interface {
	ModelVersion() string
	AnalyzeVideo(ctx context.Context, videoPath string) (*AnalyzeResult, error)
}

// NewEngine builds the configured engine. "onnx" requires a binary built with
// -tags onnx and a local ONNX Runtime shared library.
func NewEngine(kind string, modelVersion string, modelsDir string, ffmpegPath string, frameCount int, ortLibPath string) (Engine, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "", "dev":
		return &DevEngine{}, nil
	case "onnx":
		return newONNXEngine(modelVersion, modelsDir, ffmpegPath, frameCount, ortLibPath)
	default:
		return nil, fmt.Errorf("unknown FACE_ENGINE %q (expected dev or onnx)", kind)
	}
}

// DevEngine accepts any non-empty video and returns a fixed embedding so local
// development, tests and smoke runs work before the ONNX models are installed.
// It must never run in production (enforced by the face service entrypoint).
type DevEngine struct{}

func (e *DevEngine) ModelVersion() string { return "dev-stub" }

func (e *DevEngine) AnalyzeVideo(ctx context.Context, videoPath string) (*AnalyzeResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Deterministic, unit-norm embedding. Every dev verification matches.
	embedding := make([]float32, 128)
	value := float32(1.0 / math.Sqrt(float64(len(embedding))))
	for i := range embedding {
		embedding[i] = value
	}

	// Every directed action appears in four blocks so any ordered pair (verify)
	// or any permutation of all four (enroll) can be satisfied as a subsequence.
	poses := []string{ActionLookStraight}
	yaw := []float32{0}
	pitch := []float32{0}
	for block := 0; block < 4; block++ {
		poses = append(poses, ActionLookLeft, ActionLookRight, ActionLookUp, ActionLookDown)
		yaw = append(yaw, -0.2, 0.2, 0, 0)
		pitch = append(pitch, 0, 0, -0.25, 0.12)
	}

	return &AnalyzeResult{
		OK:              true,
		FaceCountMax:    1,
		Quality:         0.95,
		Liveness:        0.99,
		Embedding:       embedding,
		ActionsDetected: []string{ActionLookStraight, ActionLookLeft, ActionLookRight, ActionLookUp, ActionLookDown},
		Poses:           poses,
		Yaw:             yaw,
		Pitch:           pitch,
		FramesAnalyzed:  len(poses),
		ModelVersion:    e.ModelVersion(),
	}, nil
}

// ExtractFrames samples JPEG frames from a video with ffmpeg and returns their
// paths in chronological order. Used by the production ONNX engine.
func ExtractFrames(ctx context.Context, ffmpegPath string, videoPath string, outDir string, maxFrames int) ([]string, error) {
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	if maxFrames <= 0 {
		maxFrames = 12
	}

	pattern := filepath.Join(outDir, "frame_%03d.jpg")
	cmd := exec.CommandContext(ctx, ffmpegPath,
		"-hide_banner", "-loglevel", "error",
		"-i", videoPath,
		"-vf", "fps=3,scale=480:480:force_original_aspect_ratio=decrease",
		"-frames:v", fmt.Sprintf("%d", maxFrames),
		"-q:v", "3",
		pattern,
	)
	if output, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("extract frames: %w: %s", err, strings.TrimSpace(string(output)))
	}

	matches, err := filepath.Glob(filepath.Join(outDir, "frame_*.jpg"))
	if err != nil {
		return nil, err
	}
	sort.Strings(matches)
	return matches, nil
}

// HashEmbedding is a small helper used by tests to assert deterministic input
// handling without depending on a model file.
func HashEmbedding(data []byte) []float32 {
	sum := sha256.Sum256(data)
	out := make([]float32, 8)
	for i := range out {
		out[i] = float32(binary.LittleEndian.Uint32(sum[i*4:i*4+4])) / float32(math.MaxUint32)
	}
	return out
}

func absF32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// rawPitchRatio measures the nose tip's vertical position relative to the eye
// line, normalised by the inter-ocular distance, after rotating the landmark
// set so the eye line is horizontal (roll normalisation). Pitch does not depend
// on roll, so rotating first is required for a stable reading.
func rawPitchRatio(lm [5][2]float32) float32 {
	dx := lm[1][0] - lm[0][0]
	dy := lm[1][1] - lm[0][1]
	eyeDist := float32(math.Hypot(float64(dx), float64(dy)))
	if eyeDist < 1 {
		eyeDist = 1
	}

	angle := float32(math.Atan2(float64(dy), float64(dx)))
	cosA := float32(math.Cos(float64(angle)))
	sinA := float32(math.Sin(float64(angle)))

	eyeMidX := (lm[0][0] + lm[1][0]) / 2
	eyeMidY := (lm[0][1] + lm[1][1]) / 2

	// Rotate the nose offset by -angle so the eye line is horizontal.
	nx := lm[2][0] - eyeMidX
	ny := lm[2][1] - eyeMidY
	rotY := -nx*sinA + ny*cosA

	return rotY / eyeDist
}

// landmarkYaw measures horizontal nose offset from the eye midpoint relative to
// the inter-ocular distance.
func landmarkYaw(lm [5][2]float32) float32 {
	dx := lm[1][0] - lm[0][0]
	dy := lm[1][1] - lm[0][1]
	eyeDist := float32(math.Hypot(float64(dx), float64(dy)))
	if eyeDist < 1 {
		eyeDist = 1
	}

	angle := float32(math.Atan2(float64(dy), float64(dx)))
	cosA := float32(math.Cos(float64(angle)))
	sinA := float32(math.Sin(float64(angle)))

	eyeMidX := (lm[0][0] + lm[1][0]) / 2
	eyeMidY := (lm[0][1] + lm[1][1]) / 2

	// Rotate the nose offset by -angle so the eye line is horizontal.
	nx := lm[2][0] - eyeMidX
	ny := lm[2][1] - eyeMidY
	rotX := nx*cosA + ny*sinA

	return rotX / eyeDist
}

// landmarkPitch returns the pitch deviation from the frontal template pose.
// Negative means looking up, positive means looking down.
func landmarkPitch(lm [5][2]float32) float32 {
	return rawPitchRatio(lm) - frontalPitchBaseline
}

func medianF32(values []float32) float32 {
	if len(values) == 0 {
		return 0
	}
	cp := append([]float32(nil), values...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[mid]
	}
	return (cp[mid-1] + cp[mid]) / 2
}

func clampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// EstimateBaseline computes the per-video neutral yaw / pitch from the frames
// whose absolute pose is near-frontal. That removes resting posture, face
// geometry and camera-height bias from classification. When too few
// near-frontal frames exist, or the shift would be large, it falls back to the
// template pose (0, 0) or clamps the shift.
func EstimateBaseline(yaw, pitch []float32) (baseYaw, basePitch float32) {
	if len(yaw) == 0 || len(yaw) != len(pitch) {
		return 0, 0
	}

	candYaw := make([]float32, 0, len(yaw))
	candPitch := make([]float32, 0, len(pitch))
	for i := range yaw {
		if absF32(yaw[i]) <= baselineYawAbsMax && absF32(pitch[i]) <= baselinePitchAbsMax {
			candYaw = append(candYaw, yaw[i])
			candPitch = append(candPitch, pitch[i])
		}
	}
	if len(candPitch) < baselineMinFrames {
		return 0, 0
	}

	baseYaw = clampF32(medianF32(candYaw), -baselineClamp, baselineClamp)
	basePitch = clampF32(medianF32(candPitch), -baselineClamp, baselineClamp)
	return baseYaw, basePitch
}

// ClassifyTimeline converts raw per-frame yaw/pitch measurements into the
// ordered pose timeline used for challenge verification. Classification is
// relative to the video's own baseline.
func ClassifyTimeline(yaw, pitch []float32) []string {
	if len(yaw) == 0 || len(yaw) != len(pitch) {
		return nil
	}

	baseYaw, basePitch := EstimateBaseline(yaw, pitch)
	poses := make([]string, len(yaw))
	for i := range yaw {
		poses[i] = classifyDelta(yaw[i]-baseYaw, pitch[i]-basePitch)
	}
	return poses
}

func classifyDelta(dy, dp float32) string {
	ay := absF32(dy)
	ap := absF32(dp)

	// A clear horizontal turn wins regardless of pitch: on profile views the
	// 5-landmark nose estimate becomes noisy (pitch can spike to ~0.7), and
	// that noise must not veto an obvious left/right turn.
	if ay >= yawTurnMin {
		if dy < 0 {
			return ActionLookLeft
		}
		return ActionLookRight
	}

	if ay <= yawStraightMax && ap <= pitchStraightMax {
		return ActionLookStraight
	}
	if ay <= yawStraightMax {
		if dp <= -pitchTurnMin {
			return ActionLookUp
		}
		if dp >= pitchTurnMin {
			return ActionLookDown
		}
	}
	return ""
}

// Calibrate measures the user's neutral pose and the maximum excursion reached
// in each direction. Used at enrollment to persist per-user calibration and
// enforce the minimum-movement floor.
func Calibrate(yaw, pitch []float32) (baseYaw, basePitch float32, amplitude map[string]float64) {
	amplitude = map[string]float64{
		"up": 0, "down": 0, "left": 0, "right": 0,
	}
	baseYaw, basePitch = EstimateBaseline(yaw, pitch)
	for i := range yaw {
		if i >= len(pitch) {
			break
		}
		dy := yaw[i] - baseYaw
		dp := pitch[i] - basePitch
		if dy < 0 && float64(-dy) > amplitude["left"] {
			amplitude["left"] = float64(-dy)
		}
		if dy > 0 && float64(dy) > amplitude["right"] {
			amplitude["right"] = float64(dy)
		}
		// Measure vertical excursion only when the head is not turned:
		// profile views produce noisy pitch spikes (~0.7) that would otherwise
		// be recorded as bogus up/down amplitude.
		if absF32(dy) <= yawStraightMax {
			if dp < 0 && float64(-dp) > amplitude["up"] {
				amplitude["up"] = float64(-dp)
			}
			if dp > 0 && float64(dp) > amplitude["down"] {
				amplitude["down"] = float64(dp)
			}
		}
	}
	return baseYaw, basePitch, amplitude
}

// secondaryFaceMinScore is the minimum confidence for a detection to count as
// a second person. YuNet occasionally fires a borderline box (score ~0.60) on
// a torso/chair while the head tilts; real faces in these clips score 0.81+.
// The highest-scoring detection on a frame is always kept regardless.
const secondaryFaceMinScore float32 = 0.70

func isCredibleSecondaryFace(score float32) bool {
	return score >= secondaryFaceMinScore
}

// maxFaceAreaRatio bounds how much of the frame a single face box may cover.
// YuNet occasionally fires on a torso/chair region while the head is tilted;
// those boxes are far larger than any real selfie face and are ignored.
const maxFaceAreaRatio = 0.45

// plausibleFaceBox reports whether a detection box is a believable face:
// positive size, covering less than maxFaceAreaRatio of the frame, with its
// centre inside the frame.
func plausibleFaceBox(x, y, w, h float32, frameW, frameH int) bool {
	if w <= 0 || h <= 0 || frameW <= 0 || frameH <= 0 {
		return false
	}

	frameArea := float32(frameW) * float32(frameH)
	if w*h > frameArea*maxFaceAreaRatio {
		return false
	}

	cx, cy := x+w/2, y+h/2
	if cx < 0 || cy < 0 || cx > float32(frameW) || cy > float32(frameH) {
		return false
	}

	return true
}

// boxContainment returns intersection / min(areaA, areaB): 1 means one box
// sits completely inside the other. Used to drop duplicate detections of the
// same face at different scales.
func boxContainment(ax, ay, aw, ah, bx, by, bw, bh float32) float32 {
	ix1, iy1 := max(ax, bx), max(ay, by)
	ix2, iy2 := min(ax+aw, bx+bw), min(ay+ah, by+bh)
	iw, ih := ix2-ix1, iy2-iy1
	if iw <= 0 || ih <= 0 {
		return 0
	}

	minArea := min(aw*ah, bw*bh)
	if minArea <= 0 {
		return 0
	}

	return (iw * ih) / minArea
}

// ChallengeSatisfied reports whether an ordered pose timeline satisfies the
// required challenge actions. The first detected pose must be straight ahead
// (implicit alignment precondition) and every required action must then appear
// in the order issued. Frames without a pose are ignored.
func ChallengeSatisfied(required []string, poses []string) bool {
	if len(required) == 0 {
		return true
	}

	first := -1
	for i, pose := range poses {
		if strings.TrimSpace(pose) != "" {
			first = i
			break
		}
	}
	if first < 0 || !strings.EqualFold(poses[first], ActionLookStraight) {
		return false
	}

	next := 0
	for i := first + 1; i < len(poses) && next < len(required); i++ {
		if strings.EqualFold(strings.TrimSpace(poses[i]), strings.TrimSpace(required[next])) {
			next++
		}
	}

	return next == len(required)
}
