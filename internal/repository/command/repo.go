package command

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kodmiq/TripGo-Avito-/internal/infra/postgres"
	"github.com/kodmiq/TripGo-Avito-/internal/infra/postgres/transaction"
)

const commandPK = "processed_commands_pkey"

var sb = squirrel.StatementBuilder.PlaceholderFormat(squirrel.Dollar)

type Repository struct {
	pool         *pgxpool.Pool
	queryTimeout time.Duration
}

func New(pool *pgxpool.Pool, queryTimeout time.Duration) *Repository {
	return &Repository{pool: pool, queryTimeout: queryTimeout}
}

func (r *Repository) Seen(ctx context.Context, commandID uuid.UUID) (bool, error) {
	ctx, cancel := postgres.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	query, args, err := sb.Select("1").
		From("processed_commands").
		Where(squirrel.Eq{"command_id": commandID}).
		ToSql()
	if err != nil {
		return false, fmt.Errorf("build select processed command: %w", err)
	}
	var one int
	err = transaction.Executor(ctx, r.pool).QueryRow(ctx, query, args...).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("select processed command: %w", err)
	}
	return true, nil
}

func (r *Repository) Insert(ctx context.Context, commandID, tripID uuid.UUID) (bool, error) {
	ctx, cancel := postgres.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	query, args, err := sb.Insert("processed_commands").
		Columns("command_id", "trip_id").
		Values(commandID, tripID).
		Suffix("ON CONFLICT (command_id) DO NOTHING").
		ToSql()
	if err != nil {
		return false, fmt.Errorf("build insert processed command: %w", err)
	}
	tag, err := transaction.Executor(ctx, r.pool).Exec(ctx, query, args...)
	if err != nil {
		if isCommandConflict(err) {
			return false, nil
		}
		return false, fmt.Errorf("insert processed command: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

func isCommandConflict(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == commandPK
}
