package account

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

type Account struct {
	bun.BaseModel `bun:"table:account,alias:a" swaggerignore:"true"`

	AccountID        uuid.UUID `bun:"account_id,pk,type:uuid,default:gen_random_uuid()" json:"account_id"`
	Email            string    `bun:"email,unique,notnull"                 json:"email"`
	Password         string    `bun:"password,notnull"                     json:"-"`
	Name             string    `bun:"name,notnull"                         json:"name"`
	StripeCustomerID string    `bun:"stripe_customer_id"                   json:"-"`
	TokenVersion     int       `bun:"token_version,default:1"              json:"-"`
	CreatedAt        time.Time `bun:"created_at,default:current_timestamp" json:"created_at"`
}

type RefreshToken struct {
	bun.BaseModel `bun:"table:refresh_tokens,alias:rt" swaggerignore:"true"`

	ID           uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()" json:"-"`
	AccountID    uuid.UUID `bun:"account_id,type:uuid,notnull"              json:"-"`
	TokenHash    string    `bun:"token_hash,notnull"                        json:"-"`
	TokenVersion int       `bun:"token_version,notnull"                     json:"-"`
	ExpiresAt    time.Time `bun:"expires_at,notnull"                        json:"-"`
	CreatedAt    time.Time `bun:"created_at,default:current_timestamp"      json:"-"`
}

type UpdateAccountInput struct {
	Name  *string `json:"name,omitempty"`
	Email *string `json:"email,omitempty" binding:"required,email"`
}

type UpdatePasswordInput struct {
	OldPassword string `json:"old_password" binding:"required"`
	NewPassword string `json:"new_password" binding:"required,min=6"`
}

type UpdatePasswordResponse struct {
	Message      string `json:"message" example:"password updated successfully"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

type ResetPasswordTokenInput struct {
	Email string `json:"email" binding:"required,email"`
}

type ResetPasswordTokenCheckInput struct {
	Token string `json:"token" binding:"required"`
}

type ResetPasswordInputWithToken struct {
	Token    string `json:"token" binding:"required"`
	Password string `json:"password" binding:"required,min=6"`
}

type ErrorResponse struct {
	Error string `json:"error" example:"invalid input"`
}
