package utils

import (
	"testing"
	"time"

	"presenti/internal/config"
	"presenti/internal/models"

	"github.com/golang-jwt/jwt/v5"
)

const testSecret = "0123456789abcdef0123456789abcdef"

func newTestUtil(t *testing.T) *UtilService {
	t.Helper()

	return NewUtilService(&config.Config{
		JWTSecret: testSecret,
		OTPSecret: "abcdef0123456789abcdef0123456789",
	})
}

func TestAccessAndRefreshTokensAreNotInterchangeable(t *testing.T) {
	util := newTestUtil(t)

	access, err := util.GenerateAccessToken("user-1", models.RoleWorkforceMember, time.Minute)
	if err != nil {
		t.Fatalf("generate access: %v", err)
	}

	refresh, err := util.GenerateRefreshToken("user-1", time.Hour, false)
	if err != nil {
		t.Fatalf("generate refresh: %v", err)
	}

	if _, err := util.ValidateAccessToken(access); err != nil {
		t.Fatalf("access token should validate as access: %v", err)
	}

	if _, err := util.ValidateAccessToken(refresh); err == nil {
		t.Fatal("refresh token must not validate as an access token")
	}

	if _, err := util.ValidateRefreshToken(refresh); err != nil {
		t.Fatalf("refresh token should validate as refresh: %v", err)
	}

	if _, err := util.ValidateRefreshToken(access); err == nil {
		t.Fatal("access token must not validate as a refresh token")
	}
}

func TestTokenRequiresUserID(t *testing.T) {
	util := newTestUtil(t)

	access, err := util.GenerateAccessToken("", models.RoleWorkforceMember, time.Minute)
	if err != nil {
		t.Fatalf("generate access: %v", err)
	}

	if _, err := util.ValidateAccessToken(access); err == nil {
		t.Fatal("token with empty user id must be rejected")
	}
}

func TestExpiredTokenIsRejected(t *testing.T) {
	util := newTestUtil(t)

	access, err := util.GenerateAccessToken("user-1", models.RoleWorkforceMember, -time.Minute)
	if err != nil {
		t.Fatalf("generate access: %v", err)
	}

	if _, err := util.ValidateAccessToken(access); err == nil {
		t.Fatal("expired access token must be rejected")
	}
}

func TestWrongSigningAlgorithmIsRejected(t *testing.T) {
	util := newTestUtil(t)

	claims := AccessClaims{
		UserID:    "user-1",
		TokenType: TokenTypeAccess,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    "presenti",
			Subject:   "user-1",
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS512, claims)

	signed, err := token.SignedString([]byte(testSecret))
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}

	if _, err := util.ValidateAccessToken(signed); err == nil {
		t.Fatal("HS512 token must be rejected")
	}
}

func TestOTPHashAndVerify(t *testing.T) {
	util := newTestUtil(t)

	hash, err := util.HashOTP("123456")
	if err != nil {
		t.Fatalf("hash otp: %v", err)
	}

	ok, err := util.VerifyOTP("123456", hash)
	if err != nil {
		t.Fatalf("verify otp: %v", err)
	}
	if !ok {
		t.Fatal("correct OTP should verify")
	}

	ok, err = util.VerifyOTP("654321", hash)
	if err != nil {
		t.Fatalf("verify wrong otp: %v", err)
	}
	if ok {
		t.Fatal("wrong OTP must not verify")
	}

	other := NewUtilService(&config.Config{
		JWTSecret: testSecret,
		OTPSecret: "ffffffffffffffffffffffffffffffff",
	})

	ok, err = other.VerifyOTP("123456", hash)
	if err != nil {
		t.Fatalf("verify with other secret: %v", err)
	}
	if ok {
		t.Fatal("OTP must not verify with a different secret")
	}
}

func TestTokenHash(t *testing.T) {
	util := newTestUtil(t)

	raw := "some-raw-token"
	hash := util.HashToken(raw)

	if !util.VerifyToken(raw, hash) {
		t.Fatal("matching token should verify")
	}

	if util.VerifyToken("other-token", hash) {
		t.Fatal("different token must not verify")
	}
}
