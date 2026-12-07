package services

import (
	"context"
	"errors"
	"strings"
	"time"

	"presenti/internal/models"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/api/idtoken"
)

// GoogleIdentity is the subset of the verified ID token this service uses.
type GoogleIdentity struct {
	Subject       string
	Email         string
	EmailVerified bool
	FirstName     string
	LastName      string
}

// GoogleVerifier validates Google ID tokens against the configured audience.
// Signature, issuer, audience and expiry are all checked by idtoken.Validate.
type GoogleVerifier struct {
	clientID string
}

func NewGoogleVerifier(clientID string) *GoogleVerifier {
	return &GoogleVerifier{clientID: strings.TrimSpace(clientID)}
}

// Enabled reports whether a Google client ID has been configured.
func (v *GoogleVerifier) Enabled() bool {
	return v != nil && v.clientID != ""
}

func (v *GoogleVerifier) Verify(
	ctx context.Context,
	idToken string,
) (*GoogleIdentity, error) {
	if !v.Enabled() {
		return nil, ErrGoogleDisabled
	}

	payload, err := idtoken.Validate(ctx, idToken, v.clientID)
	if err != nil {
		return nil, ErrGoogleTokenInvalid
	}

	email, _ := payload.Claims["email"].(string)
	email = normalizeEmail(email)

	if email == "" || payload.Subject == "" {
		return nil, ErrGoogleTokenInvalid
	}

	verified, _ := payload.Claims["email_verified"].(bool)
	if !verified {
		return nil, ErrGoogleEmailUnverified
	}

	firstName, _ := payload.Claims["given_name"].(string)
	lastName, _ := payload.Claims["family_name"].(string)

	if firstName == "" {
		if name, ok := payload.Claims["name"].(string); ok {
			parts := strings.Fields(name)
			if len(parts) > 0 {
				firstName = parts[0]
			}
			if len(parts) > 1 {
				lastName = strings.Join(parts[1:], " ")
			}
		}
	}

	return &GoogleIdentity{
		Subject:       payload.Subject,
		Email:         email,
		EmailVerified: verified,
		FirstName:     firstName,
		LastName:      lastName,
	}, nil
}

// LoginWithGoogle verifies an ID token and returns the account with fresh
// tokens. Accounts are created on first sign-in using the requested role.
func (s *AuthService) LoginWithGoogle(
	ctx context.Context,
	idToken string,
	requestedRole string,
) (*models.User, *models.LoggedInResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	identity, err := s.google.Verify(ctx, idToken)
	if err != nil {
		return nil, nil, err
	}

	user, err := s.authRepo.GetUserByGoogleSub(ctx, identity.Subject)
	switch {
	case err == nil:
		// Existing Google account: nothing to do.

	case errors.Is(err, pgx.ErrNoRows):
		user, err = s.resolveGoogleAccount(ctx, identity, requestedRole)
		if err != nil {
			return nil, nil, err
		}

	default:
		return nil, nil, err
	}

	if !user.Verified {
		return nil, nil, ErrEmailNotVerified
	}

	if !user.Active {
		return nil, nil, ErrAccountDisabled
	}

	tokens, err := s.issueTokens(ctx, user, true)
	if err != nil {
		return nil, nil, err
	}

	s.sendWelcomeEmail(ctx, user)

	return user, tokens, nil
}

// resolveGoogleAccount links a Google subject to an existing email account, or
// creates a brand new verified account.
func (s *AuthService) resolveGoogleAccount(
	ctx context.Context,
	identity *GoogleIdentity,
	requestedRole string,
) (*models.User, error) {
	existing, err := s.authRepo.GetUserByEmail(ctx, identity.Email)
	if err == nil {
		if err := s.authRepo.LinkGoogleAccount(
			ctx,
			existing.ID.String(),
			identity.Subject,
		); err != nil {
			return nil, err
		}

		existing.GoogleSub = &identity.Subject
		existing.Verified = true
		existing.Active = true

		return existing, nil
	}

	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	role := requestedRole
	if !models.IsValidRole(role) {
		role = models.RoleWorkforceMember
	}

	// Google accounts never authenticate with a password, but the column is
	// NOT NULL: store a random, unusable hash instead of an empty string.
	randomSecret, err := s.utilService.GenerateVerificationToken()
	if err != nil {
		return nil, err
	}

	passwordHash, err := bcrypt.GenerateFromPassword([]byte(randomSecret), bcryptCost)
	if err != nil {
		return nil, err
	}

	firstName := strings.TrimSpace(identity.FirstName)
	if firstName == "" {
		firstName = strings.Split(identity.Email, "@")[0]
	}

	lastName := strings.TrimSpace(identity.LastName)
	if lastName == "" {
		lastName = "."
	}

	sub := identity.Subject

	return s.authRepo.CreateGoogleUser(ctx, &models.User{
		FirstName:    firstName,
		LastName:     lastName,
		Email:        identity.Email,
		PasswordHash: string(passwordHash),
		Role:         role,
		GoogleSub:    &sub,
		Active:       true,
		Verified:     true,
	})
}
