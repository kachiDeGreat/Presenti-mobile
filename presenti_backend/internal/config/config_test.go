package config

import (
	"os"
	"strings"
	"testing"
)

const (
	testJWT = "0123456789abcdef0123456789abcdef"
	testOTP = "abcdef0123456789abcdef0123456789"
)

var rateLimitEnvKeys = []string{
	"RATE_LIMIT_GLOBAL_PER_MINUTE",
	"RATE_LIMIT_ONBOARDING_PER_HOUR",
	"RATE_LIMIT_LOGIN_PER_MINUTE",
	"RATE_LIMIT_REGISTER_PER_HOUR",
	"RATE_LIMIT_RESEND_PER_HOUR",
	"RATE_LIMIT_VERIFY_PER_10_MINUTES",
	"RATE_LIMIT_FORGOT_PER_HOUR",
	"RATE_LIMIT_RESET_PER_HOUR",
	"RATE_LIMIT_REFRESH_PER_MINUTE",
	"RATE_LIMIT_LOGOUT_PER_MINUTE",
}

func setRequiredEnv(t *testing.T) {
	t.Helper()

	t.Setenv("APP_ENV", "development")
	t.Setenv("JWT_SECRET", testJWT)
	t.Setenv("OTP_SECRET", testOTP)
	t.Setenv("FACE_ENCRYPTION_KEY", "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	t.Setenv("DATABASE_URL", "postgres://presenti:presenti@localhost:5432/presenti")
	t.Setenv("REDIS_URL", "redis://localhost:6379/0")

	for _, key := range rateLimitEnvKeys {
		t.Setenv(key, "")
	}
}

func unsetEnv(t *testing.T, key string) {
	t.Helper()

	value, present := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("unset %s: %v", key, err)
	}

	t.Cleanup(func() {
		if present {
			_ = os.Setenv(key, value)
		} else {
			_ = os.Unsetenv(key)
		}
	})
}

func TestLoadValidConfig(t *testing.T) {
	setRequiredEnv(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.JWTSecret != testJWT {
		t.Fatal("jwt secret not loaded")
	}
	if cfg.OTPSecret != testOTP {
		t.Fatal("otp secret not loaded")
	}
	if cfg.Env != "development" {
		t.Fatalf("env = %q", cfg.Env)
	}
	if cfg.Port != "8000" {
		t.Fatalf("port = %q", cfg.Port)
	}
	if len(cfg.CORSAllowedOrigins) != 1 ||
		cfg.CORSAllowedOrigins[0] != "http://localhost:3000" {
		t.Fatalf("cors defaults = %#v", cfg.CORSAllowedOrigins)
	}
	if cfg.MaxBodyBytes != 1<<20 {
		t.Fatalf("max body = %d", cfg.MaxBodyBytes)
	}
	if !cfg.EnableSwagger {
		t.Fatal("swagger should be enabled in development by default")
	}

	assertDevelopmentRateLimits(t, cfg.RateLimits)
}

func assertDevelopmentRateLimits(t *testing.T, limits RateLimits) {
	t.Helper()

	want := RateLimits{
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

	if limits != want {
		t.Fatalf("development rate limits = %#v, want %#v", limits, want)
	}
}

func TestLoadRejectsShortJWTSecret(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("JWT_SECRET", "too-short")

	if _, err := Load(); err == nil {
		t.Fatal("expected an error for a short JWT secret")
	}
}

func TestLoadRejectsMissingOTPSecret(t *testing.T) {
	setRequiredEnv(t)
	unsetEnv(t, "OTP_SECRET")

	if _, err := Load(); err == nil {
		t.Fatal("expected an error for a missing OTP secret")
	}
}

func TestLoadLegacyEnvFallback(t *testing.T) {
	setRequiredEnv(t)
	unsetEnv(t, "JWT_SECRET")
	t.Setenv("JWTSecret", testJWT)
	t.Setenv("AppUrl", "http://legacy.local")
	unsetEnv(t, "APP_URL")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.JWTSecret != testJWT {
		t.Fatal("legacy JWTSecret fallback failed")
	}
	if cfg.AppUrl != "http://legacy.local" {
		t.Fatalf("legacy AppUrl fallback = %q", cfg.AppUrl)
	}
}

func TestProductionDefaults(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("APP_ENV", "production")
	unsetEnv(t, "ENABLE_SWAGGER")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if !cfg.IsProduction() {
		t.Fatal("expected production mode")
	}
	if cfg.EnableSwagger {
		t.Fatal("swagger must default to disabled in production")
	}

	want := RateLimits{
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
	if cfg.RateLimits != want {
		t.Fatalf("production rate limits = %#v, want %#v", cfg.RateLimits, want)
	}
}

func TestTrustedProxiesAndCORSListParsing(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("TRUSTED_PROXIES", "10.0.0.0/8, 192.168.1.0/24")
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://a.example, https://b.example")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if strings.Join(cfg.TrustedProxies, ",") != "10.0.0.0/8,192.168.1.0/24" {
		t.Fatalf("trusted proxies = %#v", cfg.TrustedProxies)
	}
	if len(cfg.CORSAllowedOrigins) != 2 {
		t.Fatalf("cors origins = %#v", cfg.CORSAllowedOrigins)
	}
}

func TestRateLimitEnvOverrides(t *testing.T) {
	setRequiredEnv(t)

	t.Setenv("RATE_LIMIT_GLOBAL_PER_MINUTE", "500")
	t.Setenv("RATE_LIMIT_ONBOARDING_PER_HOUR", "50")
	t.Setenv("RATE_LIMIT_LOGIN_PER_MINUTE", "40")
	t.Setenv("RATE_LIMIT_REGISTER_PER_HOUR", "30")
	t.Setenv("RATE_LIMIT_RESEND_PER_HOUR", "25")
	t.Setenv("RATE_LIMIT_VERIFY_PER_10_MINUTES", "60")
	t.Setenv("RATE_LIMIT_FORGOT_PER_HOUR", "15")
	t.Setenv("RATE_LIMIT_RESET_PER_HOUR", "12")
	t.Setenv("RATE_LIMIT_REFRESH_PER_MINUTE", "80")
	t.Setenv("RATE_LIMIT_LOGOUT_PER_MINUTE", "70")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	want := RateLimits{
		GlobalPerMinute:    500,
		OnboardingPerHour:  50,
		LoginPerMinute:     40,
		RegisterPerHour:    30,
		ResendPerHour:      25,
		VerifyPer10Minutes: 60,
		ForgotPerHour:      15,
		ResetPerHour:       12,
		RefreshPerMinute:   80,
		LogoutPerMinute:    70,
	}
	if cfg.RateLimits != want {
		t.Fatalf("overridden rate limits = %#v, want %#v", cfg.RateLimits, want)
	}
}

func TestInvalidRateLimitEnv(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("RATE_LIMIT_ONBOARDING_PER_HOUR", "0")

	if _, err := Load(); err == nil {
		t.Fatal("expected an error for a non-positive rate limit")
	}
}
