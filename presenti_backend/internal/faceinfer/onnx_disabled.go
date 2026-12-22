//go:build !onnx

package faceinfer

import "fmt"

func newONNXEngine(
	modelVersion string,
	modelsDir string,
	ffmpegPath string,
	frameCount int,
	ortLibPath string,
) (Engine, error) {
	return nil, fmt.Errorf("face service was built without ONNX support; rebuild with -tags onnx and libonnxruntime")
}
