package pgvector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"
	pgxvec "github.com/pgvector/pgvector-go/pgx"
	"xiaoifei.top/go-rag/vector"
)

type Options struct {
	DSN          string
	EmbeddingDim int
}

type Store struct {
	PgPool *pgxpool.Pool
}

func New(ctx context.Context, opts Options) (*Store, error) {
	if opts.DSN == "" {
		return nil, errors.New("postgres DSN is required")
	}

	if opts.EmbeddingDim <= 0 {
		return nil, errors.New("vector dimension must be positive")
	}

	// Ensure pgvector extension exists before creating the pool.
	if err := ensureExtension(ctx, opts.DSN); err != nil {
		return nil, fmt.Errorf("install extention: %w", err)
	}

	poolConfig, err := pgxpool.ParseConfig(opts.DSN)
	if err != nil {
		return nil, fmt.Errorf("parse postgres config: %w", err)
	}

	// Register pgvector types on every newly established connection.
	poolConfig.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		return pgxvec.RegisterTypes(ctx, conn)
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("create postgres pool: %w", err)
	}

	// Ping forces a connection and verifies that the database is reachable.
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}

	s := &Store{
		PgPool: pool,
	}
	// Run database migrations to ensure the required tables and indexes exist.
	if err := s.migrate(ctx, opts.EmbeddingDim); err != nil {
		pool.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}

	return s, nil
}

func ensureExtension(ctx context.Context, dsn string) error {
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return fmt.Errorf("connect postgres to ensure extension: %w", err)
	}
	defer conn.Close(ctx)

	_, err = conn.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS vector")
	if err != nil {
		return fmt.Errorf("ensure pgvector extension: %w", err)
	}

	return nil
}

func (s *Store) migrate(ctx context.Context, dim int) error {
	stmts := []string{
		fmt.Sprintf(`CREATE TABLE documents (
		id TEXT PRIMARY KEY,
		content TEXT NOT NULL,
		metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
		embedding VECTOR(%d) NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW());
		`, dim),
		`CREATE INDEX documents_embedding_idx
			ON documents
			USING hnsw (embedding vector_cosine_ops);`,
	}

	for _, q := range stmts {
		if _, err := s.PgPool.Exec(ctx, q); err != nil {
			return fmt.Errorf("exec %q: %w", firstLine(q), err)
		}
	}
	return nil
}

func firstLine(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			return s[:i]
		}
	}
	return s
}

// Close implements [vector.Store].
func (s *Store) Close() error {
	if s.PgPool != nil {
		s.PgPool.Close()
	}
	return nil
}

// Delete implements [vector.Store].
func (s *Store) Delete(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}

	_, err := s.PgPool.Exec(ctx, `
		DELETE FROM documents
		WHERE id = ANY($1)
	`, ids)

	return err
}

// DeleteBySource implements [vector.Store].
func (s *Store) DeleteBySource(ctx context.Context, source string) error {
	if source == "" {
		return nil
	}

	_, err := s.PgPool.Exec(ctx, `
		DELETE FROM documents
		WHERE metadata->>'source' = $1
	`, source)

	return err
}

// Query implements [vector.Store].
func (s *Store) Query(ctx context.Context, embedding []float32, topK int) ([]vector.Result, error) {
	if topK <= 0 {
		return nil, nil
	}

	stmt := `
	SELECT 
		id,
		content,
		metadata,
		embedding,
		1 - (embedding <=> $1) AS score
	FROM documents
	ORDER BY embedding <=> $1 ASC
	LIMIT $2
	`

	rows, err := s.PgPool.Query(ctx, stmt, pgvector.NewVector(embedding), topK)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []vector.Result
	for rows.Next() {
		var result vector.Result
		var metadata []byte

		err := rows.Scan(&result.ID, &result.Content, &metadata, result.Score)
		if err != nil {
			return nil, err
		}
		if err := unmarshallMetadata(metadata, &result.Metadata); err != nil {
			return nil, fmt.Errorf("metadata for %s: %w", result.ID, err)
		}

		results = append(results, result)
	}

	return results, rows.Err()
}

func unmarshallMetadata(raw []byte, data *map[string]string) error {
	if len(raw) == 0 {
		*data = map[string]string{}
		return nil
	}
	return json.Unmarshal(raw, data)
}

// Upsert implements [vector.Store].
func (s *Store) Upsert(ctx context.Context, docs []vector.Document) error {
	if len(docs) == 0 {
		return nil
	}

	tx, err := s.PgPool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	stmt := `
		INSERT INTO documents (id, content, metadata, embedding)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (id) DO UPDATE SET
			content = EXCLUDED.content,
			metadata = EXCLUDED.metadata,
			embedding = EXCLUDED.embedding`

	for _, doc := range docs {
		metadataJSON, err := marshallMetadata(doc.Metadata)
		if err != nil {
			return fmt.Errorf("metadata for %s: %w", doc.ID, err)
		}

		if _, err = tx.Exec(ctx, stmt, doc.ID, doc.Content, metadataJSON, pgvector.NewVector(doc.Embedding)); err != nil {
			return fmt.Errorf("upsert: %s: %w", doc.ID, err)
		}
	}
	return tx.Commit(ctx)
}

func marshallMetadata(metadata map[string]string) ([]byte, error) {
	if len(metadata) == 0 {
		return []byte("{}"), nil
	}
	return json.Marshal(metadata)
}
