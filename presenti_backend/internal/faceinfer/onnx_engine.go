//go:build onnx

package faceinfer

import (
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"

	ort "github.com/yalue/onnxruntime_go"
)

// ONNXEngine runs YuNet (detect + 5 landmarks), SFace (128-d embedding) and
// MiniFAS (anti-spoof) on frames sampled from the submitted video.
type ONNXEngine struct {
	mu           sync.Mutex
	modelVersion string
	ffmpegPath   string
	frameCount   int

	detector *ort.DynamicAdvancedSession

	recognizer       *ort.AdvancedSession
	recognizerInput  *ort.Tensor[float32]
	recognizerOutput *ort.Tensor[float32]

	pad       *ort.AdvancedSession
	padInput  *ort.Tensor[float32]
	padOutput *ort.Tensor[float32]
}

const (
	yunetScoreThreshold = float32(0.6)
	yunetNMSThreshold   = float32(0.3)
	yunetMinFacePixels  = float32(48)

	sfaceInputSize = 112
	padInputSize   = 128
)

var yunetOutputNames = []string{
	"cls_8", "cls_16", "cls_32",
	"obj_8", "obj_16", "obj_32",
	"bbox_8", "bbox_16", "bbox_32",
	"kps_8", "kps_16", "kps_32",
}

func newONNXEngine(
	modelVersion string,
	modelsDir string,
	ffmpegPath string,
	frameCount int,
	ortLibPath string,
) (Engine, error) {
	if modelVersion == "" {
		modelVersion = "yunet-2026may+sface-2021dec+minifas-128-v1"
	}
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	if frameCount <= 0 {
		frameCount = 12
	}

	if !ort.IsInitialized() {
		if ortLibPath == "" {
			ortLibPath = os.Getenv("FACE_ONNXRUNTIME_LIB")
		}
		if ortLibPath == "" {
			return nil, fmt.Errorf("FACE_ONNXRUNTIME_LIB is required for the onnx engine")
		}
		ort.SetSharedLibraryPath(ortLibPath)
		if err := ort.InitializeEnvironment(); err != nil {
			return nil, fmt.Errorf("init onnxruntime: %w", err)
		}
	}

	e := &ONNXEngine{
		modelVersion: modelVersion,
		ffmpegPath:   ffmpegPath,
		frameCount:   frameCount,
	}

	yunetPath := filepath.Join(modelsDir, "face_detection_yunet_2026may.onnx")
	sfacePath := filepath.Join(modelsDir, "face_recognition_sface_2021dec.onnx")
	padPath := filepath.Join(modelsDir, "best_model_quantized.onnx")

	var err error
	e.detector, err = ort.NewDynamicAdvancedSession(yunetPath, []string{"input"}, yunetOutputNames, nil)
	if err != nil {
		return nil, fmt.Errorf("load yunet: %w", err)
	}

	e.recognizerInput, err = ort.NewEmptyTensor[float32](ort.NewShape(1, 3, sfaceInputSize, sfaceInputSize))
	if err != nil {
		e.destroy()
		return nil, err
	}
	e.recognizerOutput, err = ort.NewEmptyTensor[float32](ort.NewShape(1, 128))
	if err != nil {
		e.destroy()
		return nil, err
	}
	e.recognizer, err = ort.NewAdvancedSession(
		sfacePath,
		[]string{"data"},
		[]string{"fc1"},
		[]ort.Value{e.recognizerInput},
		[]ort.Value{e.recognizerOutput},
		nil,
	)
	if err != nil {
		e.destroy()
		return nil, fmt.Errorf("load sface: %w", err)
	}

	e.padInput, err = ort.NewEmptyTensor[float32](ort.NewShape(1, 3, padInputSize, padInputSize))
	if err != nil {
		e.destroy()
		return nil, err
	}
	e.padOutput, err = ort.NewEmptyTensor[float32](ort.NewShape(1, 2))
	if err != nil {
		e.destroy()
		return nil, err
	}
	e.pad, err = ort.NewAdvancedSession(
		padPath,
		[]string{"input"},
		[]string{"output"},
		[]ort.Value{e.padInput},
		[]ort.Value{e.padOutput},
		nil,
	)
	if err != nil {
		e.destroy()
		return nil, fmt.Errorf("load antispoof model: %w", err)
	}

	return e, nil
}

