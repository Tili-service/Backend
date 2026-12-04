package token

import (
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type JWTAccountClaims struct {
	jwt.RegisteredClaims
	AccountID    uuid.UUID `json:"accountID"`
	Name         string    `json:"name"`
	Email        string    `json:"email"`
	CustomerID   string    `json:"customerID,omitempty"`
	TokenVersion int       `json:"tokenVersion"`
}
