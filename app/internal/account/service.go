package account

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/redis/go-redis/v9"
	"github.com/stripe/stripe-go/v84"
	"github.com/stripe/stripe-go/v84/customer"

	"tili/app/internal/profile"
	"tili/app/internal/store"
	"tili/app/internal/token"
	"tili/app/pkg/email"

	"github.com/google/uuid"
)

var (
	ErrAccountNotFound    = errors.New("account not found")
	ErrEmailExists        = errors.New("email already exists")
	ErrInvalidPassword    = errors.New("invalid password")
	ErrInvalidResetToken  = errors.New("invalid or expired token")
	passwordResetTokenTTL = 15 * time.Minute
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

func (s *Service) Create(ctx context.Context, input RegistrationInput) (*Account, error) {
	normalizedEmail := strings.ToLower(strings.TrimSpace(input.Email))
	trimmedName := strings.TrimSpace(input.Name)

	_, err := s.repo.FindByEmail(ctx, normalizedEmail)
	if err == nil {
		return nil, ErrEmailExists
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}

	params := &stripe.CustomerParams{
		Params: stripe.Params{Context: ctx},
		Name:   stripe.String(trimmedName),
		Email:  stripe.String(normalizedEmail),
	}

	c, err := customer.New(params)
	if err != nil {
		return nil, fmt.Errorf("erreur lors de la création du client Stripe: %w", err)
	}
	acc := &Account{
		Email:            normalizedEmail,
		Password:         string(hashed),
		Name:             trimmedName,
		StripeCustomerID: c.ID,
	}
	err = s.repo.Create(ctx, acc)
	if err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if _, delErr := customer.Del(c.ID, &stripe.CustomerParams{
			Params: stripe.Params{Context: cleanupCtx},
		}); delErr != nil {
			log.Printf("Warning: failed to delete orphan Stripe customer %s: %v", c.ID, delErr)
		}
		return nil, fmt.Errorf("erreur lors de la création du compte: %w", err)
	}

	if s.emailClient != nil {
		go s.sendWelcomeEmail(trimmedName, normalizedEmail)
	}

	return acc, nil
}

func (s *Service) sendWelcomeEmail(name, recipientEmail string) {
	content, err := email.GetWelcomeEmailContent(name, recipientEmail)
	if err != nil {
		log.Printf("Warning: erreur lors de la génération de l'email de bienvenue: %v", err)
		return
	}
	if err := s.emailClient.SendEmail(recipientEmail, "Bienvenue chez Tili !", content); err != nil {
		log.Printf("Warning: erreur lors de l'envoi de l'email de bienvenue: %v", err)
	}
}

func (s *Service) Login(ctx context.Context, input LoginInput) (*Account, []store.Store, error) {
	normalizedEmail := strings.ToLower(strings.TrimSpace(input.Email))

	acc, err := s.repo.FindByEmail(ctx, normalizedEmail)
	if err != nil {
		return nil, nil, errors.New("invalid email or password")
	}

	if err := bcrypt.CompareHashAndPassword([]byte(acc.Password), []byte(input.Password)); err != nil {
		return nil, nil, errors.New("invalid email or password")
	}

	stores, err := s.storeService.FindByBuyerID(ctx, acc.AccountID)
	if err != nil {
		return nil, nil, err
	}

	return acc, stores, nil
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

	rawToken, err := token.GenerateResetToken()
	if err != nil {
		return err
	}

	hashedToken := token.HashToken(rawToken)

	err = s.repo.AddTokenInCache(ctx, hashedToken, acc.AccountID, passwordResetTokenTTL)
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

	err = s.repo.UpdatePassword(ctx, accountID, string(hashed))
	if err != nil {
		return fmt.Errorf("failed to update password: %w", err)
	}

	return nil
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

func (s *Service) ResetPassword(ctx context.Context, id uuid.UUID, input ResetPasswordInput) error {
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

	return s.repo.UpdatePassword(ctx, id, string(hashed))
}
