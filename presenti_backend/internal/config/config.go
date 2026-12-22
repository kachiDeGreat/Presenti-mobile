package config

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type RateLimits struct {
	GlobalPerMinute    int
	OnboardingPerHour  int
	LoginPerMinute     int
	RegisterPerHour    int
	ResendPerHour      int
	VerifyPer10Minutes int
	ForgotPerHour      int
	ResetPerHour       int
	RefreshPerMinute   int
	LogoutPerMinute    int
}

type Config struct {
	Env  string
	Port string

	DbUrl    string
	RedisUrl string

	SMTPHost string
	SMTPPort int
	SMTPUser string
	SMTPPass string
	SMTPTLS  bool
	MailFrom string

	JWTSecret string
	OTPSecret string
	AppUrl    string

	// GoogleClientID is the OAuth *web/server* client ID used to validate the
	// audience of Google ID tokens submitted by the mobile app.
	GoogleClientID string

	TrustedProxies     []string
	CORSAllowedOrigins []string
	EnableSwagger      bool
	MaxBodyBytes       int64

	RateLimits RateLimits

	// Face verification (server-authoritative, separate inference service).
	FaceServiceURL         string
	FaceInternalToken      string
	FaceEncryptionKey      []byte
	FaceModelVersion       string
	FaceMatchThreshold     float64
	FaceLivenessThreshold  float64
	FaceMaxUploadBytes     int64
	FaceChallengeTTL       time.Duration
	FaceVerificationTTL    time.Duration
	FaceChallengePerMinute int
	FaceVerifyPerMinute    int
	FaceEnrollPerHour      int
}

func (c *Config) IsProduction() bool {
	return strings.EqualFold(c.Env, "production")
}

