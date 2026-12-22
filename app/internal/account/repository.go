package account

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strconv"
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
	res, err := r.db.NewUpdate().Model(a).
		ExcludeColumn("account_id", "token_version", "created_at", "password", "stripe_customer_id").
		Where("account_id = ?", a.AccountID).
		Exec(ctx)
	if err != nil {
		return nil, err
	}
	rows, rowsErr := res.RowsAffected()
	if rowsErr != nil {
		return nil, fmt.Errorf("failed to get rows affected: %w", rowsErr)
	}
	if rows == 0 {
		return nil, ErrAccountNotFound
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

func (r *Repository) ResetPasswordAndRevokeSessions(ctx context.Context, accountID uuid.UUID, newPassword string) error {
	var newVersion int
	err := r.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		err := tx.NewUpdate().
			Model((*Account)(nil)).
			Set("password = ?", newPassword).
			Set("token_version = token_version + 1").
			Where("account_id = ?", accountID).
			Returning("token_version").
			Scan(ctx, &newVersion)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrAccountNotFound
			}
			return fmt.Errorf("failed to reset password and revoke sessions: %w", err)
		}

		_, err = tx.NewDelete().
			Model((*RefreshToken)(nil)).
			Where("account_id = ?", accountID).
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("failed to delete refresh tokens: %w", err)
		}

		return nil
	})

	if err != nil {
		return err
	}

	if r.cache != nil {
		cacheKey := fmt.Sprintf("account:token_version:%s", accountID.String())
		if setErr := r.cache.Set(ctx, cacheKey, strconv.Itoa(newVersion), 15*time.Minute).Err(); setErr != nil {
			log.Printf("Warning: failed to update token version cache for %s: %v", accountID, setErr)
			if delErr := r.DeleteTokenVersionCache(ctx, accountID); delErr != nil {
				log.Printf("Warning: failed to delete stale token version cache for %s: %v", accountID, delErr)
			}
		}
	}
	return nil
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

func (r *Repository) DeleteTokenVersionCache(ctx context.Context, accountID uuid.UUID) error {
	if r.cache == nil {
		return nil
	}
	cacheKey := fmt.Sprintf("account:token_version:%s", accountID.String())
	if err := r.cache.Del(ctx, cacheKey).Err(); err != nil {
		return fmt.Errorf("failed to delete token version cache: %w", err)
	}
	return nil
}

func (r *Repository) GetTokenVersion(ctx context.Context, accountID uuid.UUID) (int, error) {
	cacheKey := fmt.Sprintf("account:token_version:%s", accountID.String())

	if r.cache != nil {
		cachedVersion, err := r.cache.Get(ctx, cacheKey).Result()
		if err == nil {
			version, convErr := strconv.Atoi(cachedVersion)
			if convErr == nil {
				return version, nil
			}
			log.Printf("Warning: invalid cached token version %q for %s: %v", cachedVersion, accountID, convErr)
		} else if !errors.Is(err, redis.Nil) {
			log.Printf("Warning: failed to get token version from cache for %s: %v", accountID, err)
		}
	}

	var version int
	err := r.db.NewSelect().
		Model((*Account)(nil)).
		Column("token_version").
		Where("account_id = ?", accountID).
		Scan(ctx, &version)
	if err != nil {
		return 0, err
	}

	if r.cache != nil {
		if setErr := r.cache.Set(ctx, cacheKey, strconv.Itoa(version), 15*time.Minute).Err(); setErr != nil {
			log.Printf("Warning: failed to set token version cache for %s: %v", accountID, setErr)
		}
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
