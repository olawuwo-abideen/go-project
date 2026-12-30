package main

import (
	"context"
	"errors"
	"expvar"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"go.uber.org/zap"

	"github.com/olawuwo-abideen/go-project/socialmedia-app/docs" // This is required to generate swagger docs
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/auth"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/env"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/images"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/mailer"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/ratelimiter"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store/cache"
	httpSwagger "github.com/swaggo/http-swagger/v2"
)

type application struct {
	config        config
	store         store.Storage
	cacheStorage  cache.Storage
	logger        *zap.SugaredLogger
	mailer        mailer.Client
	authenticator auth.Authenticator
	rateLimiter   ratelimiter.Limiter
	images        images.Storage // nil when S3 is not set up
}

type config struct {
	addr        string
	db          dbConfig
	env         string
	apiURL      string
	mail        mailConfig
	frontendURL string
	auth        authConfig
	redisCfg    redisConfig
	rateLimiter ratelimiter.Config
	s3Bucket    string
}

type redisConfig struct {
	addr    string
	pw      string
	db      int
	enabled bool
}

type authConfig struct {
	basic basicConfig
	token tokenConfig
}

type tokenConfig struct {
	secret string
	exp    time.Duration
	iss    string
}

type basicConfig struct {
	user string
	pass string
}

type mailConfig struct {
	sendGrid  sendGridConfig
	mailTrap  mailTrapConfig
	fromEmail string
	exp       time.Duration
}

type mailTrapConfig struct {
	apiKey string
}

type sendGridConfig struct {
	apiKey string
}

type dbConfig struct {
	addr         string
	maxOpenConns int
	maxIdleConns int
	maxIdleTime  string
}