func Load() (*Config, error) {
	if err := godotenv.Load(); err != nil {
		slog.Info("No .env file found; using environment variables")
	}

	smtpPort, err := strconv.Atoi(getEnv("SMTP_PORT", "1025"))
	if err != nil {
		return nil, fmt.Errorf("invalid SMTP_PORT: %w", err)
	}

	smtpTLS, err := strconv.ParseBool(getEnv("SMTP_TLS", "false"))
	if err != nil {
		return nil, fmt.Errorf("invalid SMTP_TLS: %w", err)
	}

	env := strings.ToLower(getEnv("APP_ENV", "development"))

	enableSwagger := env != "production"
	if raw := os.Getenv("ENABLE_SWAGGER"); raw != "" {
		enableSwagger, err = strconv.ParseBool(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid ENABLE_SWAGGER: %w", err)
		}
	}

	maxBodyBytes := int64(1 << 20) // 1 MiB
	if raw := os.Getenv("MAX_BODY_BYTES"); raw != "" {
		maxBodyBytes, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || maxBodyBytes <= 0 {
			return nil, fmt.Errorf("invalid MAX_BODY_BYTES: %q", raw)
		}
	}

	rateLimits := defaultRateLimits(env)

	if rateLimits.GlobalPerMinute, err = envInt("RATE_LIMIT_GLOBAL_PER_MINUTE", rateLimits.GlobalPerMinute); err != nil {
		return nil, err
	}
	if rateLimits.OnboardingPerHour, err = envInt("RATE_LIMIT_ONBOARDING_PER_HOUR", rateLimits.OnboardingPerHour); err != nil {
		return nil, err
	}
	if rateLimits.LoginPerMinute, err = envInt("RATE_LIMIT_LOGIN_PER_MINUTE", rateLimits.LoginPerMinute); err != nil {
		return nil, err
	}
	if rateLimits.RegisterPerHour, err = envInt("RATE_LIMIT_REGISTER_PER_HOUR", rateLimits.RegisterPerHour); err != nil {
		return nil, err
	}
	if rateLimits.ResendPerHour, err = envInt("RATE_LIMIT_RESEND_PER_HOUR", rateLimits.ResendPerHour); err != nil {
		return nil, err
	}
	if rateLimits.VerifyPer10Minutes, err = envInt("RATE_LIMIT_VERIFY_PER_10_MINUTES", rateLimits.VerifyPer10Minutes); err != nil {
		return nil, err
	}
	if rateLimits.ForgotPerHour, err = envInt("RATE_LIMIT_FORGOT_PER_HOUR", rateLimits.ForgotPerHour); err != nil {
		return nil, err
	}
	if rateLimits.ResetPerHour, err = envInt("RATE_LIMIT_RESET_PER_HOUR", rateLimits.ResetPerHour); err != nil {
		return nil, err
	}
	if rateLimits.RefreshPerMinute, err = envInt("RATE_LIMIT_REFRESH_PER_MINUTE", rateLimits.RefreshPerMinute); err != nil {
		return nil, err
	}
	if rateLimits.LogoutPerMinute, err = envInt("RATE_LIMIT_LOGOUT_PER_MINUTE", rateLimits.LogoutPerMinute); err != nil {
		return nil, err
	}

	jwtSecret := firstNonEmpty(os.Getenv("JWT_SECRET"), os.Getenv("JWTSecret"))
	if len(jwtSecret) < 32 {
		return nil, fmt.Errorf("JWT secret must be set and at least 32 bytes")
	}

	otpSecret := os.Getenv("OTP_SECRET")
	if len(otpSecret) < 32 {
		return nil, fmt.Errorf("OTP_SECRET must be set and at least 32 bytes")
	}

	faceKeyRaw := strings.TrimSpace(os.Getenv("FACE_ENCRYPTION_KEY"))
	if faceKeyRaw == "" {
		if strings.EqualFold(env, "production") {
			return nil, fmt.Errorf("FACE_ENCRYPTION_KEY must be set in production")
		}
		// Development-only deterministic key so local runs and tests work
		// without storing a secret in the repo.
		sum := sha256.Sum256([]byte("presenti-dev-face-key:" + otpSecret))
		faceKeyRaw = hex.EncodeToString(sum[:])
	}
	faceKey, err := decodeFaceKey(faceKeyRaw)
	if err != nil {
		return nil, err
	}

	faceMatchThreshold, err := envFloat("FACE_MATCH_THRESHOLD", 0.363)
	if err != nil {
		return nil, err
	}
	faceLivenessThreshold, err := envFloat("FACE_LIVENESS_THRESHOLD", 0.75)
	if err != nil {
		return nil, err
	}

	faceMaxUploadBytes := int64(8 << 20)
	if raw := strings.TrimSpace(os.Getenv("FACE_MAX_UPLOAD_BYTES")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			return nil, fmt.Errorf("invalid FACE_MAX_UPLOAD_BYTES: %q", raw)
		}
		faceMaxUploadBytes = parsed
	}

	faceChallengeTTL, err := envSeconds("FACE_CHALLENGE_TTL_SECONDS", 300)
	if err != nil {
		return nil, err
	}
	faceVerificationTTL, err := envSeconds("FACE_VERIFICATION_TTL_SECONDS", 120)
	if err != nil {
		return nil, err
	}

	faceChallengePerMinute := 30
	if strings.EqualFold(env, "production") {
		faceChallengePerMinute = 10
	}
	if faceChallengePerMinute, err = envInt("FACE_CHALLENGE_PER_MINUTE", faceChallengePerMinute); err != nil {
		return nil, err
	}
	faceVerifyPerMinute := 30
	if strings.EqualFold(env, "production") {
		faceVerifyPerMinute = 10
	}
	if faceVerifyPerMinute, err = envInt("FACE_VERIFY_PER_MINUTE", faceVerifyPerMinute); err != nil {
		return nil, err
	}
	faceEnrollPerHour := 30
	if strings.EqualFold(env, "production") {
		faceEnrollPerHour = 10
	}
	if faceEnrollPerHour, err = envInt("FACE_ENROLL_PER_HOUR", faceEnrollPerHour); err != nil {
		return nil, err
	}

	dbURL := firstNonEmpty(os.Getenv("DATABASE_URL"), os.Getenv("DB_URL"))
	if dbURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}

	config := &Config{
		Env:                env,
		Port:               getEnv("PORT", "8000"),
		DbUrl:              dbURL,
		RedisUrl:           firstNonEmpty(os.Getenv("REDIS_URL"), os.Getenv("RedisUrl"), "redis://localhost:6379/0"),
		SMTPHost:           getEnv("SMTP_HOST", "localhost"),
		SMTPPort:           smtpPort,
		SMTPUser:           os.Getenv("SMTP_USERNAME"),
		SMTPPass:           os.Getenv("SMTP_PASSWORD"),
		SMTPTLS:            smtpTLS,
		MailFrom:           firstNonEmpty(os.Getenv("MAIL_FROM"), os.Getenv("SMTP_FROM"), "Presenti <noreply@presenti.local>"),
		JWTSecret:          jwtSecret,
		OTPSecret:          otpSecret,
		AppUrl:             firstNonEmpty(os.Getenv("APP_URL"), os.Getenv("AppUrl"), "http://localhost:3000"),
		GoogleClientID:     os.Getenv("GOOGLE_CLIENT_ID"),
		TrustedProxies:     splitList(os.Getenv("TRUSTED_PROXIES")),
		CORSAllowedOrigins: splitListWithDefault(os.Getenv("CORS_ALLOWED_ORIGINS"), "http://localhost:3000"),
		EnableSwagger:      enableSwagger,
		MaxBodyBytes:       maxBodyBytes,
		RateLimits:         rateLimits,

		FaceServiceURL:         firstNonEmpty(os.Getenv("FACE_SERVICE_URL"), "http://127.0.0.1:8082"),
		FaceInternalToken:      os.Getenv("FACE_INTERNAL_TOKEN"),
		FaceEncryptionKey:      faceKey,
		FaceModelVersion:       firstNonEmpty(os.Getenv("FACE_MODEL_VERSION"), "yunet-2026may+sface-2021dec+minifas-128-v1"),
		FaceMatchThreshold:     faceMatchThreshold,
		FaceLivenessThreshold:  faceLivenessThreshold,
		FaceMaxUploadBytes:     faceMaxUploadBytes,
		FaceChallengeTTL:       faceChallengeTTL,
		FaceVerificationTTL:    faceVerificationTTL,
		FaceChallengePerMinute: faceChallengePerMinute,
		FaceVerifyPerMinute:    faceVerifyPerMinute,
		FaceEnrollPerHour:      faceEnrollPerHour,
	}

	return config, nil
}

