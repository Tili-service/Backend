package account

import (
	"context"
	"time"

	"tili/app/pkg/cache"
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

func (r *Repository) Create(ctx context.Context, a *Account) error {
	_, err := r.db.NewInsert().Model(a).Exec(ctx)
	return err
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

// DeleteWithStores removes the account, its stores and its licences in one
// transaction. Deleting a store cascades to its profiles, catalogs,
// categories, items and sales, so a failure leaves nothing half-deleted.
func (r *Repository) DeleteWithStores(ctx context.Context, id uuid.UUID) error {
	err := r.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().TableExpr("store").Where("buyer_id = ?", id).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.NewDelete().TableExpr("licence").Where("account_id = ?", id).Exec(ctx); err != nil {
			return err
		}
		_, err := tx.NewDelete().Model((*Account)(nil)).Where("account_id = ?", id).Exec(ctx)
		return err
	})
	if err != nil {
		return err
	}
	for _, prefix := range []string{"store:", "license:", "catalog:"} {
		_ = cache.DeletePrefix(ctx, r.cache, prefix)
	}
	return nil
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
