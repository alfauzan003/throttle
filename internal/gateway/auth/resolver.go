package auth

import (
	"context"
	"fmt"

	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

type Resolver struct {
	q     *postgres.Queries
	cache *Cache
}

func NewResolver(q *postgres.Queries, cache *Cache) *Resolver {
	return &Resolver{q: q, cache: cache}
}

func (r *Resolver) Lookup(ctx context.Context, plain string) (*Identity, error) {
	if _, err := ParsePlainKey(plain); err != nil {
		return nil, ErrInvalidKey
	}

	prefixHash := PrefixHash(plain)
	if id, ok := r.cache.Get(prefixHash); ok {
		return id, nil
	}

	rows, err := r.q.GetActiveKeysByPrefixHash(ctx, prefixHash)
	if err != nil {
		return nil, fmt.Errorf("lookup: %w", err)
	}
	for _, row := range rows {
		if VerifyKey(plain, row.KeyHash) {
			id := &Identity{
				UserID:      row.UserID,
				KeyID:       row.ID,
				GithubLogin: row.GithubLogin,
			}
			r.cache.Put(prefixHash, id)
			return id, nil
		}
	}

	return nil, ErrInvalidKey
}
