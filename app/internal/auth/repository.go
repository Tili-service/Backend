package auth

import (
	"context"

	"tili/app/internal/account"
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

func (r *Repository) Create(ctx context.Context, a *account.Account) error {
	_, err := r.db.NewInsert().Model(a).Exec(ctx)
	return err
}

func (r *Repository) FindByID(ctx context.Context, id uuid.UUID) (*account.Account, error) {
	a := &account.Account{}
	err := r.db.NewSelect().Model(a).Where("account_id = ?", id).Scan(ctx)
	if err != nil {
		return nil, err
	}
	return a, nil
}

func (r *Repository) FindByEmail(ctx context.Context, email string) (*account.Account, error) {
	a := &account.Account{}
	err := r.db.NewSelect().Model(a).Where("email = ?", email).Scan(ctx)
	if err != nil {
		return nil, err
	}
	return a, nil
}

func (r *Repository) ConsumeRefreshToken(ctx context.Context, tokenHash string) (*account.RefreshToken, error) {
	rt := &account.RefreshToken{}
	err := r.db.NewDelete().
		Model(rt).
		Where("token_hash = ?", tokenHash).
		Returning("*").
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	return rt, nil
}

func (r *Repository) DeleteRefreshToken(ctx context.Context, rt *account.RefreshToken) error {
	_, err := r.db.NewDelete().Model(rt).Where("id = ?", rt.ID).Exec(ctx)
	return err
}
