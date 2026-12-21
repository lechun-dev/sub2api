package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"log"

	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

const cleanupConversationArchiveMaxBatchSize = 5000

type conversationArchiveCandidate struct {
	id             int64
	normalizedJSON []byte
	changed        bool
}

type conversationArchiveCleanupStats struct {
	scanned int64
	changed int64
	updated int64
}

func main() {
	execute := flag.Bool("execute", false, "update matched rows (default is dry-run)")
	batchSize := flag.Int("batch-size", 1000, "scan/update batch size (1-5000)")
	flag.Parse()

	if *batchSize < 1 || *batchSize > cleanupConversationArchiveMaxBatchSize {
		log.Fatalf("--batch-size must be between 1 and %d", cleanupConversationArchiveMaxBatchSize)
	}

	cfg, err := config.LoadForBootstrap()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	client, db, err := repository.InitEnt(cfg)
	if err != nil {
		log.Fatalf("initialize database: %v", err)
	}
	defer func() { _ = client.Close() }()

	stats, err := cleanupConversationArchive(context.Background(), db, *batchSize, *execute)
	if err != nil {
		log.Fatalf("cleanup failed: %v", err)
	}

	mode := "dry-run"
	if *execute {
		mode = "execute"
	}
	fmt.Printf("mode=%s scanned=%d changed=%d updated=%d\n",
		mode, stats.scanned, stats.changed, stats.updated)
}

func cleanupConversationArchive(ctx context.Context, db *sql.DB, batchSize int, execute bool) (conversationArchiveCleanupStats, error) {
	stats := conversationArchiveCleanupStats{}
	var cursor int64

	for {
		rows, err := db.QueryContext(ctx, `
			SELECT id, request_messages
			FROM conversation_archives
			WHERE id > $1
			  AND jsonb_typeof(request_messages) = 'array'
			  AND (
				jsonb_array_length(request_messages) > 1
				OR (
					jsonb_array_length(request_messages) = 1
					AND (
						COALESCE(request_messages->0->>'role', '') <> 'user'
						OR COALESCE(request_messages->0->>'content', '') ILIKE '%<system-reminder%'
						OR COALESCE(request_messages->0->>'content', '') ILIKE '%<environment_context%'
					)
				)
			  )
			ORDER BY id ASC
			LIMIT $2`, cursor, batchSize)
		if err != nil {
			return stats, err
		}

		batch := make([]conversationArchiveCandidate, 0, batchSize)
		for rows.Next() {
			var id int64
			var raw []byte
			if err := rows.Scan(&id, &raw); err != nil {
				_ = rows.Close()
				return stats, err
			}
			candidate, err := buildConversationArchiveCandidate(id, raw)
			if err != nil {
				_ = rows.Close()
				return stats, fmt.Errorf("conversation archive id=%d: %w", id, err)
			}
			batch = append(batch, candidate)
			cursor = id
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return stats, err
		}
		_ = rows.Close()
		if len(batch) == 0 {
			break
		}

		updatedCandidates := make([]conversationArchiveCandidate, 0, len(batch))
		for _, candidate := range batch {
			stats.scanned++
			if candidate.changed {
				stats.changed++
				updatedCandidates = append(updatedCandidates, candidate)
			}
		}

		if !execute || len(updatedCandidates) == 0 {
			continue
		}

		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return stats, err
		}
		for _, candidate := range updatedCandidates {
			if _, err := tx.ExecContext(ctx,
				`UPDATE conversation_archives SET request_messages = $2::jsonb WHERE id = $1`,
				candidate.id, string(candidate.normalizedJSON)); err != nil {
				_ = tx.Rollback()
				return stats, err
			}
		}
		if err := tx.Commit(); err != nil {
			return stats, err
		}
		stats.updated += int64(len(updatedCandidates))
	}

	return stats, nil
}

func buildConversationArchiveCandidate(id int64, raw []byte) (conversationArchiveCandidate, error) {
	var messages []service.ConversationArchiveMessage
	if err := json.Unmarshal(raw, &messages); err != nil {
		return conversationArchiveCandidate{}, fmt.Errorf("decode request_messages: %w", err)
	}
	normalized := service.NormalizeConversationArchiveMessages(messages)
	if conversationArchiveMessagesEqual(messages, normalized) {
		return conversationArchiveCandidate{id: id}, nil
	}
	if normalized == nil {
		normalized = []service.ConversationArchiveMessage{}
	}
	payload, err := json.Marshal(normalized)
	if err != nil {
		return conversationArchiveCandidate{}, fmt.Errorf("encode request_messages: %w", err)
	}
	return conversationArchiveCandidate{id: id, normalizedJSON: payload, changed: true}, nil
}

func conversationArchiveMessagesEqual(a, b []service.ConversationArchiveMessage) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Role != b[i].Role || a[i].Content != b[i].Content {
			return false
		}
	}
	return true
}
