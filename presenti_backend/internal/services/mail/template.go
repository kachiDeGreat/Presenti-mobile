package mail

import (
	"bytes"
	"embed"
	"html/template"
)

//go:embed templates/*.html
var emailTemplates embed.FS

type VerificationEmailData struct {
	FirstName       string
	OTP             string
	VerificationURL string
}

type PasswordResetEmailData struct {
	FirstName string
	ResetURL  string
}

type WelcomeEmailData struct {
	FirstName   string
	RoleLabel   string
	RoleBlurb   string
	ActionLabel string
	ActionURL   string
}

func RenderVerificationEmail(data VerificationEmailData) (string, error) {
	tmpl, err := template.ParseFS(
		emailTemplates,
		"templates/verification.html",
	)
	if err != nil {
		return "", err
	}

	var body bytes.Buffer

	if err := tmpl.Execute(&body, data); err != nil {
		return "", err
	}

	return body.String(), nil
}

func RenderPasswordResetEmail(data PasswordResetEmailData) (string, error) {
	tmpl, err := template.ParseFS(
		emailTemplates,
		"templates/password_reset.html",
	)
	if err != nil {
		return "", err
	}

	var body bytes.Buffer

	if err := tmpl.Execute(&body, data); err != nil {
		return "", err
	}

	return body.String(), nil
}

func RenderWelcomeEmail(data WelcomeEmailData) (string, error) {
	tmpl, err := template.ParseFS(
		emailTemplates,
		"templates/welcome.html",
	)
	if err != nil {
		return "", err
	}

	var body bytes.Buffer

	if err := tmpl.Execute(&body, data); err != nil {
		return "", err
	}

	return body.String(), nil
}
