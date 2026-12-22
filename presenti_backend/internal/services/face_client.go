package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"presenti/internal/faceinfer"
)

// FaceAnalyzer is the API side of the internal inference service. Tests can
// substitute a fake implementation.
type FaceAnalyzer interface {
	Analyze(ctx context.Context, filename string, video []byte) (*faceinfer.AnalyzeResult, error)
}

type HTTPFaceAnalyzer struct {
	baseURL string
	token   string
	client  *http.Client
}

func NewHTTPFaceAnalyzer(baseURL string, token string) *HTTPFaceAnalyzer {
	return &HTTPFaceAnalyzer{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		client:  &http.Client{Timeout: 25 * time.Second},
	}
}

func (a *HTTPFaceAnalyzer) Analyze(
	ctx context.Context,
	filename string,
	video []byte,
) (*faceinfer.AnalyzeResult, error) {
	if strings.TrimSpace(a.baseURL) == "" {
		return nil, fmt.Errorf("face service url is not configured")
	}

	if filename == "" {
		filename = "evidence.mp4"
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return nil, err
	}
	if _, err := part.Write(video); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		a.baseURL+"/v1/analyze",
		&body,
	)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if a.token != "" {
		req.Header.Set("X-Internal-Token", a.token)
	}

	res, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	payload, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("face service returned %d: %s", res.StatusCode, strings.TrimSpace(string(payload)))
	}

	var result faceinfer.AnalyzeResult
	if err := json.Unmarshal(payload, &result); err != nil {
		return nil, err
	}

	return &result, nil
}
