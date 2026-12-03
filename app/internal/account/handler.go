package account

import (
	"errors"
	"log"
	"net/http"

	"github.com/google/uuid"

	"tili/app/internal/middleware"
	"tili/app/internal/token"

	"github.com/gin-gonic/gin"
)

type Handler struct {
	service                   *Service
	forgotPasswordMiddlewares []gin.HandlerFunc
}

func NewHandler(service *Service, forgotPasswordMiddlewares ...gin.HandlerFunc) *Handler {
	return &Handler{
		service:                   service,
		forgotPasswordMiddlewares: forgotPasswordMiddlewares,
	}
}

func (h *Handler) RegisterRoutes(router *gin.Engine) {
	accountRoutes := router.Group("/account")
	{
		accountRoutes.POST("", h.Create)      // POST /account
		accountRoutes.POST("/login", h.Login) // POST /account/login

		forgotPasswordHandlers := append([]gin.HandlerFunc{}, h.forgotPasswordMiddlewares...)
		forgotPasswordHandlers = append(forgotPasswordHandlers, h.ForgotPassword)
		accountRoutes.POST("/forgot-password", forgotPasswordHandlers...) // POST /account/forgot-password

		accountRoutes.POST("/token-password-check", h.TokenPasswordCheck)      // POST /account/token-password-check
		accountRoutes.POST("/reset-forgot-password", h.ResetPasswordWithToken) // POST /account/reset-forgot-password

		protected := accountRoutes.Group("")
		protected.Use(middleware.AccountAuthMiddleware())
		{
			protected.GET("", h.GetAccount)                    // GET /account
			protected.DELETE("", h.Delete)                     // DELETE /account
			protected.PUT("", h.Update)                        // PUT /account
			protected.POST("/reset-password", h.ResetPassword) // POST /account/reset-password
		}
	}
}