func (app *application) mount() http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{env.GetString("CORS_ALLOWED_ORIGIN", "http://localhost:5174")},
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-CSRF-Token"},
		ExposedHeaders:   []string{"Link"},
		AllowCredentials: false,
		MaxAge:           300, // Maximum value not ignored by any of major browsers
	}))

	if app.config.rateLimiter.Enabled {
		r.Use(app.RateLimiterMiddleware)
	}

	// Set a timeout value on the request context (ctx), that will signal
	// through ctx.Done() that the request has timed out and further
	// processing should be stopped.
	r.Use(middleware.Timeout(60 * time.Second))

	r.Route("/v1", func(r chi.Router) {
		// Operations
		r.Get("/health", app.healthCheckHandler)
		r.With(app.BasicAuthMiddleware()).Get("/debug/vars", expvar.Handler().ServeHTTP)

		r.Get("/swagger-test", func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte("swagger works"))
		})

		// docsURL := "http://localhost:8080/swagger/doc.json"
		// docsURL := fmt.Sprintf("%s/swagger/doc.json", app.config.addr)
		// r.Get("/swagger/*", httpSwagger.Handler(httpSwagger.URL(docsURL)))
		r.Get("/swagger/*", httpSwagger.Handler(
			httpSwagger.URL("/v1/swagger/doc.json"),
		))
		r.Get("/swagger/doc.json", func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, "./docs/swagger.json")
		})

		r.Route("/posts", func(r chi.Router) {
			r.Use(app.AuthTokenMiddleware)
			r.Post("/", app.createPostHandler)

			r.Route("/{postID}", func(r chi.Router) {
				r.Use(app.postsContextMiddleware)
				r.Get("/", app.getPostHandler)

				r.Patch("/", app.checkPostOwnership(app.updatePostHandler))
				r.Delete("/", app.checkPostOwnership(app.deletePostHandler))

				r.Put("/like", app.likePostHandler)
				r.Put("/unlike", app.unlikePostHandler)
				r.Get("/likes", app.getPostLikesHandler)
				r.Get("/likes/count", app.getPostLikesCountHandler)

				r.Route("/comments", func(r chi.Router) {
					r.Post("/", app.createCommentHandler)
					r.Get("/", app.getCommentsHandler)

					r.Route("/{commentID}", func(r chi.Router) {
						r.Use(app.commentsContextMiddleware)

						r.Get("/", app.getCommentHandler)
						r.Delete("/", app.deleteCommentHandler)
						r.Put("/like", app.likeCommentHandler)
						r.Put("/unlike", app.unlikeCommentHandler)
						r.Post("/replies", app.replyToCommentHandler)
						r.Get("/replies", app.getRepliesHandler)
						r.Post("/report", app.reportCommentHandler)
					})
				})
			})
		})

		r.Route("/feed", func(r chi.Router) {
			r.Use(app.AuthTokenMiddleware)

			r.Get("/personalised", app.getPersonalisedFeedHandler)
			r.Get("/trending", app.getTrendingFeedHandler)
			r.Get("/latest", app.getLatestFeedHandler)
		})

		r.Route("/users", func(r chi.Router) {
			r.Put("/activate/{token}", app.activateUserHandler)

			// The logged-in user's own account
			r.Route("/me", func(r chi.Router) {
				r.Use(app.AuthTokenMiddleware)

				r.Get("/", app.getCurrentUserProfileHandler)
				r.Patch("/", app.updateCurrentUserProfileHandler)
				r.Put("/profile-image", app.updateProfileImageHandler)

				r.Get("/posts", app.getCurrentUserPostsHandler)
				r.With(app.postsContextMiddleware).Get("/posts/{postID}", app.getCurrentUserPostByIDHandler)

				r.Post("/enable-2fa", app.enableTwoFactorHandler)
				r.Post("/confirm-2fa", app.confirmTwoFactorHandler)
				r.Post("/disable-2fa", app.disableTwoFactorHandler)

				r.Post("/delete-account", app.requestAccountDeletionHandler)
				r.Post("/delete-account/confirm", app.confirmAccountDeletionHandler)
			})

			r.Route("/{userID}", func(r chi.Router) {
				r.Use(app.AuthTokenMiddleware)

				r.Get("/", app.getUserHandler)
				r.Get("/posts", app.getUserPostsHandler)
				r.Get("/followers", app.getFollowersHandler)
				r.Get("/following", app.getFollowingHandler)
				r.Put("/follow", app.followUserHandler)
				r.Put("/unfollow", app.unfollowUserHandler)
			})

			r.Group(func(r chi.Router) {
				r.Use(app.AuthTokenMiddleware)
				r.Get("/feed", app.getUserFeedHandler)
			})
		})

		// Public routes
		r.Route("/auth", func(r chi.Router) {
			r.Post("/signup", app.registerUserHandler)
			r.Post("/login", app.createTokenHandler)
			r.Post("/verify-otp", app.verifyOTPHandler)
			r.Post("/verify-email", app.verifyEmailHandler)
			r.Post("/resend-verification-email", app.resendVerificationEmailHandler)
			r.Post("/forget-password", app.forgetPasswordHandler)
			r.Post("/reset-password", app.resetPasswordHandler)

			// Needs a login token
			r.With(app.AuthTokenMiddleware).Post("/logout", app.logoutHandler)
		})
	})

	return r
}

func (app *application) run(mux http.Handler) error {
	// Docs
	docs.SwaggerInfo.Version = version
	docs.SwaggerInfo.Host = app.config.apiURL
	docs.SwaggerInfo.BasePath = "/v1"

	srv := &http.Server{
		Addr:         app.config.addr,
		Handler:      mux,
		WriteTimeout: time.Second * 30,
		ReadTimeout:  time.Second * 10,
		IdleTimeout:  time.Minute,
	}

	shutdown := make(chan error)

	go func() {
		quit := make(chan os.Signal, 1)

		signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
		s := <-quit

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		app.logger.Infow("signal caught", "signal", s.String())

		shutdown <- srv.Shutdown(ctx)
	}()

	app.logger.Infow("server has started", "addr", app.config.addr, "env", app.config.env)

	err := srv.ListenAndServe()
	if !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	err = <-shutdown
	if err != nil {
		return err
	}

	app.logger.Infow("server has stopped", "addr", app.config.addr, "env", app.config.env)

	return nil
}
