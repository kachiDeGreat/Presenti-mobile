package mail

import (
	"strings"
	"testing"
)

func TestRenderVerificationEmail(t *testing.T) {
	body, err := RenderVerificationEmail(VerificationEmailData{
		FirstName:       "Ada",
		OTP:             "123456",
		VerificationURL: "https://example.com/verify",
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}

	for _, want := range []string{"Ada", "123456", "30 minutes", "https://example.com/verify"} {
		if !strings.Contains(body, want) {
			t.Fatalf("verification email missing %q", want)
		}
	}
}

func TestRenderPasswordResetEmail(t *testing.T) {
	body, err := RenderPasswordResetEmail(PasswordResetEmailData{
		FirstName: "Ada",
		ResetURL:  "https://example.com/reset?token=abc",
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}

	for _, want := range []string{"Ada", "30 minutes", "https://example.com/reset?token=abc"} {
		if !strings.Contains(body, want) {
			t.Fatalf("password reset email missing %q", want)
		}
	}
}

func TestRenderWelcomeEmail(t *testing.T) {
	body, err := RenderWelcomeEmail(WelcomeEmailData{
		FirstName:   "Ada",
		RoleLabel:   "a field admin",
		RoleBlurb:   "Create your organization profile.",
		ActionLabel: "Set up your organization",
		ActionURL:   "https://example.com/organizations/new",
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}

	for _, want := range []string{
		"Ada",
		"a field admin",
		"Create your organization profile.",
		"Set up your organization",
		"https://example.com/organizations/new",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("welcome email missing %q", want)
		}
	}
}
