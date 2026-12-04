package account

import (
	"context"
	"database/sql"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

func setupMockDB(t *testing.T) (*bun.DB, sqlmock.Sqlmock) {
	sqldb, mock, err := sqlmock.New()
	assert.NoError(t, err)

	bunDB := bun.NewDB(sqldb, pgdialect.New())
	return bunDB, mock
}

func TestRepository_FindByID(t *testing.T) {
	bunDB, mock := setupMockDB(t)
	defer bunDB.Close()

	repo := &Repository{db: bunDB}

	testID := uuid.MustParse("00000000-0000-0000-0000-000000000001")

	expectedAccount := &Account{
		AccountID:        testID,
		Email:            "test@example.com",
		Name:             "Test User",
		Password:         "hashedpassword",
		StripeCustomerID: "cus_123",
		TokenVersion:     1,
		CreatedAt:        time.Now(),
	}

	rows := sqlmock.NewRows([]string{"account_id", "email", "name", "password", "stripe_customer_id", "token_version", "created_at"}).
		AddRow(expectedAccount.AccountID, expectedAccount.Email, expectedAccount.Name, expectedAccount.Password, expectedAccount.StripeCustomerID, expectedAccount.TokenVersion, expectedAccount.CreatedAt)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT "a"."account_id", "a"."email", "a"."password", "a"."name", "a"."stripe_customer_id", "a"."token_version", "a"."created_at" FROM "account" AS "a" WHERE (account_id = '00000000-0000-0000-0000-000000000001')`)).
		WillReturnRows(rows)

	ctx := context.Background()
	acc, err := repo.FindByID(ctx, testID)

	assert.NoError(t, err)
	assert.NotNil(t, acc)
	assert.Equal(t, "test@example.com", acc.Email)
	assert.Equal(t, "Test User", acc.Name)

	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestRepository_FindByEmail(t *testing.T) {
	bunDB, mock := setupMockDB(t)
	defer bunDB.Close()

	repo := &Repository{db: bunDB}

	testID := uuid.MustParse("00000000-0000-0000-0000-000000000001")

	expectedAccount := &Account{
		AccountID:        testID,
		Email:            "test@example.com",
		Name:             "Test User",
		Password:         "hashedpassword",
		StripeCustomerID: "cus_123",
		TokenVersion:     1,
		CreatedAt:        time.Now(),
	}

	rows := sqlmock.NewRows([]string{"account_id", "email", "name", "password", "stripe_customer_id", "token_version", "created_at"}).
		AddRow(expectedAccount.AccountID, expectedAccount.Email, expectedAccount.Name, expectedAccount.Password, expectedAccount.StripeCustomerID, expectedAccount.TokenVersion, expectedAccount.CreatedAt)

	mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(email = .+\)$`).
		WillReturnRows(rows)

	ctx := context.Background()
	acc, err := repo.FindByEmail(ctx, "test@example.com")

	assert.NoError(t, err)
	assert.NotNil(t, acc)
	assert.Equal(t, "test@example.com", acc.Email)

	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestRepository_Delete(t *testing.T) {
	bunDB, mock := setupMockDB(t)
	defer bunDB.Close()

	repo := &Repository{db: bunDB}

	testID := uuid.MustParse("00000000-0000-0000-0000-000000000001")

	mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM "account" AS "a" WHERE (account_id = '00000000-0000-0000-0000-000000000001')`)).
		WillReturnResult(sqlmock.NewResult(1, 1))

	ctx := context.Background()
	err := repo.Delete(ctx, testID)

	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestRepository_Update(t *testing.T) {
	bunDB, mock := setupMockDB(t)
	defer bunDB.Close()

	repo := &Repository{db: bunDB}

	testID := uuid.MustParse("00000000-0000-0000-0000-000000000001")

	acc := &Account{
		AccountID:        testID,
		Email:            "updated@example.com",
		Name:             "Updated User",
		Password:         "hashed",
		StripeCustomerID: "cus_789",
		TokenVersion:     2,
		CreatedAt:        time.Now(),
	}

	mock.ExpectExec(`^UPDATE "account" AS "a" SET`).
		WillReturnResult(sqlmock.NewResult(1, 1))

	ctx := context.Background()
	updatedAcc, err := repo.Update(ctx, acc)

	assert.NoError(t, err)
	assert.NotNil(t, updatedAcc)
	assert.Equal(t, "updated@example.com", updatedAcc.Email)
	assert.Equal(t, 2, updatedAcc.TokenVersion)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestRepository_UpdatePassword(t *testing.T) {
	bunDB, mock := setupMockDB(t)
	defer bunDB.Close()

	repo := &Repository{db: bunDB}
	testID := uuid.MustParse("00000000-0000-0000-0000-000000000001")

	mock.ExpectBegin()
	mock.ExpectQuery(`^UPDATE "account" AS "a" SET .* RETURNING token_version`).
		WillReturnRows(sqlmock.NewRows([]string{"token_version"}).AddRow(2))
	mock.ExpectExec(`^DELETE FROM "refresh_tokens"`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	err := repo.ResetPasswordAndRevokeSessions(context.Background(), testID, "newhashed")
	assert.NoError(t, err)

	rows := sqlmock.NewRows([]string{"account_id", "email", "name", "password", "stripe_customer_id", "token_version", "created_at"}).
		AddRow(testID, "test@example.com", "Test User", "newhashed", "cus_123", 2, time.Now())
	mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(account_id = '00000000-0000-0000-0000-000000000001'\)$`).
		WillReturnRows(rows)

	acc, err := repo.FindByID(context.Background(), testID)
	assert.NoError(t, err)
	assert.NotNil(t, acc)
	assert.Equal(t, 2, acc.TokenVersion)
	assert.Equal(t, "newhashed", acc.Password)

	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestRepository_UpdatePassword_Error(t *testing.T) {
	bunDB, mock := setupMockDB(t)
	defer bunDB.Close()

	repo := &Repository{db: bunDB}
	testID := uuid.MustParse("00000000-0000-0000-0000-000000000001")

	mock.ExpectBegin()
	mock.ExpectQuery(`^UPDATE "account" AS "a" SET .* RETURNING token_version`).
		WillReturnRows(sqlmock.NewRows([]string{"token_version"}).AddRow(2))
	mock.ExpectExec(`^DELETE FROM "refresh_tokens" AS "rt"`).
		WillReturnError(sql.ErrConnDone)
	mock.ExpectRollback()

	err := repo.ResetPasswordAndRevokeSessions(context.Background(), testID, "newhashed")
	assert.ErrorIs(t, err, sql.ErrConnDone)
	assert.NoError(t, mock.ExpectationsWereMet())
}