// Create registers a new account
// @Summary      Register a new account
// @Description  Creates a new account. Returns the created account.
// @Tags         account
// @Accept       json
// @Produce      json
// @Param        body body      RegistrationInput true "Account registration payload"
// @Success      201  {object}  Account
// @Failure      400  {object}  map[string]interface{}
// @Failure      409  {object}  map[string]interface{}
// @Failure      500  {object}  map[string]interface{}
// @Router       /account [post]
func (h *Handler) Create(c *gin.Context) {
	var input RegistrationInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	acc, err := h.service.Create(c.Request.Context(), input)
	if err != nil {
		if errors.Is(err, ErrEmailExists) {
			c.JSON(http.StatusConflict, gin.H{"error": ErrEmailExists.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, acc)
}

// Login authenticates an account and returns a token with store list
// @Summary      Account login
// @Description  Authenticates with email/password and returns an account JWT token along with the list of owned stores.
// @Tags         account
// @Accept       json
// @Produce      json
// @Param        body body      LoginInput true "Login payload"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]interface{}
// @Failure      401  {object}  map[string]interface{}
// @Router       /account/login [post]
func (h *Handler) Login(c *gin.Context) {
	var input LoginInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	acc, stores, err := h.service.Login(c.Request.Context(), input)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	}

	accountToken, err := token.CreateAccountToken(acc.AccountID, acc.Name, acc.Email, acc.StripeCustomerID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create token"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"token":   accountToken,
		"account": acc,
		"stores":  stores,
	})
}

// ForgotPassword permit to reset the password of an account by sending an email with a reset link
// @Summary      Forgot password
// @Description  Sends a password reset email to the account's email address.
// @Tags         account
// @Accept       json
// @Produce      json
// @Param        body body      ResetPasswordTokenInput true "Password reset request payload"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]interface{}
// @Failure      404  {object}  map[string]interface{}
// @Failure      429  {object}  map[string]interface{}
// @Failure      500  {object}  map[string]interface{}
// @Router       /account/forgot-password [post]
func (h *Handler) ForgotPassword(c *gin.Context) {
	var input struct {
		Email string `json:"email" binding:"required,email"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	err := h.service.ForgotPassword(c.Request.Context(), input.Email)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		log.Printf("Error when sending token: %v", err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "password reset email sent"})
}

// TokenPasswordCheck checks if a password reset token is valid
// @Summary      Check password reset token
// @Description  Validates a password reset token and returns the associated account ID if valid.
// @Tags         account
// @Accept       json
// @Produce      json
// @Param        token body ResetPasswordTokenCheckInput true "Password reset token"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]interface{}
// @Failure      404  {object}  map[string]interface{}
// @Failure      500  {object}  map[string]interface{}
// @Router       /account/token-password-check [post]
func (h *Handler) TokenPasswordCheck(c *gin.Context) {
	var input struct {
		Token string `json:"token" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	token := input.Token
	if token == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "token is required"})
		return
	}

	_, err := h.service.CheckResetToken(c.Request.Context(), token)
	if err != nil {
		if errors.Is(err, ErrInvalidResetToken) {
			c.JSON(http.StatusNotFound, gin.H{"error": "invalid or expired token"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		log.Printf("Error when checking token: %v", err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"status": "valid"})
}

// ResetPasswordWithToken changes the password of the account using the provided reset token
// @Summary      Reset password
// @Description  Resets the account password using a valid reset token.
// @Tags         account
// @Accept       json
// @Produce      json
// @Param        body body      ResetPasswordInputWithToken true "Password reset payload with token"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]interface{}
// @Failure      404  {object}  map[string]interface{}
// @Failure      500  {object}  map[string]interface{}
// @Router       /account/reset-forgot-password [post]
func (h *Handler) ResetPasswordWithToken(c *gin.Context) {
	var input ResetPasswordInputWithToken
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	err := h.service.ResetPasswordWithToken(c.Request.Context(), input.Token, input.Password)
	if err != nil {
		if errors.Is(err, ErrInvalidResetToken) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid or expired token"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		log.Printf("Error resetting password with token: %v", err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "password reset successfully"})
}

// GetAccount retrieves the current account information
// @Summary      Get current account
// @Description  Retrieves the account information of the currently authenticated user.
// @Tags         account
// @Accept       json
// @Produce      json
// @Security     AccountToken
// @Success      200  {object}  Account
// @Failure      500  {object}  map[string]interface{}
// @Router       /account [get]
func (h *Handler) GetAccount(c *gin.Context) {
	accountID, err := uuid.Parse(c.GetString("accountID"))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid account ID"})
		return
	}
	acc, err := h.service.GetByID(c.Request.Context(), accountID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to retrieve account"})
		return
	}
	c.JSON(http.StatusOK, acc)
}

// Delete removes the current account and all related data
// @Summary      Delete account
// @Description  Deletes the currently authenticated account along with all licences, stores, and profiles.
// @Tags         account
// @Accept       json
// @Produce      json
// @Security     AccountToken
// @Success      204
// @Failure      404  {object}  map[string]interface{}
// @Failure      500  {object}  map[string]interface{}
// @Router       /account [delete]
func (h *Handler) Delete(c *gin.Context) {
	accountID, err := uuid.Parse(c.GetString("accountID"))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid account ID"})
		return
	}

	exist, err := h.service.Exists(c.Request.Context(), accountID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !exist {
		c.JSON(http.StatusNotFound, gin.H{"error": "account not found"})
		return
	}

	if err := h.service.FullDelete(c.Request.Context(), accountID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusNoContent, nil)
}

// Update modifies the current account information
// @Summary      Update account
// @Description  Updates the name and/or email of the currently authenticated account.
// @Tags         account
// @Accept       json
// @Produce      json
// @Security     AccountToken
// @Param        body body      UpdateAccountInput true "Account update payload"
// @Success      200  {object}  Account
// @Failure      400  {object}  map[string]interface{}
// @Failure      404  {object}  map[string]interface{}
// @Failure      409  {object}  map[string]interface{}
// @Failure      500  {object}  map[string]interface{}
// @Router       /account [put]
func (h *Handler) Update(c *gin.Context) {
	accountID, err := uuid.Parse(c.GetString("accountID"))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid account ID"})
		return
	}
	var input UpdateAccountInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	acc, err := h.service.Update(c.Request.Context(), accountID, input)
	if err != nil {
		if errors.Is(err, ErrAccountNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, ErrEmailExists) {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, acc)
}

// ResetPassword changes the password of the currently authenticated account
// @Summary      Change account password
// @Description  Changes the password of the currently authenticated account. Requires the current password.
// @Tags         account
// @Accept       json
// @Produce      json
// @Security     AccountToken
// @Param        body body      ResetPasswordInput true "Password change payload"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]interface{}
// @Failure      401  {object}  map[string]interface{}
// @Failure      404  {object}  map[string]interface{}
// @Failure      500  {object}  map[string]interface{}
// @Router       /account/reset-password [post]
func (h *Handler) ResetPassword(c *gin.Context) {
	accountID, err := uuid.Parse(c.GetString("accountID"))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid account ID"})
		return
	}
	var input ResetPasswordInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	err = h.service.ResetPassword(c.Request.Context(), accountID, input)
	if err != nil {
		if errors.Is(err, ErrAccountNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, ErrInvalidPassword) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid password"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "password updated successfully"})
}
