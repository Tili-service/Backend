package profile

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

var (
	actorID      = uuid.MustParse("00000000-0000-0000-0000-0000000000a1")
	targetID     = uuid.MustParse("00000000-0000-0000-0000-0000000000b2")
	actorStoreID = uuid.MustParse("00000000-0000-0000-0000-000000000010")
)

func actorRouter(t *testing.T, level int) (*gin.Engine, sqlmock.Sqlmock) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, mock := setupProfileHandler(t)
	r.Use(func(c *gin.Context) {
		c.Set("profileID", actorID.String())
		c.Set("storeID", actorStoreID.String())
		c.Set("accessLevel", level)
		c.Next()
	})
	r.POST("/profile", h.Create)
	r.PUT("/profile/:id", h.Update)
	r.DELETE("/profile/:id", h.Delete)
	r.PUT("/profile/updateProfile/:id/:storeId", h.UpdateProfileByIdAndStoreId)
	r.PUT("/profile/resetPin/:id/:storeId", h.ResetPin)
	r.PUT("/profile/deactivateProfile/:id/:storeId", h.DeactivateProfile)
	return r, mock
}

func send(r *gin.Engine, method, path, body string) int {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code
}

func TestCreate_ManagerCannotCreateHigherLevel(t *testing.T) {
	for _, level := range []string{"1", "2"} {
		r, mock := actorRouter(t, 3)
		assert.Equal(t, http.StatusForbidden, send(r, http.MethodPost, "/profile", `{"name":"X","level_access":`+level+`}`), level)
		assert.NoError(t, mock.ExpectationsWereMet())
	}
}

func TestCreate_ManagerCanCreateSameOrLowerLevel(t *testing.T) {
	for _, level := range []string{"3", "4"} {
		r, mock := actorRouter(t, 3)
		mock.ExpectQuery(`^SELECT EXISTS`).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
		mock.ExpectQuery(`^INSERT INTO "profile"`).WillReturnRows(sqlmock.NewRows([]string{"profile_id"}).AddRow(uuid.New()))
		assert.Equal(t, http.StatusCreated, send(r, http.MethodPost, "/profile", `{"name":"X","level_access":`+level+`}`), level)
		assert.NoError(t, mock.ExpectationsWereMet())
	}
}

func TestCreate_InvalidLevel(t *testing.T) {
	r, _ := actorRouter(t, 1)
	assert.Equal(t, http.StatusBadRequest, send(r, http.MethodPost, "/profile", `{"name":"X","level_access":9}`))
}

func TestUpdate_CannotChangeOwnLevel(t *testing.T) {
	r, mock := actorRouter(t, 3)
	expectAuthTarget(mock, actorID, actorStoreID, 3)
	path := "/profile/updateProfile/" + actorID.String() + "/" + actorStoreID.String()
	assert.Equal(t, http.StatusForbidden, send(r, http.MethodPut, path, `{"level_access":1}`))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestUpdate_SelfNameChangeAllowed(t *testing.T) {
	r, mock := actorRouter(t, 3)
	expectAuthTarget(mock, actorID, actorStoreID, 3)
	expectAuthTarget(mock, actorID, actorStoreID, 3)
	mock.ExpectExec(`^UPDATE "profile"`).WillReturnResult(sqlmock.NewResult(1, 1))
	assert.Equal(t, http.StatusOK, send(r, http.MethodPut, "/profile/"+actorID.String(), `{"name":"New","level_access":3}`))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestUpdate_ManagerCannotPromoteAboveOwnLevel(t *testing.T) {
	r, mock := actorRouter(t, 3)
	expectAuthTarget(mock, targetID, actorStoreID, 4)
	path := "/profile/updateProfile/" + targetID.String() + "/" + actorStoreID.String()
	assert.Equal(t, http.StatusForbidden, send(r, http.MethodPut, path, `{"level_access":2}`))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestUpdate_ManagerCanPromoteUserToManager(t *testing.T) {
	r, mock := actorRouter(t, 3)
	expectAuthTarget(mock, targetID, actorStoreID, 4)
	expectAuthTarget(mock, targetID, actorStoreID, 4)
	mock.ExpectExec(`^UPDATE "profile"`).WillReturnResult(sqlmock.NewResult(1, 1))
	path := "/profile/updateProfile/" + targetID.String() + "/" + actorStoreID.String()
	assert.Equal(t, http.StatusOK, send(r, http.MethodPut, path, `{"level_access":3}`))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestHigherLevelTargetIsForbidden(t *testing.T) {
	cases := []struct{ method, path, body string }{
		{http.MethodPut, "/profile/" + targetID.String(), `{"name":"hacked"}`},
		{http.MethodPut, "/profile/updateProfile/" + targetID.String() + "/" + actorStoreID.String(), `{"name":"hacked"}`},
		{http.MethodPut, "/profile/resetPin/" + targetID.String() + "/" + actorStoreID.String(), ``},
		{http.MethodPut, "/profile/deactivateProfile/" + targetID.String() + "/" + actorStoreID.String(), ``},
	}
	for _, tc := range cases {
		r, mock := actorRouter(t, 3)
		expectAuthTarget(mock, targetID, actorStoreID, 2)
		assert.Equal(t, http.StatusForbidden, send(r, tc.method, tc.path, tc.body), tc.path)
		assert.NoError(t, mock.ExpectationsWereMet())
	}
}

func TestOtherStoreProfileIsNotFound(t *testing.T) {
	cases := []struct{ method, path, body string }{
		{http.MethodPut, "/profile/" + targetID.String(), `{"name":"hacked"}`},
		{http.MethodDelete, "/profile/" + targetID.String(), ``},
	}
	for _, tc := range cases {
		r, mock := actorRouter(t, 1)
		expectAuthTarget(mock, targetID, uuid.New(), 4)
		assert.Equal(t, http.StatusNotFound, send(r, tc.method, tc.path, tc.body), tc.method)
		assert.NoError(t, mock.ExpectationsWereMet())
	}
}

func TestMissingAccessLevelIsUnauthorized(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h, _ := setupProfileHandler(t)
	r.Use(withProfileContext(), func(c *gin.Context) { c.Set("accessLevel", 0); c.Next() })
	r.POST("/profile", h.Create)
	assert.Equal(t, http.StatusUnauthorized, send(r, http.MethodPost, "/profile", `{"name":"X"}`))
}
