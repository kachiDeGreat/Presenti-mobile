package services

import (
	"context"
	"errors"
	"time"

	"presenti/internal/models"
	"presenti/internal/repo"

	"github.com/jackc/pgx/v5"
)

type UserService struct {
	userRepo   *repo.AuthRepository
	memberRepo *repo.MemberRepository
	orgRepo    *repo.OrganizationRepository
}

func NewUserService(
	userRepo *repo.AuthRepository,
	memberRepo *repo.MemberRepository,
	orgRepo *repo.OrganizationRepository,
) *UserService {
	return &UserService{
		userRepo:   userRepo,
		memberRepo: memberRepo,
		orgRepo:    orgRepo,
	}
}

func (s *UserService) GetUser(
	ctx context.Context,
	userID string,
) (*models.User, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	return s.userRepo.GetUserByID(ctx, userID)
}

// UserContext is the caller's identity plus their single organization, used by
// GET /users/me so the client never has to list organizations.
type UserContext struct {
	User         *models.User
	Membership   *models.Membership
	Organization *models.Organization
}

func (s *UserService) GetContext(
	ctx context.Context,
	userID string,
) (*UserContext, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	user, err := s.userRepo.GetUserByID(ctx, userID)
	if err != nil {
		return nil, err
	}

	result := &UserContext{User: user}

	member, err := s.memberRepo.GetActiveForUser(ctx, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return result, nil
		}

		return nil, err
	}

	result.Membership = member

	org, err := s.orgRepo.GetByID(ctx, member.OrganizationID.String())
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return result, nil
		}

		return nil, err
	}

	result.Organization = org

	return result, nil
}
