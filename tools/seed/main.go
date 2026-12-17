// Command seed idempotently seeds default core categories (and an optional local dev admin user).
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type categorySeed struct {
	Slug string
	Name string
}

var defaultCategories = []categorySeed{
	{Slug: "tech", Name: "Tech"},
	{Slug: "bootcamp", Name: "Bootcamp"},
	{Slug: "hackathon", Name: "Hackathon"},
	{Slug: "contest", Name: "Contest"},
	{Slug: "workshop", Name: "Workshop"},
	{Slug: "career", Name: "Career"},
	{Slug: "community", Name: "Community"},
	{Slug: "arts", Name: "Arts & Culture"},
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	dbURL := coreDBURLFromEnv()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		log.Fatalf("connect core db: %v", err)
	}
	defer pool.Close()

	if err := seedCategories(ctx, pool); err != nil {
		log.Fatalf("seed categories: %v", err)
	}
	fmt.Printf("Seeded %d categories into core.\n", len(defaultCategories))

	adminEmail := strings.ToLower(strings.TrimSpace(os.Getenv("SEED_ADMIN_EMAIL")))
	if adminEmail != "" {
		appEnv := strings.TrimSpace(os.Getenv("APP_ENV"))
		if appEnv != "" && appEnv != "local" {
			log.Fatalf("refusing to seed admin user outside APP_ENV=local (got %q)", appEnv)
		}
		if err := seedLocalAdmin(ctx, pool, adminEmail); err != nil {
			log.Fatalf("seed local admin: %v", err)
		}
		fmt.Printf("Ensured local dev admin user %q.\n", adminEmail)
	}
}

func coreDBURLFromEnv() string {
	if raw := strings.TrimSpace(os.Getenv("DB_URL")); raw != "" {
		return raw
	}
	host := envOrDefault("DB_HOST", "localhost")
	port := envOrDefault("DB_PORT", "5432")
	pass := envOrDefault("DB_PASSWORD_CORE", "core_dev_password")
	return fmt.Sprintf("postgres://core_svc:%s@%s:%s/core?sslmode=disable", pass, host, port)
}

func seedCategories(ctx context.Context, pool *pgxpool.Pool) error {
	now := time.Now().UTC()
	for _, cat := range defaultCategories {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if _, err := pool.Exec(
			ctx,
			`INSERT INTO categories (id, slug, name, created_at)
			 VALUES ($1, $2, $3, $4)
			 ON CONFLICT (slug) DO UPDATE SET name = EXCLUDED.name`,
			id, cat.Slug, cat.Name, now,
		); err != nil {
			return fmt.Errorf("upsert category %s: %w", cat.Slug, err)
		}
	}
	return nil
}

func seedLocalAdmin(ctx context.Context, pool *pgxpool.Pool, email string) error {
	if !strings.Contains(email, "@") {
		return fmt.Errorf("invalid SEED_ADMIN_EMAIL %q", email)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	_, err = pool.Exec(
		ctx,
		`INSERT INTO users (id, email, name, language, is_admin, created_at, updated_at)
		 VALUES ($1, $2, 'Dev Admin', 'en', TRUE, $3, $3)
		 ON CONFLICT (email) DO UPDATE SET is_admin = TRUE, updated_at = EXCLUDED.updated_at`,
		id, email, now,
	)
	return err
}

func envOrDefault(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}
