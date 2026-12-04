package license

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"

	"tili/app/internal/middleware"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stripe/stripe-go/v84"
	"github.com/stripe/stripe-go/v84/webhook"
)

type Handler struct {
	service      *Service
	tokenChecker middleware.TokenVersionChecker
}

func NewHandler(service *Service, tokenChecker middleware.TokenVersionChecker) *Handler {
	return &Handler{
		service:      service,
		tokenChecker: tokenChecker,
	}
}

func (h *Handler) RegisterRoutes(router *gin.Engine) {
	accountRoutes := router.Group("/licences")
	accountRoutes.Use(middleware.AccountAuthMiddleware(h.tokenChecker))
	{
		accountRoutes.GET("", h.GetLicences)
		accountRoutes.POST("payment", h.CreatePaymentLink)
		accountRoutes.POST("refund", h.RefundLicense)
		accountRoutes.GET("/:id", h.GetByID)   // GET /licences/:id
		accountRoutes.DELETE("/:id", h.Delete) // DELETE /licences/:id
		accountRoutes.PUT("/:id", h.Update)    // PUT /licences/:id
	}
	router.POST("/api/webhooks/stripe", h.HandleStripeWebhook)
}

// GetLicences retrieves all licences for the current account
// @Summary      Get my licences
// @Description  Returns all licences belonging to the currently authenticated account.
// @Tags         licence
// @Accept       json
// @Produce      json
// @Security     AccountToken
// @Success      200  {array}   Licence
// @Failure      500  {object}  map[string]interface{}
// @Router       /licences [get]
func (h *Handler) GetLicences(c *gin.Context) {
	accountID, err := uuid.Parse(c.GetString("accountID"))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid account ID"})
		return
	}
	licences, err := h.service.GetByAccountID(c.Request.Context(), accountID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, licences)
}

type PaymentLinkResponse struct {
	URL string `json:"url"`
}

// CreatePaymentLink creates a new payment link to buy a licence for the current account
// @Summary      Create a payment link
// @Description  Creates a new payment link for the authenticated account.
// @Tags         licence
// @Accept       json
// @Produce      json
// @Security     AccountToken
// @Param        body body      CreatePaymentLinkInput true "Payment link creation payload"
// @Success      201  {object}  PaymentLinkResponse
// @Failure      400  {object}  map[string]interface{}
// @Failure      500  {object}  map[string]interface{}
// @Router       /licences/payment [post]
func (h *Handler) CreatePaymentLink(c *gin.Context) {
	accountID, err := uuid.Parse(c.GetString("accountID"))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid account ID"})
		return
	}
	customerID := c.GetString("customerID")

	var input CreatePaymentLinkInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	url, err := h.service.CreatePaymentLink(c.Request.Context(), accountID, customerID, input)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, PaymentLinkResponse{URL: url})
}

// RefundLicense refunds a licence and removes the dependent store and profiles.
// @Summary      Refund a licence
// @Description  Refunds the specified licence and deletes the associated store and profiles.
// @Tags         licence
// @Accept       json
// @Produce      json
// @Security     AccountToken
// @Param        licenceId query     string true "Licence UUID"
// @Success      204
// @Failure      400  {object}  map[string]interface{}
// @Failure      403  {object}  map[string]interface{}
// @Failure      404  {object}  map[string]interface{}
// @Failure      500  {object}  map[string]interface{}
// @Router       /licences/refund [post]
func (h *Handler) RefundLicense(c *gin.Context) {
	accountID, err := uuid.Parse(c.GetString("accountID"))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid account ID"})
		return
	}
	licenceIDStr := c.Query("licenceId")
	if licenceIDStr == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing licenceId query parameter"})
		return
	}

	licenceID, err := uuid.Parse(licenceIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid licence ID"})
		return
	}

	if err := h.service.Refund(c.Request.Context(), accountID, licenceID); err != nil {
		if errors.Is(err, ErrLicenceNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "licence not found"})
			return
		}
		if errors.Is(err, ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "you are not the owner of this licence"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.Status(http.StatusNoContent)
}

