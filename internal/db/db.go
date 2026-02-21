package db

import (
	"database/sql"
	"fmt"
	"time"

	_ "github.com/lib/pq"
)

type Job struct {
	ID          string     `json:"id"`
	Status      string     `json:"status"`
	PhotoCount  int        `json:"photo_count"`
	CreatedAt   time.Time  `json:"created_at"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	Error       *string    `json:"error,omitempty"`
}

type DB struct {
	conn *sql.DB
}

func New(databaseURL string) (*DB, error) {
	conn, err := sql.Open("postgres", databaseURL)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	if err := conn.Ping(); err != nil {
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	conn.SetMaxOpenConns(10)
	conn.SetMaxIdleConns(5)
	conn.SetConnMaxLifetime(5 * time.Minute)

	if err := migrate(conn); err != nil {
		return nil, fmt.Errorf("failed to run migrations: %w", err)
	}

	return &DB{conn: conn}, nil
}

func migrate(conn *sql.DB) error {
	query := `
	CREATE TABLE IF NOT EXISTS jobs (
		id          TEXT PRIMARY KEY,
		status      TEXT NOT NULL DEFAULT 'queued',
		photo_count INTEGER NOT NULL DEFAULT 0,
		error       TEXT,
		created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		completed_at TIMESTAMPTZ
	);
	`
	_, err := conn.Exec(query)
	return err
}

func (d *DB) CreateJob(id string, photoCount int) error {
	_, err := d.conn.Exec(
		"INSERT INTO jobs (id, status, photo_count) VALUES ($1, 'queued', $2)",
		id, photoCount,
	)
	return err
}

func (d *DB) GetJob(id string) (*Job, error) {
	job := &Job{}
	err := d.conn.QueryRow(
		"SELECT id, status, photo_count, created_at, completed_at, error FROM jobs WHERE id = $1",
		id,
	).Scan(&job.ID, &job.Status, &job.PhotoCount, &job.CreatedAt, &job.CompletedAt, &job.Error)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return job, nil
}

func (d *DB) UpdateJobStatus(id, status string) error {
	if status == "done" || status == "failed" {
		_, err := d.conn.Exec(
			"UPDATE jobs SET status = $1, completed_at = NOW() WHERE id = $2",
			status, id,
		)
		return err
	}
	_, err := d.conn.Exec(
		"UPDATE jobs SET status = $1 WHERE id = $2",
		status, id,
	)
	return err
}

func (d *DB) UpdateJobError(id, errMsg string) error {
	_, err := d.conn.Exec(
		"UPDATE jobs SET status = 'failed', error = $1, completed_at = NOW() WHERE id = $2",
		errMsg, id,
	)
	return err
}

func (d *DB) Close() error {
	return d.conn.Close()
}