func (e *ONNXEngine) destroy() {
	if e.detector != nil {
		_ = e.detector.Destroy()
		e.detector = nil
	}
	if e.recognizer != nil {
		_ = e.recognizer.Destroy()
		e.recognizer = nil
	}
	if e.recognizerInput != nil {
		_ = e.recognizerInput.Destroy()
		e.recognizerInput = nil
	}
	if e.recognizerOutput != nil {
		_ = e.recognizerOutput.Destroy()
		e.recognizerOutput = nil
	}
	if e.pad != nil {
		_ = e.pad.Destroy()
		e.pad = nil
	}
	if e.padInput != nil {
		_ = e.padInput.Destroy()
		e.padInput = nil
	}
	if e.padOutput != nil {
		_ = e.padOutput.Destroy()
		e.padOutput = nil
	}
}

func (e *ONNXEngine) ModelVersion() string { return e.modelVersion }

type rgbImage struct {
	w, h int
	pix  []uint8 // RGB, 3 bytes per pixel
}

type detection struct {
	x, y, w, h float32
	score      float32
	landmarks  [5][2]float32
	quality    float32
	yaw        float32
	pitch      float32
}

type frameObservation struct {
	framePath string
	det       detection
	padded    float32
}

func (e *ONNXEngine) AnalyzeVideo(ctx context.Context, videoPath string) (*AnalyzeResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	tempDir, err := os.MkdirTemp("", "presenti-face-frames-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tempDir)

	frames, err := ExtractFrames(ctx, e.ffmpegPath, videoPath, tempDir, e.frameCount)
	if err != nil || len(frames) == 0 {
		return &AnalyzeResult{
			OK:           false,
			Reason:       "invalid_evidence",
			ModelVersion: e.modelVersion,
		}, nil
	}

	result := &AnalyzeResult{
		ModelVersion:   e.modelVersion,
		FramesAnalyzed: len(frames),
	}

	observations := make([]frameObservation, 0, len(frames))
	maxFaces := 0
	bestQuality := float64(0)
	yawValues := make([]float32, 0, len(frames))
	pitchValues := make([]float32, 0, len(frames))

	for _, framePath := range frames {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		img, err := loadRGBImage(framePath, 480)
		if err != nil {
			continue
		}

		dets, err := e.detect(img)
		if err != nil {
			return nil, err
		}
		dets = filterPlausibleDetections(dets, img.w, img.h)
		if len(dets) > maxFaces {
			maxFaces = len(dets)
		}
		if len(dets) == 0 {
			continue
		}
		if len(dets) > 1 {
			// Continue collecting face count, but the result is rejected below.
			continue
		}

		det := dets[0]
		if det.quality > float32(bestQuality) {
			bestQuality = float64(det.quality)
		}

		prob, err := e.liveness(img, det)
		if err != nil {
			return nil, err
		}

		// Record the raw per-frame pose; classification happens after the loop
		// against the video's own neutral baseline.
		yawValues = append(yawValues, det.yaw)
		pitchValues = append(pitchValues, det.pitch)

		observations = append(observations, frameObservation{
			framePath: framePath,
			det:       det,
			padded:    prob,
		})
	}

	result.FaceCountMax = maxFaces
	if maxFaces > 1 {
		result.OK = false
		result.Reason = "multiple_faces"
		return result, nil
	}
	if len(observations) == 0 {
		result.OK = false
		result.Reason = "no_face"
		return result, nil
	}

	probs := make([]float64, 0, len(observations))
	for _, obs := range observations {
		probs = append(probs, float64(obs.padded))
	}

	// Compute the (more expensive) embedding on up to the 3 highest-quality
	// single-face frames and average their normalised embeddings.
	sort.SliceStable(observations, func(i, j int) bool {
		return observations[i].det.quality > observations[j].det.quality
	})
	limit := len(observations)
	if limit > 3 {
		limit = 3
	}
	embeddings := make([][]float32, 0, limit)
	for _, obs := range observations[:limit] {
		img, err := loadRGBImage(obs.framePath, 480)
		if err != nil {
			continue
		}
		vec, err := e.embed(img, obs.det)
		if err != nil {
			return nil, err
		}
		embeddings = append(embeddings, vec)
	}
	if len(embeddings) == 0 {
		result.OK = false
		result.Reason = "no_face"
		return result, nil
	}

	result.Embedding = averageEmbeddings(embeddings)
	result.Quality = clamp01(bestQuality)
	result.Liveness = median(probs)
	poses := ClassifyTimeline(yawValues, pitchValues)
	result.Poses = poses
	result.Yaw = yawValues
	result.Pitch = pitchValues
	result.ActionsDetected = actionsFromPoses(poses)
	result.OK = true
	return result, nil
}

// filterPlausibleDetections drops implausible boxes (huge false positives on
// torso/background) and nested duplicates of the same face, keeping the
// highest-scoring box when two detections describe the same subject.
func filterPlausibleDetections(dets []detection, frameW, frameH int) []detection {
	plausible := make([]detection, 0, len(dets))
	for _, d := range dets {
		if plausibleFaceBox(d.x, d.y, d.w, d.h, frameW, frameH) {
			plausible = append(plausible, d)
		}
	}

	// Highest score first so a duplicate pair keeps the stronger detection.
	sort.SliceStable(plausible, func(i, j int) bool { return plausible[i].score > plausible[j].score })

	kept := make([]detection, 0, len(plausible))
	for _, d := range plausible {
		// The best face (first after sorting) is always kept; any additional
		// detection must be a credible face to count as a second person.
		if len(kept) > 0 && !isCredibleSecondaryFace(d.score) {
			continue
		}

		nested := false
		for _, k := range kept {
			if boxContainment(d.x, d.y, d.w, d.h, k.x, k.y, k.w, k.h) >= 0.6 {
				nested = true
				break
			}
		}
		if !nested {
			kept = append(kept, d)
		}
	}

	return kept
}

func (e *ONNXEngine) detect(img *rgbImage) ([]detection, error) {
	padW := ((img.w + 31) / 32) * 32
	padH := ((img.h + 31) / 32) * 32
	plane := padW * padH
	inputData := make([]float32, 3*plane)

	for y := 0; y < img.h; y++ {
		for x := 0; x < img.w; x++ {
			srcIdx := (y*img.w + x) * 3
			dstIdx := y*padW + x
			// OpenCV blobFromImage default keeps BGR order and 0..255 scale.
			inputData[dstIdx] = float32(img.pix[srcIdx+2])
			inputData[plane+dstIdx] = float32(img.pix[srcIdx+1])
			inputData[2*plane+dstIdx] = float32(img.pix[srcIdx])
		}
	}

	inputTensor, err := ort.NewTensor(ort.NewShape(1, 3, int64(padH), int64(padW)), inputData)
	if err != nil {
		return nil, err
	}
	defer inputTensor.Destroy()

	outputs := make([]ort.Value, len(yunetOutputNames))
	defer func() {
		for _, out := range outputs {
			if out != nil {
				_ = out.Destroy()
			}
		}
	}()

	if err := e.detector.Run([]ort.Value{inputTensor}, outputs); err != nil {
		return nil, fmt.Errorf("yunet run: %w", err)
	}

	dets := make([]detection, 0)
	strides := []int{8, 16, 32}
	for si, stride := range strides {
		clsOut, ok := outputs[si].(*ort.Tensor[float32])
		if !ok {
			return nil, fmt.Errorf("unexpected cls output type")
		}
		objOut, ok := outputs[si+3].(*ort.Tensor[float32])
		if !ok {
			return nil, fmt.Errorf("unexpected obj output type")
		}
		bboxOut, ok := outputs[si+6].(*ort.Tensor[float32])
		if !ok {
			return nil, fmt.Errorf("unexpected bbox output type")
		}
		kpsOut, ok := outputs[si+9].(*ort.Tensor[float32])
		if !ok {
			return nil, fmt.Errorf("unexpected kps output type")
		}

		cls := clsOut.GetData()
		obj := objOut.GetData()
		bbox := bboxOut.GetData()
		kps := kpsOut.GetData()

		cols := padW / stride
		rows := padH / stride
		n := rows * cols
		if len(cls) < n || len(obj) < n || len(bbox) < n*4 || len(kps) < n*10 {
			return nil, fmt.Errorf("yunet output too small for stride %d", stride)
		}

		for r := 0; r < rows; r++ {
			for c := 0; c < cols; c++ {
				idx := r*cols + c
				clsScore := clamp01(float64(cls[idx]))
				objScore := clamp01(float64(obj[idx]))
				score := float32(math.Sqrt(clsScore * objScore))
				if score < yunetScoreThreshold {
					continue
				}

				cx := (float32(c) + bbox[idx*4+0]) * float32(stride)
				cy := (float32(r) + bbox[idx*4+1]) * float32(stride)
				w := float32(math.Exp(float64(bbox[idx*4+2]))) * float32(stride)
				h := float32(math.Exp(float64(bbox[idx*4+3]))) * float32(stride)
				if w < yunetMinFacePixels || h < yunetMinFacePixels {
					continue
				}

				det := detection{
					x:     cx - w/2,
					y:     cy - h/2,
					w:     w,
					h:     h,
					score: score,
				}
				for p := 0; p < 5; p++ {
					det.landmarks[p][0] = (kps[idx*10+2*p] + float32(c)) * float32(stride)
					det.landmarks[p][1] = (kps[idx*10+2*p+1] + float32(r)) * float32(stride)
				}

				det.yaw = landmarkYaw(det.landmarks)
				det.pitch = landmarkPitch(det.landmarks)
				minDim := w
				if h < minDim {
					minDim = h
				}
				sizeScore := clamp01(float64(minDim / 120.0))
				det.quality = float32(clamp01(float64(score) * sizeScore))

				dets = append(dets, det)
			}
		}
	}

	return nmsDetections(dets, yunetNMSThreshold), nil
}

func (e *ONNXEngine) embed(img *rgbImage, det detection) ([]float32, error) {
	aligned := alignFace(img, det.landmarks)
	if aligned == nil {
		return nil, fmt.Errorf("face alignment failed")
	}

	data := e.recognizerInput.GetData()
	plane := sfaceInputSize * sfaceInputSize
	for i := 0; i < plane; i++ {
		r := float32(aligned.pix[i*3+0])
		g := float32(aligned.pix[i*3+1])
		b := float32(aligned.pix[i*3+2])
		// SFace: blobFromImage(scale=1, mean=0, swapRB=true) -> RGB, 0..255.
		data[i] = r
		data[plane+i] = g
		data[2*plane+i] = b
	}

	if err := e.recognizer.Run(); err != nil {
		return nil, fmt.Errorf("sface run: %w", err)
	}
	out := e.recognizerOutput.GetData()
	vec := make([]float32, len(out))
	copy(vec, out)
	normalizeVec(vec)
	return vec, nil
}

func (e *ONNXEngine) liveness(img *rgbImage, det detection) (float32, error) {
	crop := faceCropForPad(img, det)
	resized := resizeRGB(crop, padInputSize, padInputSize)

	data := e.padInput.GetData()
	plane := padInputSize * padInputSize
	for i := 0; i < plane; i++ {
		// facenox preprocessing: RGB crop, CHW, /255.
		data[i] = float32(resized.pix[i*3+0]) / 255.0
		data[plane+i] = float32(resized.pix[i*3+1]) / 255.0
		data[2*plane+i] = float32(resized.pix[i*3+2]) / 255.0
	}
	if err := e.pad.Run(); err != nil {
		return 0, fmt.Errorf("antispoof run: %w", err)
	}
	out := e.padOutput.GetData()
	if len(out) < 2 {
		return 0, fmt.Errorf("unexpected antispoof output")
	}
	diff := float64(out[0] - out[1])
	return float32(1.0 / (1.0 + math.Exp(-diff))), nil
}

func loadRGBImage(path string, maxDim int) (*rgbImage, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	decoded, _, err := image.Decode(file)
	if err != nil {
		return nil, err
	}

	bounds := decoded.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()
	img := &rgbImage{w: w, h: h, pix: make([]uint8, w*h*3)}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b, _ := decoded.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			idx := (y*w + x) * 3
			img.pix[idx] = uint8(r >> 8)
			img.pix[idx+1] = uint8(g >> 8)
			img.pix[idx+2] = uint8(b >> 8)
		}
	}

	if maxDim > 0 && (w > maxDim || h > maxDim) {
		scale := float64(maxDim) / float64(maxInt(w, h))
		nw := int(math.Round(float64(w) * scale))
		nh := int(math.Round(float64(h) * scale))
		if nw < 1 {
			nw = 1
		}
		if nh < 1 {
			nh = 1
		}
		img = resizeRGB(img, nw, nh)
	}

	return img, nil
}

