package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/hamzgi/KubeCompass/services/api/internal/database"
	"github.com/hamzgi/KubeCompass/services/api/migrations"
)

func main() {
	db, err := database.Open(os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := database.Migrate(ctx, db, migrations.Files); err != nil {
		log.Fatal(err)
	}
	log.Println("database migrations are up to date")
}
