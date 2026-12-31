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
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/chat"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/env"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/images"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/mailer"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/ratelimiter"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store/cache"
	httpSwagger "github.com/swaggo/http-swagger/v2"
)

type application struct {
	config            config
	store             store.Storage
	cacheStorage      cache.Storage
	logger            *zap.SugaredLogger
	mailer            mailer.Client
	authenticator     auth.Authenticator
	rateLimiter       ratelimiter.Limiter
	images            images.Storage // nil when S3 is not set up
	adminLoginLimiter ratelimiter.Limiter
	messageLimiter    ratelimiter.Limiter
	socketLimiter     ratelimiter.Limiter
	chatHub           *chat.Hub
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
	admin       adminConfig
	trustProxy  bool
}

type adminConfig struct {
	email    string
	password string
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
	if app.config.trustProxy {
		// Anyone can fake these headers, so only read them when a proxy in front sets them
		r.Use(middleware.RealIP)
	}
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
	r.Use(skipForSocket(middleware.Timeout(60 * time.Second)))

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
			r.With(app.requireFeature("posts")).Post("/", app.createPostHandler)

			r.Route("/{postID}", func(r chi.Router) {
				r.Use(app.postsContextMiddleware)
				r.Get("/", app.getPostHandler)

				r.Patch("/", app.checkPostOwnership(app.updatePostHandler))
				r.Delete("/", app.checkPostOwnership(app.deletePostHandler))

				r.With(app.requireFeature("image_uploads")).Post("/images", app.checkPostOwnership(app.addPostImageHandler))
				r.Delete("/images/{imageID}", app.checkPostOwnership(app.deletePostImageHandler))

				r.Put("/like", app.likePostHandler)
				r.Put("/unlike", app.unlikePostHandler)
				r.Get("/likes", app.getPostLikesHandler)
				r.Get("/likes/count", app.getPostLikesCountHandler)

				r.Route("/comments", func(r chi.Router) {
					r.With(app.requireFeature("comments")).Post("/", app.createCommentHandler)
					r.Get("/", app.getCommentsHandler)

					r.Route("/{commentID}", func(r chi.Router) {
						r.Use(app.commentsContextMiddleware)

						r.Get("/", app.getCommentHandler)
						r.Delete("/", app.deleteCommentHandler)
						r.Put("/like", app.likeCommentHandler)
						r.Put("/unlike", app.unlikeCommentHandler)
						r.With(app.requireFeature("comments")).Post("/replies", app.replyToCommentHandler)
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
				r.With(app.requireFeature("image_uploads")).Put("/profile-image", app.updateProfileImageHandler)

				r.Get("/posts", app.getCurrentUserPostsHandler)
				r.With(app.postsContextMiddleware).Get("/posts/{postID}", app.getCurrentUserPostByIDHandler)

				r.Patch("/visibility", app.updateVisibilityHandler)
				r.Get("/follow-requests", app.getFollowRequestsHandler)
				r.Put("/follow-requests/{userID}/accept", app.acceptFollowRequestHandler)
				r.Put("/follow-requests/{userID}/decline", app.declineFollowRequestHandler)
				r.Get("/blocked", app.getBlockedUsersHandler)
				r.Get("/reports", app.getMyReportsHandler)
				r.Get("/reports/{reportID}", app.getMyReportHandler)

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
				r.Put("/block", app.blockUserHandler)
				r.Put("/unblock", app.unblockUserHandler)
				r.Post("/report", app.reportUserHandler)
			})

			r.Group(func(r chi.Router) {
				r.Use(app.AuthTokenMiddleware)
				r.Get("/feed", app.getUserFeedHandler)
			})
		})

		// Live chat. The ticket is the login here, so it has no token middleware.
		r.Get("/ws", app.socketHandler)
		r.With(app.AuthTokenMiddleware).Post("/ws/ticket", app.createSocketTicketHandler)

		r.Route("/conversations", func(r chi.Router) {
			r.Use(app.AuthTokenMiddleware)

			r.With(app.requireFeature("messages")).Post("/", app.createConversationHandler)
			r.Get("/", app.getConversationsHandler)
			r.Get("/{conversationID}", app.getConversationHandler)
			r.Post("/{conversationID}/messages", app.sendMessageHandler)
			r.Get("/{conversationID}/messages", app.getMessagesHandler)
			r.With(app.requireFeature("image_uploads")).Post("/{conversationID}/attachments", app.sendAttachmentHandler)
			r.Post("/{conversationID}/read", app.markConversationReadHandler)
		})

		r.Route("/notifications", func(r chi.Router) {
			r.Use(app.AuthTokenMiddleware)

			r.Get("/", app.getNotificationsHandler)
			r.Delete("/", app.clearNotificationsHandler)
			r.Get("/unread-count", app.getUnreadCountHandler)
			r.Post("/read-all", app.markAllNotificationsReadHandler)
			r.Get("/preferences", app.getNotificationPreferencesHandler)
			r.Patch("/preferences", app.updateNotificationPreferencesHandler)

			r.Get("/{notificationID}", app.getNotificationHandler)
			r.Delete("/{notificationID}", app.deleteNotificationHandler)
			r.Patch("/{notificationID}/read", app.markNotificationReadHandler)
		})

		r.Route("/admin", func(r chi.Router) {
			r.Post("/login", app.adminLoginHandler)

			// Everything below needs an admin token
			r.Group(func(r chi.Router) {
				r.Use(app.AdminMiddleware)

				r.Post("/logout", app.adminLogoutHandler)

				r.Get("/reports", app.adminGetReportsHandler)
				r.Get("/reports/{reportID}", app.adminGetReportHandler)
				r.Patch("/reports/{reportID}", app.adminUpdateReportHandler)

				r.Get("/users", app.adminGetUsersHandler)
				r.Get("/users/{userID}", app.adminGetUserHandler)
				r.Patch("/users/{userID}", app.adminUpdateUserHandler)
				r.Post("/users/{userID}/suspend", app.adminSuspendUserHandler)
				r.Post("/users/{userID}/ban", app.adminBanUserHandler)

				r.Get("/posts", app.adminGetPostsHandler)
				r.Post("/posts/{postID}/remove", app.adminRemovePostHandler)
				r.Get("/comments", app.adminGetCommentsHandler)
				r.Post("/comments/{commentID}/remove", app.adminRemoveCommentHandler)

				r.Get("/dashboard/stats", app.adminStatsHandler)
				r.Get("/metrics", app.adminMetricsHandler)
				r.Get("/audit-logs", app.adminAuditLogsHandler)
				r.Get("/health", app.adminHealthHandler)
				r.Get("/feature-flags", app.adminFeatureFlagsHandler)
				r.Patch("/feature-flags/{flagID}", app.adminUpdateFeatureFlagHandler)
			})
		})

		// Public routes
		r.Route("/auth", func(r chi.Router) {
			r.With(app.requireFeature("signups")).Post("/signup", app.registerUserHandler)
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

	// Shutdown doesn't know about WebSockets, so we close them ourselves
	srv.RegisterOnShutdown(app.chatHub.StopAll)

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