func resizeRGB(src *rgbImage, dw, dh int) *rgbImage {
	if src.w == dw && src.h == dh {
		out := &rgbImage{w: dw, h: dh, pix: make([]uint8, len(src.pix))}
		copy(out.pix, src.pix)
		return out
	}
	out := &rgbImage{w: dw, h: dh, pix: make([]uint8, dw*dh*3)}
	for y := 0; y < dh; y++ {
		sy := (float32(y)+0.5)*float32(src.h)/float32(dh) - 0.5
		for x := 0; x < dw; x++ {
			sx := (float32(x)+0.5)*float32(src.w)/float32(dw) - 0.5
			r, g, b := sampleBilinearClamp(src, sx, sy)
			idx := (y*dw + x) * 3
			out.pix[idx] = r
			out.pix[idx+1] = g
			out.pix[idx+2] = b
		}
	}
	return out
}

func sampleBilinearClamp(img *rgbImage, x, y float32) (uint8, uint8, uint8) {
	x0 := int(math.Floor(float64(x)))
	y0 := int(math.Floor(float64(y)))
	tx := x - float32(x0)
	ty := y - float32(y0)
	x1 := x0 + 1
	y1 := y0 + 1

	clamp := func(v, max int) int {
		if v < 0 {
			return 0
		}
		if v >= max {
			return max - 1
		}
		return v
	}
	x0 = clamp(x0, img.w)
	x1 = clamp(x1, img.w)
	y0 = clamp(y0, img.h)
	y1 = clamp(y1, img.h)

	p00 := (y0*img.w + x0) * 3
	p10 := (y0*img.w + x1) * 3
	p01 := (y1*img.w + x0) * 3
	p11 := (y1*img.w + x1) * 3

	blend := func(c00, c10, c01, c11 uint8) uint8 {
		top := float32(c00)*(1-tx) + float32(c10)*tx
		bottom := float32(c01)*(1-tx) + float32(c11)*tx
		v := top*(1-ty) + bottom*ty
		if v < 0 {
			v = 0
		} else if v > 255 {
			v = 255
		}
		return uint8(v + 0.5)
	}

	return blend(img.pix[p00], img.pix[p10], img.pix[p01], img.pix[p11]),
		blend(img.pix[p00+1], img.pix[p10+1], img.pix[p01+1], img.pix[p11+1]),
		blend(img.pix[p00+2], img.pix[p10+2], img.pix[p01+2], img.pix[p11+2])
}

