package store_test

import (
	"context"
	"testing"

	"lumbercalc/backend/internal/dbtest"
	"lumbercalc/backend/internal/store"
)

func TestSettingsReadsTheCallerRow(t *testing.T) {
	pool := dbtest.Migrated(t)
	s := store.New(pool)
	ctx := context.Background()
	owner := testUser(t, s, "user_settings_read")
	if _, err := pool.Exec(ctx, `
		UPDATE user_settings
		SET default_use_kerf = false, default_kerf_in = 0.0625, default_dimension_basis = 'actual'
		WHERE user_id = $1
	`, owner.String()); err != nil {
		t.Fatal(err)
	}

	got, err := s.Settings(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	if got.UseKerf || got.KerfIn.String() != "0.0625" || got.Basis.String() != "actual" {
		t.Fatalf("settings = %+v", got)
	}

	if _, err := pool.Exec(ctx, `DELETE FROM user_settings WHERE user_id = $1`, owner.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Settings(ctx, owner); err == nil {
		t.Fatal("missing row returned no error")
	}
}
