-- name: InsertPendingOptimizationRun :one
INSERT INTO optimization_runs (owner_id, design_id, input_hash, status)
VALUES (sqlc.arg('owner_id'), sqlc.arg('design_id'), sqlc.arg('input_hash'), 'pending')
RETURNING id, created_at;

-- name: FinishSucceededOptimizationRun :one
UPDATE optimization_runs
SET status = 'succeeded',
    result = sqlc.arg('result'),
    total_cost_cents = sqlc.arg('total_cost_cents'),
    finished_at = now()
WHERE id = sqlc.arg('id') AND status = 'pending'
RETURNING id, finished_at;

-- name: FinishFailedOptimizationRun :one
UPDATE optimization_runs
SET status = 'failed',
    error_code = sqlc.arg('error_code'),
    error_detail = sqlc.arg('error_detail'),
    finished_at = now()
WHERE id = sqlc.arg('id') AND status = 'pending'
RETURNING id, finished_at;

-- name: DeletePendingOptimizationRun :execrows
DELETE FROM optimization_runs
WHERE id = sqlc.arg('id') AND status = 'pending';

-- name: GetFinishedOptimizationRun :one
SELECT id, design_id, input_hash, status, result, total_cost_cents,
       error_code, error_detail, created_at, finished_at
FROM optimization_runs
WHERE id = sqlc.arg('id')
  AND owner_id = sqlc.arg('owner_id')
  AND status IN ('succeeded', 'failed');
