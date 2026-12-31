package main

import (
	"context"
	"expvar"
	"runtime"
	"time"

	"github.com/joho/godotenv"

	"github.com/go-redis/redis/v8"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/auth"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/chat"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/db"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/env"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/images"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/mailer"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/ratelimiter"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store/cache"
	"go.uber.org/zap"
)

const version = "1.1.0"

//	@title			SocialMedia API
//	@description	API for SocialMedia, a social network for gophers
//	@termsOfService	http://swagger.io/terms/

//	@contact.name	API Support
//	@contact.url	http://www.swagger.io/support
//	@contact.email	support@swagger.io

//	@license.name	Apache 2.0
//	@license.url	http://www.apache.org/licenses/LICENSE-2.0.html

// @BasePath					/v1
//
// @securityDefinitions.apikey	ApiKeyAuth
// @in							header
// @name						Authorization
// @description					Type "Bearer" then a space, then your token
//
// @securityDefinitions.apikey	AdminAuth
// @in							header
// @name						Authorization
// @description					For the Admin endpoints: "Bearer", a space, then the token from /admin/login
func main() {
	_ = godotenv.Load()
	cfg := config{
		addr:        env.GetString("ADDR", ":8080"),
		apiURL:      env.GetString("EXTERNAL_URL", "localhost:8080"),
		frontendURL: env.GetString("FRONTEND_URL", "http://localhost:5173"),
		db: dbConfig{
			addr:         env.GetString("DB_ADDR", "postgres://postgres:password@localhost/socialmedia?sslmode=disable"),
			maxOpenConns: env.GetInt("DB_MAX_OPEN_CONNS", 30),
			maxIdleConns: env.GetInt("DB_MAX_IDLE_CONNS", 30),
			maxIdleTime:  env.GetString("DB_MAX_IDLE_TIME", "15m"),
		},
		redisCfg: redisConfig{
			addr:    env.GetString("REDIS_ADDR", "localhost:6379"),
			pw:      env.GetString("REDIS_PW", ""),
			db:      env.GetInt("REDIS_DB", 0),
			enabled: env.GetBool("REDIS_ENABLED", false),
		},
		env: env.GetString("ENV", "development"),
		mail: mailConfig{
			exp:       time.Hour * 24 * 3, // 3 days
			fromEmail: env.GetString("FROM_EMAIL", ""),
			sendGrid: sendGridConfig{
				apiKey: env.GetString("SENDGRID_API_KEY", ""),
			},
			mailTrap: mailTrapConfig{
				apiKey: env.GetString("MAILTRAP_API_KEY", ""),
			},
		},
		auth: authConfig{
			basic: basicConfig{
				user: env.GetString("AUTH_BASIC_USER", "admin"),
				pass: env.GetString("AUTH_BASIC_PASS", "admin"),
			},
			token: tokenConfig{
				secret: env.GetString("AUTH_TOKEN_SECRET", "example"),
				exp:    time.Hour * 24 * 3, // 3 days
				iss:    "SocialMedia",
			},
		},
		rateLimiter: ratelimiter.Config{
			RequestsPerTimeFrame: env.GetInt("RATELIMITER_REQUESTS_COUNT", 20),
			TimeFrame:            time.Second * 5,
			Enabled:              env.GetBool("RATE_LIMITER_ENABLED", true),
		},
		s3Bucket:   env.GetString("S3_BUCKET", ""),
		trustProxy: env.GetBool("TRUST_PROXY", false),
		admin: adminConfig{
			email:    env.GetString("ADMIN_EMAIL", ""),
			password: env.GetString("ADMIN_PASSWORD", ""),
		},
	}

	// Logger
	logger := zap.Must(zap.NewProduction()).Sugar()
	defer logger.Sync()

	// Admin login
	switch {
	case cfg.admin.email == "" && cfg.admin.password == "":
		logger.Warn("ADMIN_EMAIL and ADMIN_PASSWORD are not set, so the admin area is off")
	case cfg.admin.email == "" || len(cfg.admin.password) < 10:
		logger.Fatal("set both ADMIN_EMAIL and ADMIN_PASSWORD, with a password of at least 10 characters")
	}

	// Main Database
	db, err := db.New(
		cfg.db.addr,
		cfg.db.maxOpenConns,
		cfg.db.maxIdleConns,
		cfg.db.maxIdleTime,
	)
	if err != nil {
		logger.Fatal(err)
	}

	defer db.Close()
	logger.Info("database connection pool established")

	// Cache
	var rdb *redis.Client
	if cfg.redisCfg.enabled {
		rdb = cache.NewRedisClient(cfg.redisCfg.addr, cfg.redisCfg.pw, cfg.redisCfg.db)
		logger.Info("redis cache connection established")

		defer rdb.Close()
	}

	// Rate limiter
	rateLimiter := ratelimiter.NewFixedWindowLimiter(
		cfg.rateLimiter.RequestsPerTimeFrame,
		cfg.rateLimiter.TimeFrame,
	)

	// Mailer
	// In development, emails are printed in the terminal instead of sent
	var mailClient mailer.Client = mailer.LogClient{}
	if cfg.env == "production" {
		// To use SendGrid instead:
		// mailClient = mailer.NewSendgrid(cfg.mail.sendGrid.apiKey, cfg.mail.fromEmail)
		mailClient, err = mailer.NewMailTrapClient(cfg.mail.mailTrap.apiKey, cfg.mail.fromEmail)
		if err != nil {
			logger.Fatal(err)
		}
	}

	// Image storage
	var imageStorage images.Storage
	if cfg.s3Bucket != "" {
		imageStorage, err = images.NewS3Storage(context.Background(), cfg.s3Bucket)
		if err != nil {
			logger.Fatal(err)
		}
	} else {
		logger.Warn("S3_BUCKET is not set, so image and file uploads are off")
	}

	// Authenticator
	jwtAuthenticator := auth.NewJWTAuthenticator(
		cfg.auth.token.secret,
		cfg.auth.token.iss,
		cfg.auth.token.iss,
	)

	store := store.NewStorage(db)
	cacheStorage := cache.NewRedisStorage(rdb)

	app := &application{
		config:        cfg,
		store:         store,
		cacheStorage:  cacheStorage,
		logger:        logger,
		mailer:        mailClient,
		authenticator: jwtAuthenticator,
		rateLimiter:   rateLimiter,
		images:        imageStorage,

		// 10 tries every 15 minutes from one address
		adminLoginLimiter: ratelimiter.NewFixedWindowLimiter(10, 15*time.Minute),

		// 30 messages every 10 seconds from one user
		messageLimiter: ratelimiter.NewFixedWindowLimiter(30, 10*time.Second),
		// and 100 events of any kind, such as typing
		socketLimiter: ratelimiter.NewFixedWindowLimiter(100, 10*time.Second),
		chatHub:       chat.NewHub(),
	}

	// Metrics collected
	expvar.NewString("version").Set(version)
	expvar.Publish("database", expvar.Func(func() any {
		return db.Stats()
	}))
	expvar.Publish("goroutines", expvar.Func(func() any {
		return runtime.NumGoroutine()
	}))

	app.setUpFileLinks()

	mux := app.mount()

	if err := app.run(mux); err != nil {
		logger.Fatal(err)
	}
}
