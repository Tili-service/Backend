package account

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"golang.org/x/crypto/bcrypt"

	"tili/app/internal/profile"
	"tili/app/internal/store"
	"tili/app/pkg/db"
)

type testLicenseDeleter struct {
	err error
}

func (t *testLicenseDeleter) DeleteByAccountID(ctx context.Context, accountID uuid.UUID) error {
	return t.err
}

func setupAccountService(t *testing.T, licErr error) (*Service, sqlmock.Sqlmock, func()) {
	bunDB, mock := setupMockDB(t)

	mockDB := &db.Db{DB: bunDB}
	accRepo := NewRepository(mockDB)
	storeRepo := store.NewRepository(mockDB)
	profileRepo := profile.NewRepository(mockDB)

	svc := NewService(
		accRepo,
		store.NewService(storeRepo),
		profile.NewService(profileRepo),
		&testLicenseDeleter{err: licErr},
		&MockEmailSender{},
	)

	cleanup := func() { _ = bunDB.Close() }
	return svc, mock, cleanup
}

func TestServiceCreate_EmailExists(t *testing.T) {
	svc, mock, cleanup := setupAccountService(t, nil)
	defer cleanup()

	rows := sqlmock.NewRows([]string{"account_id", "email", "password", "name", "stripe_customer_id", "created_at"}).
		AddRow("00000000-0000-0000-0000-000000000001", "a@a.com", "hash", "A", "cus_1", time.Now())
	mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(email = .+\)$`).WillReturnRows(rows)

	_, err := svc.Create(context.Background(), RegistrationInput{Name: "A", Email: "a@a.com", Password: "secret123"})

	assert.ErrorIs(t, err, ErrEmailExists)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestServiceCreate_FindByEmailUnexpectedError(t *testing.T) {
	svc, mock, cleanup := setupAccountService(t, nil)
	defer cleanup()

	mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(email = .+\)$`).WillReturnError(sql.ErrConnDone)

	_, err := svc.Create(context.Background(), RegistrationInput{Name: "A", Email: "a@a.com", Password: "secret123"})

	assert.ErrorIs(t, err, sql.ErrConnDone)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestServiceLogin_EmailNotFound(t *testing.T) {
	svc, mock, cleanup := setupAccountService(t, nil)
	defer cleanup()

	mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(email = .+\)$`).WillReturnError(sql.ErrNoRows)

	_, _, err := svc.Login(context.Background(), LoginInput{Email: "a@a.com", Password: "secret123"})

	assert.EqualError(t, err, "invalid email or password")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestServiceLogin_WrongPassword(t *testing.T) {
	svc, mock, cleanup := setupAccountService(t, nil)
	defer cleanup()

	hash, err := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.DefaultCost)
	assert.NoError(t, err)

	rows := sqlmock.NewRows([]string{"account_id", "email", "password", "name", "stripe_customer_id", "created_at"}).
		AddRow("00000000-0000-0000-0000-000000000001", "a@a.com", string(hash), "A", "cus_1", time.Now())
	mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(email = .+\)$`).WillReturnRows(rows)

	_, _, err = svc.Login(context.Background(), LoginInput{Email: "a@a.com", Password: "wrong"})

	assert.EqualError(t, err, "invalid email or password")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestServiceLogin_Success(t *testing.T) {
	svc, mock, cleanup := setupAccountService(t, nil)
	defer cleanup()

	hash, err := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.DefaultCost)
	assert.NoError(t, err)

	accRows := sqlmock.NewRows([]string{"account_id", "email", "password", "name", "stripe_customer_id", "created_at"}).
		AddRow("00000000-0000-0000-0000-000000000001", "a@a.com", string(hash), "A", "cus_1", time.Now())
	mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(email = .+\)$`).WillReturnRows(accRows)

	storeRows := sqlmock.NewRows([]string{"store_id", "name", "buyer_id", "licence_id", "date_creation", "numero_tva", "siret"}).
		AddRow("00000000-0000-0000-0000-000000000002", "Store", "00000000-0000-0000-0000-000000000001", uuid.New(), time.Now(), "", "")
	mock.ExpectQuery(`^SELECT .* FROM "store" AS "s" WHERE \(buyer_id = .+\)$`).WillReturnRows(storeRows)

	acc, stores, err := svc.Login(context.Background(), LoginInput{Email: "a@a.com", Password: "secret123"})

	assert.NoError(t, err)
	assert.NotNil(t, acc)
	assert.Len(t, stores, 1)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestServiceExists_Branches(t *testing.T) {
	testID := uuid.MustParse("00000000-0000-0000-0000-000000000001")

	t.Run("not found", func(t *testing.T) {
		svc, mock, cleanup := setupAccountService(t, nil)
		defer cleanup()

		mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(account_id = .+\)$`).WillReturnError(sql.ErrNoRows)

		exists, err := svc.Exists(context.Background(), testID)
		assert.NoError(t, err)
		assert.False(t, exists)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("found", func(t *testing.T) {
		svc, mock, cleanup := setupAccountService(t, nil)
		defer cleanup()

		rows := sqlmock.NewRows([]string{"account_id", "email", "password", "name", "stripe_customer_id", "created_at"}).
			AddRow(testID, "a@a.com", "hash", "A", "cus_1", time.Now())
		mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(account_id = .+\)$`).WillReturnRows(rows)

		exists, err := svc.Exists(context.Background(), testID)
		assert.NoError(t, err)
		assert.True(t, exists)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestServiceFullDelete_FindStoresError(t *testing.T) {
	svc, mock, cleanup := setupAccountService(t, nil)
	defer cleanup()

	testID := uuid.MustParse("00000000-0000-0000-0000-000000000001")

	mock.ExpectQuery(`^SELECT .* FROM "store" AS "s" WHERE \(buyer_id = .+\)$`).WillReturnError(sql.ErrConnDone)

	err := svc.FullDelete(context.Background(), testID)

	assert.EqualError(t, err, "failed to find stores")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestServiceFullDelete_SuccessWithStore(t *testing.T) {
	svc, mock, cleanup := setupAccountService(t, nil)
	defer cleanup()

	testID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	storeID := uuid.MustParse("00000000-0000-0000-0000-000000000002")

	storeRows := sqlmock.NewRows([]string{"store_id", "name", "buyer_id", "licence_id", "date_creation", "numero_tva", "siret"}).
		AddRow(storeID, "Store", testID, uuid.New(), time.Now(), "", "")
	mock.ExpectQuery(`^SELECT .* FROM "store" AS "s" WHERE \(buyer_id = .+\)$`).WillReturnRows(storeRows)

	mock.ExpectExec(`^DELETE FROM "profile" AS "p" WHERE \(store_id = .+\)$`).WillReturnResult(sqlmock.NewResult(1, 1))
	storeByIDRows := sqlmock.NewRows([]string{"store_id", "name", "buyer_id", "licence_id", "date_creation", "numero_tva", "siret"}).
		AddRow(storeID, "Store", testID, uuid.New(), time.Now(), "", "")
	mock.ExpectQuery(`^SELECT .* FROM "store" AS "s" WHERE \(store_id = .+\)$`).WillReturnRows(storeByIDRows)
	mock.ExpectExec(`^DELETE FROM "store" AS "s" WHERE \(store_id = .+\)$`).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(`^DELETE FROM "account" AS "a" WHERE \(account_id = .+\)$`).WillReturnResult(sqlmock.NewResult(1, 1))

	err := svc.FullDelete(context.Background(), testID)

	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestServiceFullDelete_LicenseDeleteError(t *testing.T) {
	licErr := errors.New("license delete failed")
	svc, mock, cleanup := setupAccountService(t, licErr)
	defer cleanup()

	testID := uuid.MustParse("00000000-0000-0000-0000-000000000001")

	storeRows := sqlmock.NewRows([]string{"store_id", "name", "buyer_id", "licence_id", "date_creation", "numero_tva", "siret"})
	mock.ExpectQuery(`^SELECT .* FROM "store" AS "s" WHERE \(buyer_id = .+\)$`).WillReturnRows(storeRows)

	err := svc.FullDelete(context.Background(), testID)

	assert.EqualError(t, err, "license delete failed")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestServiceResetPassword_AccountNotFound(t *testing.T) {
	svc, mock, cleanup := setupAccountService(t, nil)
	defer cleanup()

	testID := uuid.MustParse("00000000-0000-0000-0000-000000000001")

	mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(account_id = .+\)$`).
		WillReturnError(sql.ErrNoRows)

	err := svc.ResetPassword(context.Background(), testID, ResetPasswordInput{OldPassword: "old", NewPassword: "newpass456"})

	assert.ErrorIs(t, err, ErrAccountNotFound)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestServiceResetPassword_WrongOldPassword(t *testing.T) {
	svc, mock, cleanup := setupAccountService(t, nil)
	defer cleanup()

	testID := uuid.MustParse("00000000-0000-0000-0000-000000000001")

	hash, err := bcrypt.GenerateFromPassword([]byte("correct"), bcrypt.DefaultCost)
	assert.NoError(t, err)

	rows := sqlmock.NewRows([]string{"account_id", "email", "password", "name", "stripe_customer_id", "created_at"}).
		AddRow(testID, "a@a.com", string(hash), "A", "cus_1", time.Now())
	mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(account_id = .+\)$`).
		WillReturnRows(rows)

	err = svc.ResetPassword(context.Background(), testID, ResetPasswordInput{OldPassword: "wrong", NewPassword: "newpass456"})

	assert.ErrorIs(t, err, ErrInvalidPassword)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestServiceResetPassword_Success(t *testing.T) {
	svc, mock, cleanup := setupAccountService(t, nil)
	defer cleanup()

	testID := uuid.MustParse("00000000-0000-0000-0000-000000000001")

	hash, err := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.DefaultCost)
	assert.NoError(t, err)

	rows := sqlmock.NewRows([]string{"account_id", "email", "password", "name", "stripe_customer_id", "created_at"}).
		AddRow(testID, "a@a.com", string(hash), "A", "cus_1", time.Now())
	mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(account_id = .+\)$`).
		WillReturnRows(rows)
	mock.ExpectExec(`^UPDATE "account" AS "a" SET`).
		WillReturnResult(sqlmock.NewResult(1, 1))

	err = svc.ResetPassword(context.Background(), testID, ResetPasswordInput{OldPassword: "secret123", NewPassword: "newpass456"})

	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestServiceUpdate_TrimsNameAndAllowsSameEmail(t *testing.T) {
	svc, mock, cleanup := setupAccountService(t, nil)
	defer cleanup()

	testID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	rows := sqlmock.NewRows([]string{"account_id", "email", "password", "name", "stripe_customer_id", "created_at"}).
		AddRow(testID, "same@example.com", "hash", "Old Name", "cus_1", time.Now())
	mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(account_id = .+\)$`).
		WillReturnRows(rows)
	mock.ExpectExec(`^UPDATE "account" AS "a" SET`).
		WillReturnResult(sqlmock.NewResult(1, 1))

	name := "  Trimmed Name  "
	sameEmail := "  SAME@Example.com "
	acc, err := svc.Update(context.Background(), testID, UpdateAccountInput{
		Name:  &name,
		Email: &sameEmail,
	})

	assert.NoError(t, err)
	assert.Equal(t, "Trimmed Name", acc.Name)
	assert.Equal(t, "same@example.com", acc.Email)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestServiceUpdate_EmailExists(t *testing.T) {
	svc, mock, cleanup := setupAccountService(t, nil)
	defer cleanup()

	testID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	otherID := uuid.MustParse("00000000-0000-0000-0000-000000000002")

	currentRows := sqlmock.NewRows([]string{"account_id", "email", "password", "name", "stripe_customer_id", "created_at"}).
		AddRow(testID, "a@a.com", "hash", "A", "cus_1", time.Now())
	otherRows := sqlmock.NewRows([]string{"account_id", "email", "password", "name", "stripe_customer_id", "created_at"}).
		AddRow(otherID, "taken@a.com", "hash", "B", "cus_2", time.Now())

	mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(account_id = .+\)$`).
		WillReturnRows(currentRows)
	mock.ExpectQuery(`^SELECT .* FROM "account" AS "a" WHERE \(email = .+\)$`).
		WillReturnRows(otherRows)

	takenEmail := "TAKEN@a.com"
	_, err := svc.Update(context.Background(), testID, UpdateAccountInput{Email: &takenEmail})

	assert.ErrorIs(t, err, ErrEmailExists)
	assert.NoError(t, mock.ExpectationsWereMet())
}
