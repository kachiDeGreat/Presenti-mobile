package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"presenti/internal/faceinfer"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
)

// The face inference service is an internal-only HTTP service. The public API
// validates authentication, challenges, limits and encryption; this service
// only turns uploaded evidence (video) into model output and holds no user data.
func main() {
	if err := godotenv.Load(); err != nil {
		slog.Info("No .env file found; using environment variables")
	}

	env := strings.ToLower(getEnv("APP_ENV", "development"))
	port := getEnv("PORT_FACE", getEnv("FACE_PORT", "8082"))
	engineKind := getEnv("FACE_ENGINE", "dev")
	modelVersion := getEnv("FACE_MODEL_VERSION", "yunet-2026may+sface-2021dec+minifas-128-v1")
	modelsDir := getEnv("FACE_MODELS_DIR", "./models")
	ffmpegPath := getEnv("FACE_FFMPEG_BIN", "ffmpeg")
	ortLibPath := os.Getenv("FACE_ONNXRUNTIME_LIB")
	frameCount, _ := strconv.Atoi(getEnv("FACE_FRAME_COUNT", "36"))
	internalToken := os.Getenv("FACE_INTERNAL_TOKEN")
	maxUpload := int64(16 << 20)
	if raw := strings.TrimSpace(os.Getenv("FACE_MAX_UPLOAD_BYTES")); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && parsed > 0 {
			maxUpload = parsed
		}
	}

	if env == "production" && strings.EqualFold(engineKind, "dev") {
		slog.Error("FACE_ENGINE=dev is not allowed in production")
		os.Exit(1)
	}

	engine, err := faceinfer.NewEngine(engineKind, modelVersion, modelsDir, ffmpegPath, frameCount, ortLibPath)
	if err != nil {
		slog.Error("Failed to initialise face engine", "error", err)
		os.Exit(1)
	}

	if strings.EqualFold(strings.TrimSpace(engineKind), "dev") {
		slog.Warn("FACE_ENGINE=dev stub is active: every video is accepted and every face matches. Set FACE_ENGINE=onnx to use the real models.")
	}

	if env == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	router := gin.New()
	router.Use(gin.Logger(), gin.Recovery())

	router.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":        "ok",
			"engine":        engineKind,
			"model_version": engine.ModelVersion(),
		})
	})

	analyze := router.Group("/v1")
	if internalToken != "" {
		analyze.Use(func(c *gin.Context) {
			if c.GetHeader("X-Internal-Token") != internalToken {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
				return
			}
			c.Next()
		})
	}
	analyze.POST("/analyze", func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxUpload+4096)

		fileHeader, err := c.FormFile("file")
		if err != nil {
			status := http.StatusBadRequest
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				status = http.StatusRequestEntityTooLarge
			}
			c.JSON(status, gin.H{"error": "a video file is required in the 'file' field"})
			return
		}
		if fileHeader.Size <= 0 || fileHeader.Size > maxUpload {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "video exceeds the maximum upload size"})
			return
		}

		tempPath, err := saveUploadedFile(c, fileHeader)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not store upload"})
			return
		}
		defer os.Remove(tempPath)

		ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
		defer cancel()

		result, err := engine.AnalyzeVideo(ctx, tempPath)
		if err != nil {
			slog.Error("Face analysis failed", "error", err)
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "inference failed"})
			return
		}

		c.JSON(http.StatusOK, result)
	})

	server := &http.Server{
		Addr:              ":" + port,
		Handler:           router,
		ReadTimeout:       15 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		slog.Info("Starting face inference service", "port", port, "engine", engineKind, "model_version", engine.ModelVersion())
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("Face service stopped", "error", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = server.Shutdown(shutdownCtx)
}

func saveUploadedFile(c *gin.Context, header *multipart.FileHeader) (string, error) {
	src, err := header.Open()
	if err != nil {
		return "", err
	}
	defer src.Close()

	ext := filepath.Ext(header.Filename)
	if ext == "" || len(ext) > 8 {
		ext = ".mp4"
	}
	tmp, err := os.CreateTemp("", "presenti-face-*"+ext)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(tmp, io.LimitReader(src, 16<<20)); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return "", err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return "", err
	}

	return tmp.Name(), nil
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
