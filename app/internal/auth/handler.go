package auth

import (
	"errors"
	"log"
	"net/http"
	"tili/app/internal/token"

	"github.com/gin-gonic/gin"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{
		service: service,
	}
}

func (h *Handler) RegisterRoutes(router *gin.Engine) {
	authRoutes := router.Group("/auth")
	{
		authRoutes.POST("/register", h.Register) // POST /auth/register
		authRoutes.POST("/login", h.Login)       // POST /auth/login
	}
}

// Create registers a new account
// @Summary      Register a new account
// @Description  Creates a new account. Returns the created account.
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        body body      RegistrationInput true "Account registration payload"
// @Success      201  {object}  account.Account
// @Failure      400  {object}  ErrorResponse
// @Failure      409  {object}  ErrorResponse
// @Failure      500  {object}  ErrorResponse
// @Router       /auth/register [post]
func (h *Handler) Register(c *gin.Context) {
	var input RegistrationInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid input"})
		return
	}

	acc, err := h.service.Create(c.Request.Context(), input)
	if err != nil {
		if errors.Is(err, ErrEmailExists) {
			c.JSON(http.StatusConflict, gin.H{"error": ErrEmailExists.Error()})
			return
		}
		log.Printf("Account creation error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "intenal server error"})
		return
	}

	accessToken, err := token.CreateAccountToken(acc.AccountID, acc.Name, acc.Email, acc.StripeCustomerID, acc.TokenVersion)
	if err != nil {
		log.Printf("Token creation error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	c.JSON(http.StatusCreated, RegistrationResponse{
		AccessToken:  accessToken,
		RefreshToken: "",
	})
}

// Login authenticates an account and returns a token with store list
// @Summary      Account login
// @Description  Authenticates with email/password and returns an account access token and refresh token.
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        body body      LoginInput true "Login payload"
// @Success      200  {object}  LoginResponse
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      500  {object}  ErrorResponse
// @Router       /auth/login [post]
func (h *Handler) Login(c *gin.Context) {
	var input LoginInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid input"})
		return
	}

	acc, err := h.service.Login(c.Request.Context(), input)
	if err != nil {
		if errors.Is(err, ErrInvalidCredentials) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		} else {
			log.Printf("Login error: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		}
		return
	}

	accountToken, err := token.CreateAccountToken(acc.AccountID, acc.Name, acc.Email, acc.StripeCustomerID, acc.TokenVersion)
	if err != nil {
		log.Printf("Token creation error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	c.JSON(http.StatusOK, LoginResponse{
		AccessToken:  accountToken,
		RefreshToken: "",
	})
}