func sampleBilinearReflect(img *rgbImage, x, y float32) (uint8, uint8, uint8) {
	x0 := int(math.Floor(float64(x)))
	y0 := int(math.Floor(float64(y)))
	tx := x - float32(x0)
	ty := y - float32(y0)

	rx0 := reflectIndex(x0, img.w)
	rx1 := reflectIndex(x0+1, img.w)
	ry0 := reflectIndex(y0, img.h)
	ry1 := reflectIndex(y0+1, img.h)

	p00 := (ry0*img.w + rx0) * 3
	p10 := (ry0*img.w + rx1) * 3
	p01 := (ry1*img.w + rx0) * 3
	p11 := (ry1*img.w + rx1) * 3

	blend := func(c00, c10, c01, c11 uint8) uint8 {
		top := float32(c00)*(1-tx) + float32(c10)*tx
		bottom := float32(c01)*(1-tx) + float32(c11)*tx
		v := top*(1-ty) + bottom*ty
		if v < 0 {
			v = 0
		} else if v > 255 {
			v = 255
		}
		return uint8(v + 0.5)
	}

	return blend(img.pix[p00], img.pix[p10], img.pix[p01], img.pix[p11]),
		blend(img.pix[p00+1], img.pix[p10+1], img.pix[p01+1], img.pix[p11+1]),
		blend(img.pix[p00+2], img.pix[p10+2], img.pix[p01+2], img.pix[p11+2])
}

