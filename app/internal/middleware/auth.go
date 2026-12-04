package middleware

import (
	"context"
	"log"
	"net/http"

	"tili/app/internal/token"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type TokenVersionChecker interface {
	IsTokenVersionValid(ctx context.Context, accountID uuid.UUID, tokenVersion int) (bool, error)
}

func AccountAuthMiddleware(checker TokenVersionChecker) gin.HandlerFunc {
	return func(c *gin.Context) {
		authorizationHeader := c.GetHeader("Authorization")
		if authorizationHeader == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "missing authorization header"})
			c.Abort()
			return
		}

		claims, err := token.ValidateAccountToken(authorizationHeader)
		if err != nil {
			log.Printf("CLAIM NOT OK: %v", err)
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired token"})
			c.Abort()
			return
		}

		log.Printf("CLAIM OK")

		if checker != nil {
			valid, err := checker.IsTokenVersionValid(c.Request.Context(), claims.AccountID, claims.TokenVersion)
			if err != nil {
				log.Printf("Error checking token version: %v", err)
				c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
				c.Abort()
				return
			}
			if !valid {
				log.Printf("Token version missmatch for account %s: token version %d is not valid", claims.AccountID, claims.TokenVersion)
				c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired token"})
				c.Abort()
				return
			}
		}

		c.Set("accountID", claims.AccountID.String())
		c.Set("customerID", claims.CustomerID)
		c.Set("name", claims.Name)
		c.Set("email", claims.Email)
		c.Next()
	}
}
func ProfileAuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		authorizationHeader := c.GetHeader("Authorization")
		if authorizationHeader == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "missing authorization header"})
			c.Abort()
			return
		}

		claims, err := token.ValidateProfileToken(authorizationHeader)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid profile token"})
			c.Abort()
			return
		}

		c.Set("profileID", claims.ProfileID.String())
		c.Set("name", claims.Name)
		c.Set("accessLevel", claims.LevelAccess)
		c.Set("storeID", claims.StoreID.String())
		c.Next()
	}
}

func LevelAccessRequired(level token.AccessLevel) gin.HandlerFunc {
	return func(c *gin.Context) {
		accessLevel := c.GetInt("accessLevel")

		if accessLevel == 0 {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "access level not found in token"})
			c.Abort()
			return
		}
		if accessLevel > int(level) {
			c.JSON(http.StatusForbidden, gin.H{"error": "insufficient permissions"})
			c.Abort()
			return
		}
		c.Next()
	}
}
