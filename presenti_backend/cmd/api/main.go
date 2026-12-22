// @title           Presenti API
// @version         1.0
// @description     Presenti workforce attendance and presence verification API.
// @host            localhost:8000
// @BasePath        /
// @schemes         http https
// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "presenti/docs"
	"presenti/internal/config"
	"presenti/internal/db"
	"presenti/internal/handlers"
	authHandlers "presenti/internal/handlers/auth"
	"presenti/internal/middleware"
	"presenti/internal/models"
	"presenti/internal/repo"
	"presenti/internal/services"
	"presenti/internal/tasks"
	"presenti/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis_rate/v10"
	"github.com/redis/go-redis/v9"

	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

func main() {
	if err := run(); err != nil {
		slog.Error("API stopped with error", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	if cfg.IsProduction() {
		gin.SetMode(gin.ReleaseMode)
	}

	pool, err := db.Connect(cfg.DbUrl)
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close()

	taskService, err := tasks.NewClient(cfg.RedisUrl)
	if err != nil {
		return fmt.Errorf("connect task queue: %w", err)
	}
	defer taskService.Close()

	redisOptions, err := redis.ParseURL(cfg.RedisUrl)
	if err != nil {
		return fmt.Errorf("parse redis url: %w", err)
	}

	redisClient := redis.NewClient(redisOptions)
	defer redisClient.Close()

	pingCtx, pingCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer pingCancel()

	if err := redisClient.Ping(pingCtx).Err(); err != nil {
		return fmt.Errorf("connect redis: %w", err)
	}

	limiter := redis_rate.NewLimiter(redisClient)
	rateLimits := cfg.RateLimits

	utilService := utils.NewUtilService(cfg)
	authRepo := repo.NewAuthRepository(pool)
	orgRepo := repo.NewOrganizationRepository(pool)
	memberRepo := repo.NewMemberRepository(pool)
	attendanceRepo := repo.NewAttendanceRepository(pool)

	authService := services.NewAuthService(
		authRepo,
		taskService,
		utilService,
		cfg,
		redisClient,
	)
	userService := services.NewUserService(authRepo, memberRepo, orgRepo)
	presenceService := services.NewPresenceService()
	faceRepo := repo.NewFaceRepository(pool)
	faceAnalyzer := services.NewHTTPFaceAnalyzer(cfg.FaceServiceURL, cfg.FaceInternalToken)
	faceService := services.NewFaceService(faceRepo, faceAnalyzer, cfg, taskService)
	orgService := services.NewOrganizationService(orgRepo, memberRepo)
	memberService := services.NewMemberService(memberRepo, orgRepo)
	attendanceService := services.NewAttendanceService(
		attendanceRepo,
		memberRepo,
		orgRepo,
		presenceService,
		faceService,
	)

	authHandler := authHandlers.NewAuthHandler(authService)
	userHandler := handlers.NewUserHandler(userService)
	orgHandler := handlers.NewOrganizationHandler(orgService, userService)
	memberHandler := handlers.NewMemberHandler(memberService, userService)
	attendanceHandler := handlers.NewAttendanceHandler(attendanceService)
	faceHandler := handlers.NewFaceHandler(faceService)
	healthHandler := handlers.NewHealthHandler(pool, redisClient)

	router := gin.New()
	router.Use(gin.Logger(), gin.Recovery())
	if err := router.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		return fmt.Errorf("configure trusted proxies: %w", err)
	}
	router.Use(
		middleware.SecurityHeaders(cfg.IsProduction()),
		middleware.CORS(cfg.CORSAllowedOrigins),
		middleware.BodyLimitExcept(cfg.MaxBodyBytes, "/api/v1/face/"),
		middleware.RateLimit(limiter, redis_rate.PerMinute(rateLimits.GlobalPerMinute)),
	)

	router.GET("/livez", healthHandler.Live)
	router.GET("/readyz", healthHandler.Ready)
	router.GET("/health", healthHandler.Ready)
	router.GET("/healthz", healthHandler.Ready)

	v1 := router.Group("/api/v1")

	v1.GET("/", healthHandler.HealthCheck)

	if cfg.EnableSwagger {
		v1.GET("/docs/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	}

	v1.POST("/register",
		middleware.RateLimitWithPrefix(limiter, redis_rate.PerHour(rateLimits.RegisterPerHour), "register"),
		authHandler.Register,
	)
	v1.POST("/resend-verification",
		middleware.RateLimitWithPrefix(limiter, redis_rate.PerHour(rateLimits.ResendPerHour), "resend"),
		authHandler.ResendVerification,
	)
	v1.POST("/login",
		middleware.RateLimitWithPrefix(limiter, redis_rate.PerMinute(rateLimits.LoginPerMinute), "login"),
		authHandler.Login,
	)
	v1.POST("/logout",
		middleware.RateLimitWithPrefix(limiter, redis_rate.PerMinute(rateLimits.LogoutPerMinute), "logout"),
		authHandler.Logout,
	)
	v1.POST("/refresh",
		middleware.RateLimitWithPrefix(limiter, redis_rate.PerMinute(rateLimits.RefreshPerMinute), "refresh"),
		authHandler.Refresh,
	)
	v1.POST("/verify-otp",
		middleware.RateLimitWithPrefix(
			limiter,
			redis_rate.Limit{Rate: rateLimits.VerifyPer10Minutes, Burst: rateLimits.VerifyPer10Minutes, Period: 10 * time.Minute},
			"verify",
		),
		authHandler.VerifyOTPCode,
	)
	v1.POST("/verify-token",
		middleware.RateLimitWithPrefix(
			limiter,
			redis_rate.Limit{Rate: rateLimits.VerifyPer10Minutes, Burst: rateLimits.VerifyPer10Minutes, Period: 10 * time.Minute},
			"verify",
		),
		authHandler.VerifyTokenCode,
	)
	v1.POST("/forgot-password",
		middleware.RateLimitWithPrefix(limiter, redis_rate.PerHour(rateLimits.ForgotPerHour), "forgot"),
		authHandler.ForgotPassword,
	)
	v1.POST("/reset-password",
		middleware.RateLimitWithPrefix(limiter, redis_rate.PerHour(rateLimits.ResetPerHour), "reset"),
		authHandler.ResetPassword,
	)

	// Public: confirm an organization join code before the worker joins.
	v1.GET("/organization-codes/:code", orgHandler.Lookup)

	authenticated := v1.Group("")
	authenticated.Use(middleware.AuthMiddleware(utilService))
	{
		authenticated.POST("/auth/google", authHandler.GoogleLogin)

		authenticated.GET("/users/me", userHandler.GetMe)

		face := authenticated.Group("/face")
		face.Use(middleware.BodyLimit(cfg.FaceMaxUploadBytes + 64*1024))
		{
			face.POST(
				"/challenge",
				middleware.RateLimitWithPrefix(limiter, redis_rate.PerMinute(cfg.FaceChallengePerMinute), "face-challenge"),
				faceHandler.CreateChallenge,
			)
			face.POST(
				"/enroll",
				middleware.RateLimitWithPrefix(limiter, redis_rate.PerHour(cfg.FaceEnrollPerHour), "face-enroll"),
				faceHandler.Enroll,
			)
			face.POST(
				"/verify",
				middleware.RateLimitWithPrefix(limiter, redis_rate.PerMinute(cfg.FaceVerifyPerMinute), "face-verify"),
				faceHandler.Verify,
			)
			face.GET("/jobs/:id", faceHandler.JobStatus)
			face.GET("/status", faceHandler.Status)
			face.DELETE("/enrollment", faceHandler.DeleteEnrollment)
		}

		authenticated.POST(
			"/memberships/join",
			middleware.RequireRole(models.RoleWorkforceMember, models.RoleFieldAdmin),
			memberHandler.Join,
		)

		organizations := authenticated.Group("/organizations")
		{
			organizations.POST(
				"",
				middleware.RequireRole(models.RoleFieldAdmin),
				orgHandler.Create,
			)
			organizations.GET("/me", orgHandler.Me)
			organizations.GET("/:id", orgHandler.Get)
			organizations.PATCH("/:id", orgHandler.Update)
			organizations.PATCH("/:id/anchors", orgHandler.UpdateAnchors)
			organizations.POST("/:id/departments", orgHandler.AddDepartment)
			organizations.GET("/:id/members", memberHandler.List)
			organizations.GET("/:id/attendance", attendanceHandler.OrganizationAttendance)
		}

		members := authenticated.Group("/members")
		{
			members.GET("/:id", memberHandler.Get)
			members.DELETE("/:id", memberHandler.Delete)
			members.PATCH("/:id", memberHandler.Update)
			members.PATCH("/:id/status", memberHandler.UpdateStatus)
			members.POST("/:id/face", memberHandler.EnrollFace)
			members.DELETE("/:id/face", memberHandler.ClearFace)
			members.POST("/:id/reset-device", memberHandler.ResetDevice)
		}

		attendance := authenticated.Group("/attendance")
		{
			attendance.POST("/clock-in", attendanceHandler.ClockIn)
			attendance.POST("/clock-out", attendanceHandler.ClockOut)
			attendance.POST("/sync", attendanceHandler.Sync)
			attendance.GET("/today", attendanceHandler.Today)
			attendance.GET("/mine", attendanceHandler.Mine)
		}
	}

	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadTimeout:       15 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serverErr := make(chan error, 1)

	go func() {
		slog.Info("Starting HTTP server", "port", cfg.Port, "env", cfg.Env)

		if err := server.ListenAndServe(); err != nil &&
			!errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-serverErr:
		return fmt.Errorf("http server: %w", err)
	case <-quit:
		slog.Info("Shutting down server...")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}

	slog.Info("Server stopped")

	return nil
}
