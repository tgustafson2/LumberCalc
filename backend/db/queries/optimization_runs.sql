-- name: InsertSucceededOptimizationRun :one
INSERT INTO optimization_runs (
    owner_id, design_id, input_hash, status, result, total_cost_cents, finished_at
) VALUES (
    sqlc.arg('owner_id'), sqlc.arg('design_id'), sqlc.arg('input_hash'), 'succeeded',
    sqlc.arg('result'), sqlc.arg('total_cost_cents'), now()
)
RETURNING id, created_at;