// alignFace performs the 5-point similarity transform to the 112x112 ArcFace
// template used by SFace.
func alignFace(src *rgbImage, landmarks [5][2]float32) *rgbImage {
	var srcMeanX, srcMeanY, dstMeanX, dstMeanY float32
	for i := 0; i < 5; i++ {
		srcMeanX += landmarks[i][0]
		srcMeanY += landmarks[i][1]
		dstMeanX += sfaceDstLandmarks[i][0]
		dstMeanY += sfaceDstLandmarks[i][1]
	}
	srcMeanX /= 5
	srcMeanY /= 5
	dstMeanX /= 5
	dstMeanY /= 5

	var numRe, numIm, den float32
	for i := 0; i < 5; i++ {
		zx := landmarks[i][0] - srcMeanX
		zy := landmarks[i][1] - srcMeanY
		wx := sfaceDstLandmarks[i][0] - dstMeanX
		wy := sfaceDstLandmarks[i][1] - dstMeanY
		// w * conj(z)
		numRe += wx*zx + wy*zy
		numIm += wy*zx - wx*zy
		den += zx*zx + zy*zy
	}
	if den <= 1e-6 {
		return nil
	}

	aRe := numRe / den
	aIm := numIm / den
	tRe := dstMeanX - (aRe*srcMeanX - aIm*srcMeanY)
	tIm := dstMeanY - (aIm*srcMeanX + aRe*srcMeanY)

	aNorm := aRe*aRe + aIm*aIm
	if aNorm <= 1e-9 {
		return nil
	}

	out := &rgbImage{w: sfaceInputSize, h: sfaceInputSize, pix: make([]uint8, sfaceInputSize*sfaceInputSize*3)}
	for y := 0; y < sfaceInputSize; y++ {
		for x := 0; x < sfaceInputSize; x++ {
			dx := float32(x) - tRe
			dy := float32(y) - tIm
			// inverse: z = (dst - t) * conj(a) / |a|^2
			sx := (dx*aRe + dy*aIm) / aNorm
			sy := (dy*aRe - dx*aIm) / aNorm
			r, g, b := sampleBilinearClamp(src, sx, sy)
			idx := (y*sfaceInputSize + x) * 3
			out.pix[idx] = r
			out.pix[idx+1] = g
			out.pix[idx+2] = b
		}
	}
	return out
}

