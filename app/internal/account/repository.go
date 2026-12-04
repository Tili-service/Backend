package account

import (
	"context"
	"fmt"
	"time"

	"tili/app/pkg/db"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/uptrace/bun"
)

type Repository struct {
	db    *bun.DB
	cache *redis.Client
}

func NewRepository(d *db.Db, cacheClients ...*redis.Client) *Repository {
	var cacheClient *redis.Client
	if len(cacheClients) > 0 {
		cacheClient = cacheClients[0]
	}
	return &Repository{db: d.DB, cache: cacheClient}
}

func (r *Repository) FindByID(ctx context.Context, id uuid.UUID) (*Account, error) {
	a := &Account{}
	err := r.db.NewSelect().Model(a).Where("account_id = ?", id).Scan(ctx)
	if err != nil {
		return nil, err
	}
	return a, nil
}

func (r *Repository) FindByEmail(ctx context.Context, email string) (*Account, error) {
	a := &Account{}
	err := r.db.NewSelect().Model(a).Where("email = ?", email).Scan(ctx)
	if err != nil {
		return nil, err
	}
	return a, nil
}

func (r *Repository) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := r.db.NewDelete().Model(&Account{}).Where("account_id = ?", id).Exec(ctx)
	return err
}

func (r *Repository) Update(ctx context.Context, a *Account) (*Account, error) {
	_, err := r.db.NewUpdate().Model(a).Where("account_id = ?", a.AccountID).Exec(ctx)
	if err != nil {
		return nil, err
	}
	return a, nil
}

type AccountProfileData struct {
	Email string
}

func (r *Repository) FindByIDForProfile(ctx context.Context, id uuid.UUID) (*AccountProfileData, error) {
	a := &Account{}
	err := r.db.NewSelect().Model(a).Where("account_id = ?", id).Scan(ctx)
	if err != nil {
		return nil, err
	}
	return &AccountProfileData{Email: a.Email}, nil
}

func (r *Repository) UpdatePassword(ctx context.Context, id uuid.UUID, newPassword string) error {
	_, err := r.db.NewUpdate().Model((*Account)(nil)).
		Set("password = ?", newPassword).
		Where("account_id = ?", id).
		Exec(ctx)
	return err
}

func (r *Repository) AddTokenInCache(ctx context.Context, token string, accountID uuid.UUID, ttl time.Duration) error {
	return r.cache.Set(ctx, token, accountID.String(), ttl).Err()
}

func (r *Repository) GetAccountIDByToken(ctx context.Context, token string) (uuid.UUID, error) {
	accountIDStr, err := r.cache.Get(ctx, token).Result()
	if err != nil {
		return uuid.Nil, err
	}
	accountID, err := uuid.Parse(accountIDStr)
	if err != nil {
		return uuid.Nil, err
	}
	return accountID, nil
}

func (r *Repository) GetDelAccountIDByToken(ctx context.Context, token string) (uuid.UUID, error) {
	accountIDStr, err := r.cache.GetDel(ctx, token).Result()
	if err != nil {
		return uuid.Nil, err
	}
	accountID, err := uuid.Parse(accountIDStr)
	if err != nil {
		return uuid.Nil, err
	}
	return accountID, nil
}

func (r *Repository) GetTokenVersion(ctx context.Context, accountID uuid.UUID) (int, error) {
	var version int
	a := &Account{}
	err := r.db.NewSelect().
		Model(a).
		Column("token_version").
		Where("account_id = ?", accountID).
		Scan(ctx, &version)
	if err != nil {
		return 0, err
	}
	return version, nil
}

func (r *Repository) AddRefreshToken(ctx context.Context, rt *RefreshToken) error {
	_, err := r.db.NewInsert().Model(rt).Exec(ctx)
	if err != nil {
		return fmt.Errorf("failed to insert refresh token: %w", err)
	}
	return nil
}

func (r *Repository) IncrementTokenVersion(ctx context.Context, accountID uuid.UUID) error {
	_, err := r.db.NewUpdate().
		Model((*Account)(nil)).
		Set("token_version = token_version + 1").
		Where("account_id = ?", accountID).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("failed to increment token version: %w", err)
	}
	return nil
}
