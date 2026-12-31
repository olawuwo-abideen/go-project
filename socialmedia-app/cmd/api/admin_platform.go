package main

import (
	"errors"
	"net/http"
	"runtime"
	"strconv"
	"time"
)

var startedAt = time.Now()

type AdminHealthResponse struct {
	Status            string  `json:"status"` // ok or degraded
	Version           string  `json:"version"`
	Environment       string  `json:"environment"`
	UptimeSeconds     int64   `json:"uptime_seconds"`
	Database          string  `json:"database"`
	DatabaseLatencyMS float64 `json:"database_latency_ms"`
	Redis             string  `json:"redis"`
	ImageStorage      string  `json:"image_storage"`
	Goroutines        int     `json:"goroutines"`
	MemoryMB          uint64  `json:"memory_mb"`
}

type UpdateFeatureFlagPayload struct {
	// A pointer, so leaving it out is an error and not the same as false
	Enabled *bool `json:"enabled" validate:"required" example:"false"`
}

// adminStatsHandler godoc
//
//	@Summary		Platform statistics
//	@Description	Totals for the top of a dashboard
//	@Tags			Admin
//	@Produce		json
//	@Success		200	{object}	store.DashboardStats
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		AdminAuth
//	@Router			/admin/dashboard/stats [get]
func (app *application) adminStatsHandler(w http.ResponseWriter, r *http.Request) {
	stats, err := app.store.Admin.GetStats(r.Context())
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	if err := app.jsonResponse(w, http.StatusOK, stats); err != nil {
		app.internalServerError(w, r, err)
	}
}

// adminMetricsHandler godoc
//
//	@Summary		Platform metrics
//	@Description	Signups, posts, comments, likes and reports for each day, ready for a chart
//	@Tags			Admin
//	@Produce		json
//	@Param			days	query	int	false	"1 to 90 (default 7)"
//	@Success		200	{array}	store.DailyMetrics
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		AdminAuth
//	@Router			/admin/metrics [get]
func (app *application) adminMetricsHandler(w http.ResponseWriter, r *http.Request) {
	days := 7
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 90 {
			app.badRequestResponse(w, r, errors.New("days must be a number from 1 to 90"))
			return
		}
		days = n
	}

	metrics, err := app.store.Admin.GetMetrics(r.Context(), days)
	app.sendList(w, r, metrics, err)
}

// adminAuditLogsHandler godoc
//
//	@Summary		Get audit logs
//	@Description	Everything admins have done, newest first
//	@Tags			Admin
//	@Produce		json
//	@Param			action	query	string	false	"Only this action, such as user.ban"
//	@Param			limit	query	int	false	"1 to 20 (default 20)"
//	@Param			offset	query	int	false	"Number to skip"
//	@Success		200	{array}	store.AuditLog
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		AdminAuth
//	@Router			/admin/audit-logs [get]
func (app *application) adminAuditLogsHandler(w http.ResponseWriter, r *http.Request) {
	page, ok := app.readPage(w, r)
	if !ok {
		return
	}

	logs, err := app.store.Admin.GetAuditLogs(r.Context(), r.URL.Query().Get("action"), page)
	app.sendList(w, r, logs, err)
}

// adminHealthHandler godoc
//
//	@Summary		Platform health
//	@Description	Checks the database and Redis, and shows how the server is doing
//	@Tags			Admin
//	@Produce		json
//	@Success		200	{object}	AdminHealthResponse
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		AdminAuth
//	@Router			/admin/health [get]
func (app *application) adminHealthHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	res := AdminHealthResponse{
		Status:        "ok",
		Version:       version,
		Environment:   app.config.env,
		UptimeSeconds: int64(time.Since(startedAt).Seconds()),
		Database:      "ok",
		Redis:         "off",
		ImageStorage:  "off",
		Goroutines:    runtime.NumGoroutine(),
		MemoryMB:      mem.Alloc / 1024 / 1024,
	}

	latency, err := app.store.Admin.Ping(ctx)
	res.DatabaseLatencyMS = float64(latency.Microseconds()) / 1000
	if err != nil {
		app.logger.Errorw("database health check failed", "error", err)
		res.Status, res.Database = "degraded", "down"
	}

	if app.config.redisCfg.enabled {
		res.Redis = "ok"
		// User 0 never exists. We only want to know if Redis answers.
		if _, err := app.cacheStorage.Users.Get(ctx, 0); err != nil {
			app.logger.Errorw("redis health check failed", "error", err)
			res.Status, res.Redis = "degraded", "down"
		}
	}

	if app.images != nil {
		res.ImageStorage = "on"
	}

	if err := app.jsonResponse(w, http.StatusOK, res); err != nil {
		app.internalServerError(w, r, err)
	}
}

// adminFeatureFlagsHandler godoc
//
//	@Summary		Get feature flags
//	@Description	The parts of the app you can turn on and off
//	@Tags			Admin
//	@Produce		json
//	@Success		200	{array}	store.FeatureFlag
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		AdminAuth
//	@Router			/admin/feature-flags [get]
func (app *application) adminFeatureFlagsHandler(w http.ResponseWriter, r *http.Request) {
	flags, err := app.store.Admin.GetFeatureFlags(r.Context())
	app.sendList(w, r, flags, err)
}

// adminUpdateFeatureFlagHandler godoc
//
//	@Summary		Update a feature flag
//	@Description	Takes effect straight away, with no restart
//	@Tags			Admin
//	@Accept			json
//	@Produce		json
//	@Param			flagID	path	int	true	"Flag ID"
//	@Param			payload	body	UpdateFeatureFlagPayload	true	"On or off"
//	@Success		200	{object}	store.FeatureFlag
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		AdminAuth
//	@Router			/admin/feature-flags/{flagID} [patch]
func (app *application) adminUpdateFeatureFlagHandler(w http.ResponseWriter, r *http.Request) {
	flagID, ok := app.readID(w, r, "flagID", "flag")
	if !ok {
		return
	}

	var payload UpdateFeatureFlagPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	entry := app.audit(r, "feature_flag.update", "feature_flag", strconv.FormatInt(flagID, 10), map[string]any{"enabled": *payload.Enabled})

	flag, err := app.store.Admin.UpdateFeatureFlag(r.Context(), flagID, *payload.Enabled, entry)
	if err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	if err := app.jsonResponse(w, http.StatusOK, flag); err != nil {
		app.internalServerError(w, r, err)
	}
}

// requireFeature refuses the request while a feature flag is off.
func (app *application) requireFeature(key string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			enabled, err := app.store.Admin.IsFeatureEnabled(r.Context(), key)
			if err != nil {
				app.internalServerError(w, r, err)
				return
			}
			if !enabled {
				writeJSONError(w, http.StatusServiceUnavailable, "this feature is turned off at the moment")
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
