package store

import (
	"context"
	"sync/atomic"

	"lumbercalc/backend/internal/solver"
)

// CountSolves counts each group search s starts from now on. Call it while no Optimize runs on s.
func CountSolves(s *Store) *atomic.Int64 {
	var n atomic.Int64
	inner := s.solveGroup
	s.solveGroup = func(ctx context.Context, req solver.Request) (solver.Plan, error) {
		n.Add(1)
		return inner(ctx, req)
	}
	return &n
}
