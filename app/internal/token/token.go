package token

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"tili/app/internal/utils"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

var secretKey = []byte(os.Getenv("JWT_SECRET_KEY"))

type AccessLevel int

const (
	SuperAdmin AccessLevel = 1
	Admin      AccessLevel = 2
	Manager    AccessLevel = 3
	UserLevel  AccessLevel = 4
)

type ProfileClaims struct {
	ProfileID   uuid.UUID
	Name        string
	LevelAccess int
	StoreID     uuid.UUID
}

func CreateAccountToken(accountID uuid.UUID, name, email string, customerID string, tokenVersion int) (string, error) {
	t := jwt.NewWithClaims(jwt.SigningMethodHS256,
		jwt.MapClaims{
			"accountID":    accountID.String(),
			"name":         name,
			"email":        email,
			"customerID":   customerID,
			"tokenVersion": tokenVersion,
			"type":         "account",
			"iat":          time.Now().Unix(),
			"exp":          time.Now().Add(utils.EnvDuration("TTL_ACCESS_TOKEN", time.Minute, 5)).Unix(),
		})

	tokenString, err := t.SignedString(secretKey)
	if err != nil {
		return "", fmt.Errorf("failed to sign account token: %w", err)
	}
	return tokenString, nil
}

func GenerateRandomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate random bytes: %w", err)
	}
	return hex.EncodeToString(b), nil
}

func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func ValidateAccountToken(tokenString string) (JWTAccountClaims, error) {
	tokenString = strings.TrimSpace(strings.TrimPrefix(tokenString, "Bearer "))

	var claims JWTAccountClaims
	t, err := jwt.ParseWithClaims(tokenString, &claims, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return secretKey, nil
	})
	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return JWTAccountClaims{}, fmt.Errorf("token has expired: %w", err)
		}
		return JWTAccountClaims{}, fmt.Errorf("invalid token: %w", err)
	}
	if !t.Valid {
		return JWTAccountClaims{}, fmt.Errorf("token is not valid")
	}
	if claims.AccountID == uuid.Nil {
		return JWTAccountClaims{}, fmt.Errorf("missing accountID in token")
	}

	return claims, nil
}

func CreateProfileToken(profileID uuid.UUID, name string, levelAccess int, storeID uuid.UUID) (string, error) {
	t := jwt.NewWithClaims(jwt.SigningMethodHS256,
		jwt.MapClaims{
			"profileID":   profileID.String(),
			"name":        name,
			"levelAccess": levelAccess,
			"storeID":     storeID,
			"type":        "profile",
			"exp":         time.Now().Add(time.Hour * 12).Unix(),
		})

	tokenString, err := t.SignedString(secretKey)
	if err != nil {
		return "", fmt.Errorf("failed to sign profile token: %w", err)
	}
	return tokenString, nil
}

func ValidateProfileToken(tokenString string) (ProfileClaims, error) {
	tokenString = strings.TrimPrefix(tokenString, "Bearer ")

	t, err := jwt.ParseWithClaims(tokenString, &jwt.MapClaims{}, func(t *jwt.Token) (interface{}, error) {
		return secretKey, nil
	})
	if err != nil {
		return ProfileClaims{}, fmt.Errorf("invalid token: %w", err)
	}
	if !t.Valid {
		return ProfileClaims{}, fmt.Errorf("token is not valid")
	}

	claims, ok := t.Claims.(*jwt.MapClaims)
	if !ok {
		return ProfileClaims{}, fmt.Errorf("invalid claims")
	}

	profileID, ok := (*claims)["profileID"].(string)
	if !ok {
		return ProfileClaims{}, fmt.Errorf("profileID not found in token")
	}

	levelAccess, ok := (*claims)["levelAccess"].(float64)
	if !ok {
		return ProfileClaims{}, fmt.Errorf("levelAccess not found in token")
	}

	storeID, ok := (*claims)["storeID"].(string)
	if !ok {
		return ProfileClaims{}, fmt.Errorf("storeID not found in token")
	}

	return ProfileClaims{
		ProfileID:   uuid.MustParse(profileID),
		Name:        (*claims)["name"].(string),
		LevelAccess: int(levelAccess),
		StoreID:     uuid.MustParse(storeID),
	}, nil
}