// decodeFaceKey accepts a 64-char hex string or standard base64 encoding of a
// 32-byte AES-256 key.
func decodeFaceKey(raw string) ([]byte, error) {
	if decoded, err := hex.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded, nil
	}
	if decoded, err := base64.StdEncoding.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded, nil
	}

	return nil, fmt.Errorf("FACE_ENCRYPTION_KEY must be 32 bytes as 64-char hex or base64")
}

func splitList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}

	parts := strings.Split(raw, ",")
	values := make([]string, 0, len(parts))

	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			values = append(values, part)
		}
	}

	return values
}

func splitListWithDefault(raw, fallback string) []string {
	values := splitList(raw)
	if len(values) == 0 {
		return []string{fallback}
	}
	return values
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}

	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("invalid %s: %q", key, raw)
	}

	return value, nil
}

func envFloat(key string, fallback float64) (float64, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}

	value, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %q", key, raw)
	}

	return value, nil
}

func envSeconds(key string, fallback int) (time.Duration, error) {
	value, err := envInt(key, fallback)
	if err != nil {
		return 0, err
	}

	return time.Duration(value) * time.Second, nil
}

func defaultRateLimits(env string) RateLimits {
	if strings.EqualFold(env, "production") {
		return RateLimits{
			GlobalPerMinute:    120,
			OnboardingPerHour:  20,
			LoginPerMinute:     10,
			RegisterPerHour:    5,
			ResendPerHour:      5,
			VerifyPer10Minutes: 20,
			ForgotPerHour:      5,
			ResetPerHour:       10,
			RefreshPerMinute:   30,
			LogoutPerMinute:    30,
		}
	}

	return RateLimits{
		GlobalPerMinute:    300,
		OnboardingPerHour:  100,
		LoginPerMinute:     60,
		RegisterPerHour:    20,
		ResendPerHour:      20,
		VerifyPer10Minutes: 100,
		ForgotPerHour:      20,
		ResetPerHour:       30,
		RefreshPerMinute:   120,
		LogoutPerMinute:    120,
	}
}
