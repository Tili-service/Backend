package account

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/redis/go-redis/v9"

	"tili/app/internal/profile"
	"tili/app/internal/store"
	"tili/app/internal/token"
	"tili/app/internal/utils"
	"tili/app/pkg/email"

	"github.com/google/uuid"
)

var (
	ErrAccountNotFound    = errors.New("account not found")
	ErrEmailExists        = errors.New("email already exists")
	ErrInvalidPassword    = errors.New("invalid password")
	ErrInvalidResetToken  = errors.New("invalid or expired token")
	PasswordResetTokenTTL = 15 * time.Minute
)

type LicenseDeleter interface {
	DeleteByAccountID(ctx context.Context, accountID uuid.UUID) error
}

type Service struct {
	repo           *Repository
	storeService   *store.Service
	profileService *profile.Service
	licenseService LicenseDeleter
	emailClient    email.Sender
}

func NewService(repo *Repository, storeService *store.Service, profileService *profile.Service, licenseService LicenseDeleter, emailClient email.Sender) *Service {
	return &Service{
		repo:           repo,
		storeService:   storeService,
		profileService: profileService,
		licenseService: licenseService,
		emailClient:    emailClient,
	}
}

func (s *Service) SetLicenseService(licenseService LicenseDeleter) {
	s.licenseService = licenseService
}

func (s *Service) SetStoreService(storeService *store.Service) {
	s.storeService = storeService
}

func (s *Service) ForgotPassword(ctx context.Context, emailAddr string) error {
	normalizedEmail := strings.ToLower(strings.TrimSpace(emailAddr))

	acc, err := s.repo.FindByEmail(ctx, normalizedEmail)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}

	rawToken, err := token.GenerateRandomToken()
	if err != nil {
		return err
	}

	hashedToken := token.HashToken(rawToken)

	err = s.repo.AddTokenInCache(ctx, hashedToken, acc.AccountID, PasswordResetTokenTTL)
	if err != nil {
		return fmt.Errorf("error saving reset token in cache: %w", err)
	}
	frontendURL := os.Getenv("APP_URL")
	resetLink := fmt.Sprintf("%s/reset-password?token=%s", frontendURL, rawToken)
	content, err := email.GetResetPasswordEmailContent(resetLink)
	if err != nil {
		return fmt.Errorf("error generating email content: %w", err)
	}

	err = s.emailClient.SendEmail(acc.Email, "Réinitialisation de votre mot de passe", content)
	if err != nil {
		return fmt.Errorf("error sending reset password email: %w", err)
	}

	return nil
}

func (s *Service) CheckResetToken(ctx context.Context, tokenString string) (uuid.UUID, error) {
	hashedToken := token.HashToken(tokenString)

	accountID, err := s.repo.GetAccountIDByToken(ctx, hashedToken)
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return uuid.Nil, ErrInvalidResetToken
		}
		return uuid.Nil, fmt.Errorf("failed to get reset token from cache: %w", err)
	}

	return accountID, nil
}

func (s *Service) CheckDelResetToken(ctx context.Context, tokenString string) (uuid.UUID, error) {
	hashedToken := token.HashToken(tokenString)

	accountID, err := s.repo.GetDelAccountIDByToken(ctx, hashedToken)
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return uuid.Nil, ErrInvalidResetToken
		}
		return uuid.Nil, fmt.Errorf("failed to consume reset token from cache: %w", err)
	}

	return accountID, nil
}

func (s *Service) ResetPasswordWithToken(ctx context.Context, tokenString string, newPassword string) error {
	accountID, err := s.CheckDelResetToken(ctx, tokenString)
	if err != nil {
		return err
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}

	err = s.repo.ResetPasswordAndRevokeSessions(ctx, accountID, string(hashed))
	if err != nil {
		return fmt.Errorf("failed to update password: %w", err)
	}
	return nil
}

func (s *Service) GenerateTokens(ctx context.Context, accountID uuid.UUID) (token.TokensResponse, error) {
	acc, err := s.repo.FindByID(ctx, accountID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return token.TokensResponse{}, ErrAccountNotFound
		}
		return token.TokensResponse{}, err
	}

	accessToken, err := token.CreateAccountToken(acc.AccountID, acc.Name, acc.Email, acc.StripeCustomerID, acc.TokenVersion)
	if err != nil {
		return token.TokensResponse{}, fmt.Errorf("failed to create access token: %w", err)
	}

	refreshToken, err := token.GenerateRandomToken()
	if err != nil {
		return token.TokensResponse{}, fmt.Errorf("failed to generate refresh token: %w", err)
	}

	hashedRefreshToken := token.HashToken(refreshToken)

	refreshTokenRecord := &RefreshToken{
		AccountID:    acc.AccountID,
		TokenHash:    hashedRefreshToken,
		TokenVersion: acc.TokenVersion,
		ExpiresAt:    time.Now().Add(utils.EnvDuration("TTL_REFRESH_TOKEN", time.Minute, 15*24*time.Hour)),
	}

	err = s.repo.AddRefreshToken(ctx, refreshTokenRecord)
	if err != nil {
		return token.TokensResponse{}, fmt.Errorf("failed to store refresh token in db: %w", err)
	}

	return token.TokensResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
	}, nil
}

func (s *Service) Exists(ctx context.Context, accountID uuid.UUID) (bool, error) {
	_, err := s.repo.FindByID(ctx, accountID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (s *Service) FullDelete(ctx context.Context, id uuid.UUID) error {
	stores, err := s.storeService.FindByBuyerID(ctx, id)
	if err != nil {
		return errors.New("failed to find stores")
	}

	for _, st := range stores {
		if err := s.profileService.DeleteByStoreID(ctx, st.StoreID); err != nil {
			return err
		}
		if err := s.storeService.Delete(ctx, st.StoreID); err != nil {
			return err
		}
	}

	if err := s.licenseService.DeleteByAccountID(ctx, id); err != nil {
		return err
	}

	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}

	return nil
}

func (s *Service) Update(ctx context.Context, id uuid.UUID, input UpdateAccountInput) (*Account, error) {
	acc, err := s.repo.FindByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrAccountNotFound
		}
		return nil, err
	}
	if input.Name != nil {
		acc.Name = strings.TrimSpace(*input.Name)
	}
	if input.Email != nil {
		normalizedEmail := strings.ToLower(strings.TrimSpace(*input.Email))
		if normalizedEmail != acc.Email {
			existing, err := s.repo.FindByEmail(ctx, normalizedEmail)
			if err == nil && existing.AccountID != acc.AccountID {
				return nil, ErrEmailExists
			}
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
		}
		acc.Email = normalizedEmail
	}
	return s.repo.Update(ctx, acc)
}

func (s *Service) GetByID(ctx context.Context, id uuid.UUID) (*Account, error) {
	return s.repo.FindByID(ctx, id)
}

func (s *Service) UpdatePassword(ctx context.Context, id uuid.UUID, input UpdatePasswordInput) error {
	acc, err := s.repo.FindByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrAccountNotFound
		}
		return err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(acc.Password), []byte(input.OldPassword)); err != nil {
		return ErrInvalidPassword
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(input.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	err = s.repo.ResetPasswordAndRevokeSessions(ctx, id, string(hashed))
	if err != nil {
		return err
	}

	return nil
}

func (s *Service) IsTokenVersionValid(ctx context.Context, accountID uuid.UUID, tokenVersion int) (bool, error) {
	//TODO: Optimize this by caching the token version in Redis to avoid hitting the database for every request.
	dbVersion, err := s.repo.GetTokenVersion(ctx, accountID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}

	return dbVersion == tokenVersion, nil
}
