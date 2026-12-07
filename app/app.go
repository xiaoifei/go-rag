package app

import (
	"context"
	"log"
	"os"

	"xiaoifei.top/go-rag/chat"
	"xiaoifei.top/go-rag/config"
	"xiaoifei.top/go-rag/llm"
	"xiaoifei.top/go-rag/vector"
	"xiaoifei.top/go-rag/vector/pgvector"
)

func Run(ctx context.Context, cfg config.Config) error {
	logger := log.New(os.Stderr, "[rag] ", log.LstdFlags)

	client := llm.New(cfg)

	store, err := openStore(ctx, cfg)
	if err != nil {
		logger.Printf("vector store disabled: %v\n", err)
	}
	if store != nil {
		logger.Println("vector store ready")
		defer store.Close()
	}

	return chat.RunREPL(ctx, client, chat.Options{
		SystemPromptFile: cfg.SystemPromptFile,
	})
}

func openStore(ctx context.Context, cfg config.Config) (vector.Store, error) {
	if cfg.DatabaseURL == "" {
		return nil, nil
	}

	store, err := pgvector.New(ctx, pgvector.Options{
		DSN:          cfg.DatabaseURL,
		EmbeddingDim: cfg.EmbeddingDim,
	})
	// Return nil explicitly on error to avoid converting a typed nil pointer into a non-nil interface.
	if err != nil {
		return nil, err
	}
	return store, nil
}
