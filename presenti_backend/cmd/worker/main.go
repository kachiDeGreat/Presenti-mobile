package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"presenti/internal/config"
	"presenti/internal/db"
	"presenti/internal/repo"
	"presenti/internal/services"
	"presenti/internal/services/mail"
	"presenti/internal/tasks"

	"github.com/hibiken/asynq"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("Failed to load config", "error", err)
		os.Exit(1)
	}

	pool, err := db.Connect(cfg.DbUrl)
	if err != nil {
		slog.Error("Failed to connect to db", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	mailCfg := mail.MailConfig{
		Host:     cfg.SMTPHost,
		Port:     cfg.SMTPPort,
		Username: cfg.SMTPUser,
		Password: cfg.SMTPPass,
		TLS:      cfg.SMTPTLS,
		From:     cfg.MailFrom,
	}
	mailService, err := mail.NewMailService(mailCfg)
	if err != nil {
		slog.Error("Failed to setup Mail Service", "error", err)
		os.Exit(1)
	}

	authRepo := repo.NewAuthRepository(pool)
	faceRepo := repo.NewFaceRepository(pool)

	faceAnalyzer := services.NewHTTPFaceAnalyzer(cfg.FaceServiceURL, cfg.FaceInternalToken)
	faceService := services.NewFaceService(faceRepo, faceAnalyzer, cfg, nil)

	mux := asynq.NewServeMux()
	emailHandler := tasks.NewEmailHandler(authRepo, mailService)
	mux.HandleFunc(tasks.TypeSendEmail, emailHandler.HandleSendEmail)
	faceHandler := tasks.NewFaceHandler(faceService)
	mux.HandleFunc(tasks.TypeFaceAnalyze, faceHandler.HandleAnalyze)

	redisOpt, err := asynq.ParseRedisURI(cfg.RedisUrl)
	if err != nil {
		slog.Error("Failed to parse Redis URL", "error", err)
		os.Exit(1)
	}

	server := asynq.NewServer(
		redisOpt,
		asynq.Config{
			Queues: map[string]int{
				tasks.QueueEmails: 1,
				tasks.QueueFace:   1,
				"default":         1,
			},
		},
	)

	ctx, stop := signal.NotifyContext(
		context.Background(),
		syscall.SIGINT,
		syscall.SIGTERM,
	)
	defer stop()

	go runCleanup(ctx, authRepo, faceRepo)

	serverErr := make(chan error, 1)

	go func() {
		slog.Info("Starting worker")
		serverErr <- server.Run(mux)
	}()

	select {
	case err := <-serverErr:
		if err != nil {
			slog.Error("Worker stopped", "error", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		slog.Info("Shutting down worker...")
		server.Shutdown()
	}

	slog.Info("Worker stopped")
}

func runCleanup(ctx context.Context, authRepo *repo.AuthRepository, faceRepo *repo.FaceRepository) {
	run := func() {
		cleanupCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()

		counts, err := authRepo.CleanupExpired(cleanupCtx)
		if err != nil {
			slog.Error("auth cleanup failed", "error", err)
			return
		}

		staleEvidence, err := faceRepo.CleanupStaleEvidence(
			cleanupCtx,
			time.Now().UTC().Add(-1*time.Hour),
		)
		if err != nil {
			slog.Error("face evidence cleanup failed", "error", err)
		}

		slog.Info("auth cleanup complete", "deleted", counts, "stale_face_evidence", staleEvidence)
	}

	run()

	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}
