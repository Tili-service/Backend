package profile

import (
	"bytes"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"tili/app/pkg/db"
)

func setupProfileHandler(t *testing.T) (*Handler, sqlmock.Sqlmock) {
	bunDB, mock := setupMockDB(t)
	t.Cleanup(func() { _ = bunDB.Close() })

	repo := NewRepository(&db.Db{DB: bunDB})
	svc := NewService(repo)
	return NewHandler(svc), mock
}

func withProfileContext() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set("profileID", "00000000-0000-0000-0000-000000000001")
		c.Set("storeID", "00000000-0000-0000-0000-000000000010")
		c.Set("accessLevel", 2)
		c.Next()
	}
}

func expectAuthTarget(mock sqlmock.Sqlmock, profID, storeID uuid.UUID, level int) {
	rows := sqlmock.NewRows([]string{"profile_id", "store_id", "name", "pin", "level_access", "is_active"}).AddRow(profID, storeID, "A", "111111", level, true)
	mock.ExpectQuery(`^SELECT .* FROM "profile" AS "p" WHERE \(p\.profile_id = .+\)$`).WillReturnRows(rows)
}

func TestProfileHandler_RegisterRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, _ := setupProfileHandler(t)

	h.RegisterRoutes(r)

	assert.NotEmpty(t, r.Routes())
}

