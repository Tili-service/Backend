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
	"tili/app/pkg/email"

	"github.com/google/uuid"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrEmailExists        = errors.New("email already exists")
)

type GenerateTokens interface {
	GenerateTokens(ctx context.Context, accountID uuid.UUID) (string, string, error)
}

type Service struct {
	repo           *Repository
	generateTokens GenerateTokens
	emailClient    email.Sender
}

func NewService(repo *Repository, accountService GenerateTokens, emailClient email.Sender) *Service {
	return &Service{
		repo:           repo,
		generateTokens: accountService,
		emailClient:    emailClient,
	}
}

func (s *Service) Create(ctx context.Context, input RegistrationInput) (*account.Account, error) {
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

func (s *Service) Login(ctx context.Context, input LoginInput) (*account.Account, error) {
	normalizedEmail := strings.ToLower(strings.TrimSpace(input.Email))

	acc, err := s.repo.FindByEmail(ctx, normalizedEmail)
	if err != nil {
		return nil, ErrInvalidCredentials
	}

	if err := bcrypt.CompareHashAndPassword([]byte(acc.Password), []byte(input.Password)); err != nil {
		return nil, ErrInvalidCredentials
	}

	return acc, nil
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