// faceCropForPad extracts a square crop around the face, expanded 1.5x and
// reflect-padded outside the frame (matches facenox preprocessing).
func faceCropForPad(img *rgbImage, det detection) *rgbImage {
	maxDim := det.w
	if det.h > maxDim {
		maxDim = det.h
	}
	cropSize := int(math.Round(float64(maxDim) * 1.5))
	if cropSize < 20 {
		cropSize = 20
	}
	centerX := det.x + det.w/2
	centerY := det.y + det.h/2
	x0 := centerX - float32(cropSize)/2
	y0 := centerY - float32(cropSize)/2

	out := &rgbImage{w: cropSize, h: cropSize, pix: make([]uint8, cropSize*cropSize*3)}
	for y := 0; y < cropSize; y++ {
		for x := 0; x < cropSize; x++ {
			r, g, b := sampleBilinearReflect(img, x0+float32(x), y0+float32(y))
			idx := (y*cropSize + x) * 3
			out.pix[idx] = r
			out.pix[idx+1] = g
			out.pix[idx+2] = b
		}
	}
	return out
}

func nmsDetections(dets []detection, iouThreshold float32) []detection {
	sort.SliceStable(dets, func(i, j int) bool { return dets[i].score > dets[j].score })
	kept := make([]detection, 0, len(dets))
	for _, cand := range dets {
		drop := false
		for _, k := range kept {
			if iou(cand, k) > iouThreshold {
				drop = true
				break
			}
		}
		if !drop {
			kept = append(kept, cand)
		}
	}
	return kept
}