func TestProfileHandler_LoginWithPin_BadJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, _ := setupProfileHandler(t)
	r.POST("/profile/login/pin", h.loginWithPin)

	req := httptest.NewRequest(http.MethodPost, "/profile/login/pin", bytes.NewBufferString("{"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestProfileHandler_Me_Error(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, mock := setupProfileHandler(t)
	r.Use(withProfileContext())
	r.GET("/profile/me", h.me)

	mock.ExpectQuery(`^SELECT .* FROM "profile" AS "p" WHERE \(p\.profile_id = .+\)$`).WillReturnError(sql.ErrConnDone)

	req := httptest.NewRequest(http.MethodGet, "/profile/me", nil)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestProfileHandler_Create_BadJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, _ := setupProfileHandler(t)
	r.Use(withProfileContext())
	r.POST("/profile", h.Create)

	req := httptest.NewRequest(http.MethodPost, "/profile", bytes.NewBufferString("{"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestProfileHandler_Delete_InvalidID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, _ := setupProfileHandler(t)
	r.DELETE("/profile/:id", h.Delete)

	req := httptest.NewRequest(http.MethodDelete, "/profile/abc", nil)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestProfileHandler_Update_InvalidID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, _ := setupProfileHandler(t)
	r.PUT("/profile/:id", h.Update)

	req := httptest.NewRequest(http.MethodPut, "/profile/abc", bytes.NewBufferString("{}"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestProfileHandler_GetProfilesByStoreId_InvalidID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, _ := setupProfileHandler(t)
	r.GET("/profile/allProfilesByStoreId/:id", h.GetProfilesByStoreId)

	req := httptest.NewRequest(http.MethodGet, "/profile/allProfilesByStoreId/abc", nil)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestProfileHandler_UpdateProfileByIdAndStoreId_InvalidIDs(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, _ := setupProfileHandler(t)
	r.Use(withProfileContext())
	r.PUT("/profile/updateProfile/:id/:storeId", h.UpdateProfileByIdAndStoreId)

	req := httptest.NewRequest(http.MethodPut, "/profile/updateProfile/abc/00000000-0000-0000-0000-000000000010", bytes.NewBufferString("{}"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)

	req2 := httptest.NewRequest(http.MethodPut, "/profile/updateProfile/00000000-0000-0000-0000-000000000001/abc", bytes.NewBufferString("{}"))
	req2.Header.Set("Content-Type", "application/json")
	w2 := httptest.NewRecorder()

	r.ServeHTTP(w2, req2)
	assert.Equal(t, http.StatusBadRequest, w2.Code)
}

func TestProfileHandler_DeactivateProfile_InvalidIDs(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, _ := setupProfileHandler(t)
	r.Use(withProfileContext())
	r.PUT("/profile/deactivateProfile/:id/:storeId", h.DeactivateProfile)

	req := httptest.NewRequest(http.MethodPut, "/profile/deactivateProfile/abc/00000000-0000-0000-0000-000000000010", nil)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)

	req2 := httptest.NewRequest(http.MethodPut, "/profile/deactivateProfile/00000000-0000-0000-0000-000000000001/abc", nil)
	w2 := httptest.NewRecorder()

	r.ServeHTTP(w2, req2)
	assert.Equal(t, http.StatusBadRequest, w2.Code)
}

func TestProfileHandler_LoginWithPin_InvalidPin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, mock := setupProfileHandler(t)
	r.POST("/profile/login/pin", h.loginWithPin)

	mock.ExpectQuery(`^SELECT .* FROM "profile" AS "p" WHERE \(p\.store_id = .+\) AND \(p\.pin = .+\) AND \(p\.is_active = .+\)$`).WillReturnError(sql.ErrNoRows)

	storeID := "00000000-0000-0000-0000-000000000010"
	req := httptest.NewRequest(http.MethodPost, "/profile/login/pin", bytes.NewBufferString(`{"store_id":"`+storeID+`","pin":"000000"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestProfileHandler_LoginWithPin_Success(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, mock := setupProfileHandler(t)
	r.POST("/profile/login/pin", h.loginWithPin)

	profID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	storeID := uuid.MustParse("00000000-0000-0000-0000-000000000010")

	rows := sqlmock.NewRows([]string{"profile_id", "store_id", "name", "pin", "level_access", "is_active"}).AddRow(profID, storeID, "Alice", "123456", 3, true)
	mock.ExpectQuery(`^SELECT .* FROM "profile" AS "p" WHERE \(p\.store_id = .+\) AND \(p\.pin = .+\) AND \(p\.is_active = .+\)$`).WillReturnRows(rows)

	req := httptest.NewRequest(http.MethodPost, "/profile/login/pin", bytes.NewBufferString(`{"store_id":"`+storeID.String()+`","pin":"123456"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestProfileHandler_Create_Success(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, mock := setupProfileHandler(t)
	r.Use(withProfileContext())
	r.POST("/profile", h.Create)

	profID := uuid.MustParse("00000000-0000-0000-0000-000000000001")

	mock.ExpectQuery(`^SELECT EXISTS \(SELECT .* FROM "profile" AS "p" WHERE \(store_id = .+\) AND \(pin = .+\)\)$`).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectQuery(`^INSERT INTO "profile"`).WillReturnRows(sqlmock.NewRows([]string{"profile_id"}).AddRow(profID))

	req := httptest.NewRequest(http.MethodPost, "/profile", bytes.NewBufferString(`{"name":"Bob","level_access":3}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusCreated, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestProfileHandler_Delete_NotFound(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, mock := setupProfileHandler(t)
	r.Use(withProfileContext())
	r.DELETE("/profile/:id", h.Delete)

	mock.ExpectQuery(`^SELECT .* FROM "profile" AS "p" WHERE \(p\.profile_id = .+\)$`).WillReturnError(sql.ErrNoRows)

	profID := uuid.New().String()
	req := httptest.NewRequest(http.MethodDelete, "/profile/"+profID, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestProfileHandler_Update_BadJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, _ := setupProfileHandler(t)
	r.PUT("/profile/:id", h.Update)

	profID := uuid.New().String()
	req := httptest.NewRequest(http.MethodPut, "/profile/"+profID, bytes.NewBufferString("{"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestProfileHandler_GetProfilesByStoreId_Success(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, mock := setupProfileHandler(t)
	r.Use(withProfileContext())
	r.GET("/profile/allProfilesByStoreId/:id", h.GetProfilesByStoreId)

	profID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	storeID := uuid.MustParse("00000000-0000-0000-0000-000000000010")

	rows := sqlmock.NewRows([]string{"profile_id", "store_id", "name", "pin", "level_access", "is_active"}).AddRow(profID, storeID, "A", "111111", 4, true)
	mock.ExpectQuery(`^SELECT .* FROM "profile" AS "p" WHERE \(store_id = .+\)$`).WillReturnRows(rows)

	req := httptest.NewRequest(http.MethodGet, "/profile/allProfilesByStoreId/"+storeID.String(), nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestProfileHandler_GetProfilesByStoreId_StoreMismatch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, _ := setupProfileHandler(t)
	r.Use(withProfileContext())
	r.GET("/profile/allProfilesByStoreId/:id", h.GetProfilesByStoreId)

	otherStoreID := uuid.New()

	req := httptest.NewRequest(http.MethodGet, "/profile/allProfilesByStoreId/"+otherStoreID.String(), nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestProfileHandler_UpdateProfileByIdAndStoreId_BadJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, _ := setupProfileHandler(t)
	r.Use(withProfileContext())
	r.PUT("/profile/updateProfile/:id/:storeId", h.UpdateProfileByIdAndStoreId)

	profID := uuid.New().String()
	storeID := "00000000-0000-0000-0000-000000000010"
	req := httptest.NewRequest(http.MethodPut, "/profile/updateProfile/"+profID+"/"+storeID, bytes.NewBufferString("{"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestProfileHandler_DeactivateProfile_Success(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, mock := setupProfileHandler(t)
	r.Use(withProfileContext())
	r.PUT("/profile/deactivateProfile/:id/:storeId", h.DeactivateProfile)

	profID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	storeID := uuid.MustParse("00000000-0000-0000-0000-000000000010")

	expectAuthTarget(mock, profID, storeID, 4)
	rows := sqlmock.NewRows([]string{"profile_id", "store_id", "name", "pin", "level_access", "is_active"}).AddRow(profID, storeID, "A", "111111", 4, true)
	mock.ExpectQuery(`^SELECT .* FROM "profile" AS "p" WHERE \(p\.profile_id = .+\)$`).WillReturnRows(rows)
	mock.ExpectExec(`^UPDATE "profile" AS "p" SET`).WillReturnResult(sqlmock.NewResult(1, 1))

	req := httptest.NewRequest(http.MethodPut, "/profile/deactivateProfile/"+profID.String()+"/"+storeID.String(), nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestProfileHandler_Delete_Success(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, mock := setupProfileHandler(t)
	r.Use(withProfileContext())
	r.DELETE("/profile/:id", h.Delete)

	profID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	storeID := uuid.MustParse("00000000-0000-0000-0000-000000000010")

	expectAuthTarget(mock, profID, storeID, 4)
	rows := sqlmock.NewRows([]string{"profile_id", "store_id", "name", "pin", "level_access", "is_active"}).AddRow(profID, storeID, "A", "111111", 4, true)
	mock.ExpectQuery(`^SELECT .* FROM "profile" AS "p" WHERE \(p\.profile_id = .+\)$`).WillReturnRows(rows)
	mock.ExpectExec(`^DELETE FROM "profile" AS "p" WHERE \(profile_id = .+\)$`).WillReturnResult(sqlmock.NewResult(1, 1))

	req := httptest.NewRequest(http.MethodDelete, "/profile/"+profID.String(), nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestProfileHandler_Update_Success(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, mock := setupProfileHandler(t)
	r.Use(withProfileContext())
	r.PUT("/profile/:id", h.Update)

	profID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	storeID := uuid.MustParse("00000000-0000-0000-0000-000000000010")

	expectAuthTarget(mock, profID, storeID, 4)
	rows := sqlmock.NewRows([]string{"profile_id", "store_id", "name", "pin", "level_access", "is_active"}).AddRow(profID, storeID, "A", "111111", 4, true)
	mock.ExpectQuery(`^SELECT .* FROM "profile" AS "p" WHERE \(p\.profile_id = .+\)$`).WillReturnRows(rows)
	mock.ExpectExec(`^UPDATE "profile" AS "p" SET`).WillReturnResult(sqlmock.NewResult(1, 1))

	req := httptest.NewRequest(http.MethodPut, "/profile/"+profID.String(), bytes.NewBufferString(`{"name":"B"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestProfileHandler_UpdateProfileByIdAndStoreId_Success(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, mock := setupProfileHandler(t)
	r.Use(withProfileContext())
	r.PUT("/profile/updateProfile/:id/:storeId", h.UpdateProfileByIdAndStoreId)

	profID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	storeID := uuid.MustParse("00000000-0000-0000-0000-000000000010")

	expectAuthTarget(mock, profID, storeID, 4)
	rows := sqlmock.NewRows([]string{"profile_id", "store_id", "name", "pin", "level_access", "is_active"}).AddRow(profID, storeID, "A", "111111", 4, true)
	mock.ExpectQuery(`^SELECT .* FROM "profile" AS "p" WHERE \(p\.profile_id = .+\)$`).WillReturnRows(rows)
	mock.ExpectExec(`^UPDATE "profile" AS "p" SET`).WillReturnResult(sqlmock.NewResult(1, 1))

	req := httptest.NewRequest(http.MethodPut, "/profile/updateProfile/"+profID.String()+"/"+storeID.String(), bytes.NewBufferString(`{"name":"B"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestProfileHandler_UpdateProfileByIdAndStoreId_StoreMismatch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, _ := setupProfileHandler(t)
	r.Use(withProfileContext())
	r.PUT("/profile/updateProfile/:id/:storeId", h.UpdateProfileByIdAndStoreId)

	profID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	otherStoreID := uuid.New()

	req := httptest.NewRequest(http.MethodPut, "/profile/updateProfile/"+profID.String()+"/"+otherStoreID.String(), bytes.NewBufferString(`{"name":"B"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestProfileHandler_DeactivateProfile_StoreMismatch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, _ := setupProfileHandler(t)
	r.Use(withProfileContext())
	r.PUT("/profile/deactivateProfile/:id/:storeId", h.DeactivateProfile)

	profID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	otherStoreID := uuid.New()

	req := httptest.NewRequest(http.MethodPut, "/profile/deactivateProfile/"+profID.String()+"/"+otherStoreID.String(), nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestProfileHandler_ResetPin_InvalidIDs(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, _ := setupProfileHandler(t)
	r.Use(withProfileContext())
	r.PUT("/profile/resetPin/:id/:storeId", h.ResetPin)

	req := httptest.NewRequest(http.MethodPut, "/profile/resetPin/abc/00000000-0000-0000-0000-000000000010", nil)
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)

	req2 := httptest.NewRequest(http.MethodPut, "/profile/resetPin/00000000-0000-0000-0000-000000000001/abc", nil)
	w2 := httptest.NewRecorder()

	r.ServeHTTP(w2, req2)
	assert.Equal(t, http.StatusBadRequest, w2.Code)
}

func TestProfileHandler_ResetPin_NotFound(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, mock := setupProfileHandler(t)
	r.Use(withProfileContext())
	r.PUT("/profile/resetPin/:id/:storeId", h.ResetPin)

	storeID := "00000000-0000-0000-0000-000000000010"
	mock.ExpectQuery(`^SELECT .* FROM "profile" AS "p" WHERE \(p\.profile_id = .+\)$`).WillReturnError(sql.ErrNoRows)

	profID := uuid.New().String()
	req := httptest.NewRequest(http.MethodPut, "/profile/resetPin/"+profID+"/"+storeID, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestProfileHandler_ResetPin_StoreMismatch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, _ := setupProfileHandler(t)
	r.Use(withProfileContext())
	r.PUT("/profile/resetPin/:id/:storeId", h.ResetPin)

	profID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	otherStoreID := uuid.New()

	req := httptest.NewRequest(http.MethodPut, "/profile/resetPin/"+profID.String()+"/"+otherStoreID.String(), nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestProfileHandler_ResetPin_Success(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, mock := setupProfileHandler(t)
	r.Use(withProfileContext())
	r.PUT("/profile/resetPin/:id/:storeId", h.ResetPin)

	profID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	storeID := uuid.MustParse("00000000-0000-0000-0000-000000000010")

	expectAuthTarget(mock, profID, storeID, 4)
	rows := sqlmock.NewRows([]string{"profile_id", "store_id", "name", "pin", "level_access", "is_active"}).AddRow(profID, storeID, "A", "111111", 4, true)
	mock.ExpectQuery(`^SELECT .* FROM "profile" AS "p" WHERE \(p\.profile_id = .+\)$`).WillReturnRows(rows)
	mock.ExpectQuery(`^SELECT EXISTS \(SELECT .* FROM "profile" AS "p" WHERE \(store_id = .+\) AND \(pin = .+\)\)$`).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectExec(`^UPDATE "profile" AS "p" SET`).WillReturnResult(sqlmock.NewResult(1, 1))

	req := httptest.NewRequest(http.MethodPut, "/profile/resetPin/"+profID.String()+"/"+storeID.String(), nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.NoError(t, mock.ExpectationsWereMet())
}
