package account

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"golang.org/x/crypto/bcrypt"

	"tili/app/internal/middleware"
	"tili/app/internal/profile"
	"tili/app/internal/store"
	"tili/app/pkg/db"
)

func setupTestDB(t *testing.T) (*bun.DB, sqlmock.Sqlmock) {
	sqldb, mock, err := sqlmock.New()
	assert.NoError(t, err)
	bunDB := bun.NewDB(sqldb, pgdialect.New())
	return bunDB, mock
}

type MockLicenseDeleter struct{}

func (m *MockLicenseDeleter) DeleteByAccountID(ctx context.Context, accountID uuid.UUID) error {
	return nil
}

type MockEmailSender struct{}

func (m *MockEmailSender) SendEmail(recipientEmail, subject, body string) error {
	return nil
}

func setupTestEnv(t *testing.T) (*gin.Engine, sqlmock.Sqlmock, *Service) {
	gin.SetMode(gin.TestMode)
	router := gin.Default()

	bunDB, mock := setupTestDB(t)

	mockDbObj := &db.Db{DB: bunDB}
	repo := NewRepository(mockDbObj)

	storeRepo := store.NewRepository(mockDbObj)
	storeService := store.NewService(storeRepo)
	profileRepo := profile.NewRepository(mockDbObj)
	profileService := profile.NewService(profileRepo)

	licenceService := &MockLicenseDeleter{}
	emailClient := &MockEmailSender{}

	service := NewService(repo, storeService, profileService, licenceService, emailClient)
	handler := NewHandler(service)

	// Middleware stub for GetAccount
	protected := router.Group("/account")
	protected.Use(func(c *gin.Context) {
		c.Set("accountID", "00000000-0000-0000-0000-000000000001") // Force mock account ID string
		c.Next()
	})
	protected.GET("", handler.GetAccount)
	protected.PUT("", handler.Update)

	return router, mock, service
}