// HandleStripeWebhook processes incoming Stripe webhook events, specifically handling completed checkout sessions to create licences.
// @Summary      Handle Stripe webhook
// @Description  Endpoint to receive and process Stripe webhook events, creating licences upon successful checkout sessions.
// @Tags         licence
// @Accept       json
// @Produce      json
// @Param        body body      string true "Raw Stripe webhook payload"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]interface{}
// @Failure      503  {object}  map[string]interface{}
// @Router       /api/webhooks/stripe [post]
func (h *Handler) HandleStripeWebhook(c *gin.Context) {
	const MaxBodyBytes = int64(65536)
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, MaxBodyBytes)
	payload, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Erreur de lecture"})
		return
	}

	sigHeader := c.GetHeader("Stripe-Signature")
	endpointSecret := os.Getenv("STRIPE_WEBHOOK_SECRET")

	event, err := webhook.ConstructEvent(payload, sigHeader, endpointSecret)
	if err != nil {
		log.Printf("webhook verify error: %v", err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Signature invalide"})
		return
	}

	if event.Type == "checkout.session.completed" {
		var session stripe.CheckoutSession
		err := json.Unmarshal(event.Data.Raw, &session)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Erreur parsing JSON"})
			return
		}

		accountIDStr, ok := session.Metadata["account_id"]
		if !ok || accountIDStr == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Metadata account_id manquante ou invalide"})
			return
		}
		accountID, errConv := uuid.Parse(accountIDStr)
		if errConv != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Metadata account_id invalide"})
			return
		}
		offer, ok := session.Metadata["offer"]
		if !ok || offer == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Metadata offer manquante ou invalide"})
			return
		}

		var durationDays int
		switch offer {
		case "mensuel":
			durationDays = 32
		case "semestriel":
			durationDays = 184
		case "annuel":
			durationDays = 367
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": "Offre invalide"})
			return
		}

		input := CreateLicenceInput{
			DurationDays: durationDays,
			Transaction:  session.ID,
		}

		_, err = h.service.Create(c.Request.Context(), accountID, input)
		if err != nil {
			fmt.Printf("Erreur création licence: %v\n", err)
		}
	}

	if event.Type == "customer.subscription.deleted" {
		var sub stripe.Subscription
		err := json.Unmarshal(event.Data.Raw, &sub)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Erreur parsing JSON"})
			return
		}
		if sub.ID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "subscription id manquant"})
			return
		}
		if err := h.service.DeleteByStripeSubscriptionID(c.Request.Context(), sub.ID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}
	c.Status(http.StatusOK)
}

// GetByID retrieves a licence by its ID
// @Summary      Get a licence by ID
// @Description  Returns the details of a specific licence. Only the owner can access it.
// @Tags         licence
// @Accept       json
// @Produce      json
// @Security     AccountToken
// @Param        id  path      string  true  "Licence UUID"
// @Success      200  {object}  Licence
// @Failure      400  {object}  map[string]interface{}
// @Failure      403  {object}  map[string]interface{}
// @Failure      404  {object}  map[string]interface{}
// @Router       /licences/{id} [get]
func (h *Handler) GetByID(c *gin.Context) {
	accountID, err := uuid.Parse(c.GetString("accountID"))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid account ID"})
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid licence ID"})
		return
	}

	lic, err := h.service.GetByID(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, ErrLicenceNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "licence not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if lic.AccountID != accountID {
		c.JSON(http.StatusForbidden, gin.H{"error": "you are not the owner of this licence"})
		return
	}
	c.JSON(http.StatusOK, lic)
}

// Delete removes a licence
// @Summary      Delete a licence
// @Description  Deletes a licence by its ID. Only the owner can delete it.
// @Tags         licence
// @Accept       json
// @Produce      json
// @Security     AccountToken
// @Param        id  path      string  true  "Licence UUID"
// @Success      204
// @Failure      400  {object}  map[string]interface{}
// @Failure      403  {object}  map[string]interface{}
// @Failure      404  {object}  map[string]interface{}
// @Failure      500  {object}  map[string]interface{}
// @Router       /licences/{id} [delete]
func (h *Handler) Delete(c *gin.Context) {
	accountID, err := uuid.Parse(c.GetString("accountID"))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid account ID"})
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid licence ID"})
		return
	}

	if err := h.service.Delete(c.Request.Context(), accountID, id); err != nil {
		if errors.Is(err, ErrLicenceNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "licence not found"})
			return
		}
		if errors.Is(err, ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "you are not the owner of this licence"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}

// Update modifies an existing licence
// @Summary      Update a licence
// @Description  Updates the transaction reference or active status of a licence. Only the owner can update it.
// @Tags         licence
// @Accept       json
// @Produce      json
// @Security     AccountToken
// @Param        id   path      string             true  "Licence UUID"
// @Param        body body      UpdateLicenceInput true  "Licence update payload"
// @Success      200  {object}  Licence
// @Failure      400  {object}  map[string]interface{}
// @Failure      403  {object}  map[string]interface{}
// @Failure      404  {object}  map[string]interface{}
// @Failure      500  {object}  map[string]interface{}
// @Router       /licences/{id} [put]
func (h *Handler) Update(c *gin.Context) {
	accountID, err := uuid.Parse(c.GetString("accountID"))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid account ID"})
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid licence ID"})
		return
	}

	var input UpdateLicenceInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	lic, err := h.service.Update(c.Request.Context(), accountID, id, input)
	if err != nil {
		if errors.Is(err, ErrLicenceNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "licence not found"})
			return
		}
		if errors.Is(err, ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "you are not the owner of this licence"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, lic)
}