func iou(a, b detection) float32 {
	ax2 := a.x + a.w
	ay2 := a.y + a.h
	bx2 := b.x + b.w
	by2 := b.y + b.h
	ix1 := maxF32(a.x, b.x)
	iy1 := maxF32(a.y, b.y)
	ix2 := minF32(ax2, bx2)
	iy2 := minF32(ay2, by2)
	iw := ix2 - ix1
	ih := iy2 - iy1
	if iw <= 0 || ih <= 0 {
		return 0
	}
	inter := iw * ih
	union := a.w*a.h + b.w*b.h - inter
	if union <= 0 {
		return 0
	}
	return inter / union
}

func averageEmbeddings(vecs [][]float32) []float32 {
	if len(vecs) == 0 {
		return nil
	}
	dim := len(vecs[0])
	sum := make([]float32, dim)
	for _, v := range vecs {
		for i := 0; i < dim && i < len(v); i++ {
			sum[i] += v[i]
		}
	}
	normalizeVec(sum)
	return sum
}

func normalizeVec(v []float32) {
	var norm float64
	for _, x := range v {
		norm += float64(x) * float64(x)
	}
	if norm == 0 {
		return
	}
	inv := float32(1 / math.Sqrt(norm))
	for i := range v {
		v[i] *= inv
	}
}

func actionsFromPoses(poses []string) []string {
	present := make(map[string]bool, len(poses))
	for _, pose := range poses {
		if pose != "" {
			present[pose] = true
		}
	}

	order := []string{
		ActionLookStraight,
		ActionLookLeft,
		ActionLookRight,
		ActionLookUp,
		ActionLookDown,
	}

	out := make([]string, 0, len(present))
	for _, action := range order {
		if present[action] {
			out = append(out, action)
		}
	}
	return out
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	cp := append([]float64(nil), values...)
	sort.Float64s(cp)
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[mid]
	}
	return (cp[mid-1] + cp[mid]) / 2
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func maxF32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func minF32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func reflectIndex(i, n int) int {
	if n <= 1 {
		return 0
	}
	for i < 0 || i >= n {
		if i < 0 {
			i = -i
		} else {
			i = 2*n - 2 - i
		}
	}
	return i
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
