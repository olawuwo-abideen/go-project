package initializers

import (
	"log"
	"os"
	"time"

	"github.com/joho/godotenv"
)

func LoadEnvVariables() {
	err := godotenv.Load()
	if err != nil {
		log.Fatal("Error loading .env file")
	}

	if os.Getenv("JWT_SECRET") == "" {
		log.Fatal("JWT_SECRET is not set")
	}

	// NEW: check the token expiry time is valid
	expiresIn, err := time.ParseDuration(os.Getenv("JWT_EXPIRATION_TIME"))
	if err != nil || expiresIn <= 0 {
		log.Fatal("JWT_EXPIRATION_TIME is missing or invalid, use a value like 24h")
	}
}
