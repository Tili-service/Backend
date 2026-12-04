package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/stripe/stripe-go/v84"
	"github.com/stripe/stripe-go/v84/customer"

	"tili/app/internal/account"
	"tili/app/internal/token"
	"tili/app/pkg/email"

	"github.com/google/uuid"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrEmailExists        = errors.New("email already exists")
	ErrInvalidToken       = errors.New("invalid token")
)

type AccountServices interface {
	GenerateTokens(ctx context.Context, accountID uuid.UUID) (token.TokensResponse, error)
	GetByID(ctx context.Context, id uuid.UUID) (*account.Account, error)
}

type Service struct {
	repo           *Repository
	accountService AccountServices
	emailClient    email.Sender
}

func NewService(repo *Repository, accountService AccountServices, emailClient email.Sender) *Service {
	return &Service{
		repo:           repo,
		accountService: accountService,
		emailClient:    emailClient,
	}
}

func (s *Service) Create(ctx context.Context, input RegistrationInput) (token.TokensResponse, error) {
	normalizedEmail := strings.ToLower(strings.TrimSpace(input.Email))
	trimmedName := strings.TrimSpace(input.Name)

	_, err := s.repo.FindByEmail(ctx, normalizedEmail)
	if err == nil {
		return token.TokensResponse{}, ErrEmailExists
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return token.TokensResponse{}, err
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		return token.TokensResponse{}, err
	}

	params := &stripe.CustomerParams{
		Params: stripe.Params{Context: ctx},
		Name:   stripe.String(trimmedName),
		Email:  stripe.String(normalizedEmail),
	}

	c, err := customer.New(params)
	if err != nil {
		return token.TokensResponse{}, fmt.Errorf("erreur lors de la création du client Stripe: %w", err)
	}
	acc := &account.Account{
		Email:            normalizedEmail,
		Password:         string(hashed),
		Name:             trimmedName,
		TokenVersion:     1,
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
		return token.TokensResponse{}, fmt.Errorf("erreur lors de la création du compte: %w", err)
	}

	if s.emailClient != nil {
		go s.sendWelcomeEmail(trimmedName, normalizedEmail)
	}

	tokens, err := s.accountService.GenerateTokens(ctx, acc.AccountID)
	if err != nil {
		log.Printf("Token generation error: %v", err)
		return token.TokensResponse{}, fmt.Errorf("failed to generate tokens: %w", err)
	}

	return tokens, nil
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

func (s *Service) Login(ctx context.Context, input LoginInput) (token.TokensResponse, error) {
	normalizedEmail := strings.ToLower(strings.TrimSpace(input.Email))

	acc, err := s.repo.FindByEmail(ctx, normalizedEmail)
	if err != nil {
		return token.TokensResponse{}, ErrInvalidCredentials
	}

	if err := bcrypt.CompareHashAndPassword([]byte(acc.Password), []byte(input.Password)); err != nil {
		return token.TokensResponse{}, ErrInvalidCredentials
	}

	tokens, err := s.accountService.GenerateTokens(ctx, acc.AccountID)
	if err != nil {
		log.Printf("Token generation error: %v", err)
		return token.TokensResponse{}, fmt.Errorf("failed to generate tokens: %w", err)
	}

	return tokens, nil
}

func (s *Service) RefreshTokens(ctx context.Context, refreshToken string) (token.TokensResponse, error) {
	hashedToken := token.HashToken(refreshToken)

	rt, err := s.repo.FindByRefreshTokenHash(ctx, hashedToken)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return token.TokensResponse{}, ErrInvalidToken
		}
		return token.TokensResponse{}, fmt.Errorf("failed to find refresh token: %w", err)
	}

	if time.Now().After(rt.ExpiresAt) {
		_ = s.repo.DeleteRefreshToken(ctx, rt)
		return token.TokensResponse{}, ErrInvalidToken
	}

	acc, err := s.accountService.GetByID(ctx, rt.AccountID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			_ = s.repo.DeleteRefreshToken(ctx, rt)
			return token.TokensResponse{}, ErrInvalidToken
		}
		return token.TokensResponse{}, fmt.Errorf("failed to get account: %w", err)
	}

	if acc.TokenVersion != rt.TokenVersion {
		_ = s.repo.DeleteRefreshToken(ctx, rt)
		return token.TokensResponse{}, ErrInvalidToken
	}

	tokens, err := s.accountService.GenerateTokens(ctx, rt.AccountID)
	if err != nil {
		return token.TokensResponse{}, fmt.Errorf("failed to generate tokens: %w", err)
	}

	if err := s.repo.DeleteRefreshToken(ctx, rt); err != nil {
		return token.TokensResponse{}, fmt.Errorf("failed to delete old refresh token: %w", err)
	}

	return tokens, nil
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

func (s *Service) GetByID(ctx context.Context, id uuid.UUID) (*account.Account, error) {
	return s.repo.FindByID(ctx, id)
}
