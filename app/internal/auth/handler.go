package auth

import (
	"errors"
	"log"
	"net/http"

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
		authRoutes.POST("/refresh", h.Refresh)   // POST /auth/refresh
	}
}

// Create registers a new account
// @Summary      Register a new account
// @Description  Creates a new account. Returns access and refresh tokens upon successful registration.
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        body body      RegistrationInput true "Account registration payload"
// @Success      201  {object}  token.TokensResponse
// @Failure      400  {object}  ErrorResponse
// @Failure      409  {object}  ErrorResponse
// @Failure      500  {object}  ErrorResponse
// @Router       /auth/register [post]
func (h *Handler) Register(c *gin.Context) {
	var input RegistrationInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: "invalid input"})
		return
	}

	tokens, err := h.service.Create(c.Request.Context(), input)
	if err != nil {
		if errors.Is(err, ErrEmailExists) {
			c.JSON(http.StatusConflict, ErrorResponse{Error: ErrEmailExists.Error()})
			return
		}
		log.Printf("Account creation error: %v", err)
		c.JSON(http.StatusInternalServerError, ErrorResponse{Error: "internal server error"})
		return
	}

	c.JSON(http.StatusCreated, tokens)
}

// Login authenticates an account and returns a token with store list
// @Summary      Account login
// @Description  Authenticates with email/password and returns an account access token and refresh token.
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        body body      LoginInput true "Login payload"
// @Success      200  {object}  token.TokensResponse
// @Failure      400  {object}  ErrorResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      500  {object}  ErrorResponse
// @Router       /auth/login [post]
func (h *Handler) Login(c *gin.Context) {
	var input LoginInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: "invalid input"})
		return
	}

	tokens, err := h.service.Login(c.Request.Context(), input)
	if err != nil {
		if errors.Is(err, ErrInvalidCredentials) {
			c.JSON(http.StatusUnauthorized, ErrorResponse{Error: "invalid credentials"})
		} else {
			log.Printf("Login error: %v", err)
			c.JSON(http.StatusInternalServerError, ErrorResponse{Error: "internal server error"})
		}
		return
	}

	c.JSON(http.StatusOK, tokens)
}

// Refresh authenticates an account and returns a token with store list
// @Summary      Refresh access token
// @Description  Refreshes the access token using a valid refresh token. Returns a new access token and refresh token.
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        body body      RefreshInput true "Refresh token payload"
// @Success      200  {object}  token.TokensResponse
// @Failure      401  {object}  ErrorResponse
// @Failure      500  {object}  ErrorResponse
// @Router       /auth/refresh [post]
func (h *Handler) Refresh(c *gin.Context) {
	var input RefreshInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: "invalid input"})
		return
	}

	tokens, err := h.service.RefreshTokens(c.Request.Context(), input.RefreshToken)
	if err != nil {
		if errors.Is(err, ErrInvalidToken) {
			c.JSON(http.StatusUnauthorized, ErrorResponse{Error: ErrInvalidToken.Error()})
			return
		}
		log.Printf("Token refresh error: %v", err)
		c.JSON(http.StatusInternalServerError, ErrorResponse{Error: "internal server error"})
		return
	}

	c.JSON(http.StatusOK, tokens)
}