func TestHandler_GetAccount(t *testing.T) {
	router, mock, _ := setupTestEnv(t)

	rows := sqlmock.NewRows([]string{"account_id", "email", "name", "password", "stripe_customer_id", "created_at"}).
		AddRow("00000000-0000-0000-0000-000000000001", "test@example.com", "Test User", "pwd", "cus_123", time.Now())

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT "a"."account_id", "a"."email", "a"."password", "a"."name", "a"."stripe_customer_id", "a"."created_at" FROM "account" AS "a" WHERE (account_id = '00000000-0000-0000-0000-000000000001')`)).
		WillReturnRows(rows)

	req, _ := http.NewRequest("GET", "/account", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "test@example.com")
	assert.Contains(t, w.Body.String(), "Test User")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestHandler_Update(t *testing.T) {
	router, mock, _ := setupTestEnv(t)

	rows := sqlmock.NewRows([]string{"account_id", "email", "name", "password", "stripe_customer_id", "created_at"}).
		AddRow("00000000-0000-0000-0000-000000000001", "old@example.com", "Old Name", "pwd", "cus_123", time.Now())

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT "a"."account_id", "a"."email", "a"."password", "a"."name", "a"."stripe_customer_id", "a"."created_at" FROM "account" AS "a" WHERE (account_id = '00000000-0000-0000-0000-000000000001')`)).WillReturnRows(rows)

	mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(email = .+\)$`).WillReturnError(sql.ErrNoRows)

	mock.ExpectExec(regexp.QuoteMeta(`UPDATE "account" AS "a"`)).WillReturnResult(sqlmock.NewResult(1, 1))

	updateData := gin.H{"name": "New Name", "email": "new@example.com"}
	jsonData, _ := json.Marshal(updateData)

	req, _ := http.NewRequest("PUT", "/account", bytes.NewBuffer(jsonData))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "New Name")
	assert.Contains(t, w.Body.String(), "new@example.com")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestHandler_Update_EmailExists(t *testing.T) {
	router, mock, _ := setupTestEnv(t)

	currentRows := sqlmock.NewRows([]string{"account_id", "email", "name", "password", "stripe_customer_id", "created_at"}).
		AddRow("00000000-0000-0000-0000-000000000001", "old@example.com", "Old Name", "pwd", "cus_123", time.Now())
	otherRows := sqlmock.NewRows([]string{"account_id", "email", "name", "password", "stripe_customer_id", "created_at"}).
		AddRow("00000000-0000-0000-0000-000000000002", "taken@example.com", "Other User", "pwd", "cus_456", time.Now())

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT "a"."account_id", "a"."email", "a"."password", "a"."name", "a"."stripe_customer_id", "a"."created_at" FROM "account" AS "a" WHERE (account_id = '00000000-0000-0000-0000-000000000001')`)).WillReturnRows(currentRows)
	mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(email = .+\)$`).WillReturnRows(otherRows)

	updateData := gin.H{"email": "taken@example.com"}
	jsonData, _ := json.Marshal(updateData)

	req, _ := http.NewRequest("PUT", "/account", bytes.NewBuffer(jsonData))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusConflict, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestHandler_Create_BadJSON(t *testing.T) {
	router, _, service := setupTestEnv(t)
	handler := NewHandler(service)
	router.POST("/account/create-test", handler.Create)

	req, _ := http.NewRequest("POST", "/account/create-test", bytes.NewBufferString("{"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_Login_BadJSON(t *testing.T) {
	router, _, service := setupTestEnv(t)
	handler := NewHandler(service)
	router.POST("/account/login-test", handler.Login)

	req, _ := http.NewRequest("POST", "/account/login-test", bytes.NewBufferString("{"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_Delete_NotFound(t *testing.T) {
	router, mock, service := setupTestEnv(t)
	handler := NewHandler(service)

	protected := router.Group("/account")
	protected.Use(func(c *gin.Context) {
		c.Set("accountID", "00000000-0000-0000-0000-000000000001")
		c.Next()
	})
	protected.DELETE("", handler.Delete)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT "a"."account_id", "a"."email", "a"."password", "a"."name", "a"."stripe_customer_id", "a"."created_at" FROM "account" AS "a" WHERE (account_id = '00000000-0000-0000-0000-000000000001')`)).WillReturnError(sql.ErrNoRows)

	req, _ := http.NewRequest("DELETE", "/account", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestHandler_Create_ConflictEmailExists(t *testing.T) {
	router, mock, service := setupTestEnv(t)
	handler := NewHandler(service)
	router.POST("/account/create-conflict", handler.Create)

	rows := sqlmock.NewRows([]string{"account_id", "email", "name", "password", "stripe_customer_id", "created_at"}).
		AddRow("00000000-0000-0000-0000-000000000001", "already@example.com", "Already", "pwd", "cus_123", time.Now())
	mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(email = .+\)$`).WillReturnRows(rows)

	req := httptest.NewRequest("POST", "/account/create-conflict", bytes.NewBufferString(`{"name":"A","email":"already@example.com","password":"secret123"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusConflict, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestHandler_Login_InvalidCredentials(t *testing.T) {
	router, mock, service := setupTestEnv(t)
	handler := NewHandler(service)
	router.POST("/account/login-invalid", handler.Login)

	mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(email = .+\)$`).WillReturnError(sql.ErrNoRows)

	req := httptest.NewRequest("POST", "/account/login-invalid", bytes.NewBufferString(`{"email":"x@y.com","password":"secret123"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestHandler_Login_Success(t *testing.T) {
	router, mock, service := setupTestEnv(t)
	handler := NewHandler(service)
	router.POST("/account/login-success", handler.Login)

	hash, err := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.DefaultCost)
	assert.NoError(t, err)

	accRows := sqlmock.NewRows([]string{"account_id", "email", "name", "password", "stripe_customer_id", "created_at"}).
		AddRow("00000000-0000-0000-0000-000000000001", "test@example.com", "User", string(hash), "cus_123", time.Now())
	mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(email = .+\)$`).WillReturnRows(accRows)

	storeRows := sqlmock.NewRows([]string{"store_id", "name", "buyer_id", "licence_id", "date_creation", "numero_tva", "siret"}).
		AddRow("00000000-0000-0000-0000-000000000002", "Store", "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000000", time.Now(), "", "")
	mock.ExpectQuery(`^SELECT .* FROM "store" AS "s" WHERE \(buyer_id = .+\)$`).WillReturnRows(storeRows)

	req := httptest.NewRequest("POST", "/account/login-success", bytes.NewBufferString(`{"email":"test@example.com","password":"secret123"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestHandler_Update_NotFound(t *testing.T) {
	router, mock, _ := setupTestEnv(t)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT "a"."account_id", "a"."email", "a"."password", "a"."name", "a"."stripe_customer_id", "a"."created_at" FROM "account" AS "a" WHERE (account_id = '00000000-0000-0000-0000-000000000001')`)).WillReturnError(sql.ErrNoRows)

	req := httptest.NewRequest("PUT", "/account", bytes.NewBufferString(`{"name":"X","email":"test@example.com"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func setupResetPasswordRouter(t *testing.T) (*gin.Engine, sqlmock.Sqlmock) {
	router, mock, service := setupTestEnv(t)
	handler := NewHandler(service)

	protected := router.Group("/account")
	protected.Use(func(c *gin.Context) {
		c.Set("accountID", "00000000-0000-0000-0000-000000000001")
		c.Next()
	})
	protected.POST("/reset-password", handler.ResetPassword)

	return router, mock
}

func TestHandler_ResetPassword_BadJSON(t *testing.T) {
	router, _ := setupResetPasswordRouter(t)

	req := httptest.NewRequest("POST", "/account/reset-password", bytes.NewBufferString("{"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_ResetPassword_MissingFields(t *testing.T) {
	router, _ := setupResetPasswordRouter(t)

	req := httptest.NewRequest("POST", "/account/reset-password", bytes.NewBufferString(`{"old_password":"secret123"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_ResetPassword_AccountNotFound(t *testing.T) {
	router, mock := setupResetPasswordRouter(t)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT "a"."account_id", "a"."email", "a"."password", "a"."name", "a"."stripe_customer_id", "a"."created_at" FROM "account" AS "a" WHERE (account_id = '00000000-0000-0000-0000-000000000001')`)).
		WillReturnError(sql.ErrNoRows)

	req := httptest.NewRequest("POST", "/account/reset-password", bytes.NewBufferString(`{"old_password":"secret123","new_password":"newpass456"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestHandler_ResetPassword_InvalidPassword(t *testing.T) {
	router, mock := setupResetPasswordRouter(t)

	hash, err := bcrypt.GenerateFromPassword([]byte("correct_password"), bcrypt.DefaultCost)
	assert.NoError(t, err)

	rows := sqlmock.NewRows([]string{"account_id", "email", "name", "password", "stripe_customer_id", "created_at"}).
		AddRow("00000000-0000-0000-0000-000000000001", "test@example.com", "Test User", string(hash), "cus_123", time.Now())
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT "a"."account_id", "a"."email", "a"."password", "a"."name", "a"."stripe_customer_id", "a"."created_at" FROM "account" AS "a" WHERE (account_id = '00000000-0000-0000-0000-000000000001')`)).
		WillReturnRows(rows)

	req := httptest.NewRequest("POST", "/account/reset-password", bytes.NewBufferString(`{"old_password":"wrong_password","new_password":"newpass456"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestHandler_ResetPassword_Success(t *testing.T) {
	router, mock := setupResetPasswordRouter(t)

	hash, err := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.DefaultCost)
	assert.NoError(t, err)

	rows := sqlmock.NewRows([]string{"account_id", "email", "name", "password", "stripe_customer_id", "created_at"}).
		AddRow("00000000-0000-0000-0000-000000000001", "test@example.com", "Test User", string(hash), "cus_123", time.Now())
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT "a"."account_id", "a"."email", "a"."password", "a"."name", "a"."stripe_customer_id", "a"."created_at" FROM "account" AS "a" WHERE (account_id = '00000000-0000-0000-0000-000000000001')`)).
		WillReturnRows(rows)
	mock.ExpectExec(`^UPDATE "account" AS "a" SET`).
		WillReturnResult(sqlmock.NewResult(1, 1))

	req := httptest.NewRequest("POST", "/account/reset-password", bytes.NewBufferString(`{"old_password":"secret123","new_password":"newpass456"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "password updated successfully")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestHandler_ForgotPassword_IPCooldown(t *testing.T) {
	gin.SetMode(gin.TestMode)
	bunDB, mock := setupTestDB(t)
	defer bunDB.Close()

	mockDbObj := &db.Db{DB: bunDB}
	repo := NewRepository(mockDbObj)
	service := NewService(
		repo,
		store.NewService(store.NewRepository(mockDbObj)),
		profile.NewService(profile.NewRepository(mockDbObj)),
		&MockLicenseDeleter{},
		&MockEmailSender{},
	)
	handler := NewHandler(service, middleware.IPCooldownMiddleware(nil, "forgot_password_ip", 60*time.Second))

	router := gin.New()
	handler.RegisterRoutes(router)

	mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(email = .+\)$`).
		WillReturnError(sql.ErrNoRows)

	req1 := httptest.NewRequest(http.MethodPost, "/account/forgot-password", bytes.NewBufferString(`{"email":"unknown@example.com"}`))
	req1.Header.Set("Content-Type", "application/json")
	req1.RemoteAddr = "198.51.100.42:1234"
	w1 := httptest.NewRecorder()
	router.ServeHTTP(w1, req1)
	assert.Equal(t, http.StatusOK, w1.Code)

	// Same IP with a different email must still be rate-limited.
	req2 := httptest.NewRequest(http.MethodPost, "/account/forgot-password", bytes.NewBufferString(`{"email":"other@example.com"}`))
	req2.Header.Set("Content-Type", "application/json")
	req2.RemoteAddr = "198.51.100.42:5678"
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, req2)
	assert.Equal(t, http.StatusTooManyRequests, w2.Code)
	assert.NotEmpty(t, w2.Header().Get("Retry-After"))
	assert.NoError(t, mock.ExpectationsWereMet())
}
