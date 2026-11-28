package store

import (
	"context"
	"fmt"

	"lumbercalc/backend/internal/solver"
	"lumbercalc/backend/internal/store/internal/q"
)

// Settings are the caller's optimize defaults from user_settings.
// KerfIn is the stored width, even when UseKerf is false.
type Settings struct {
	UseKerf bool
	KerfIn  Inches
	Basis   DimensionBasis
}

// Settings reads the caller's user_settings row. A missing row or a bad value is an error.
func (s *Store) Settings(ctx context.Context, owner UserID) (Settings, error) {
	row, err := s.q.GetUserSettings(ctx, uuidPG(owner.v))
	if err != nil {
		return Settings{}, fmt.Errorf("user_settings: %w", err)
	}
	return parseSettings(row)
}

func parseSettings(row q.GetUserSettingsRow) (Settings, error) {
	kerf, err := inchesFromNumeric(row.DefaultKerfIn)
	if err != nil {
		return Settings{}, fmt.Errorf("user_settings: %w", err)
	}
	basis, err := ParseDimensionBasis(row.DefaultDimensionBasis)
	if err != nil {
		return Settings{}, fmt.Errorf("user_settings: %v", err)
	}
	return Settings{UseKerf: row.DefaultUseKerf, KerfIn: kerf, Basis: basis}, nil
}

func (s Settings) flags() (OptimizeFlags, error) {
	var kerf solver.Length
	if s.UseKerf {
		var err error
		kerf, err = ParseKerf(s.KerfIn.String())
		if err != nil {
			// %v stops ErrBadKerf from matching a request error. The row is not a request.
			return OptimizeFlags{}, fmt.Errorf("user_settings: %v", err)
		}
	}
	return OptimizeFlags{kerf: kerf, basis: s.Basis}, nil
}
