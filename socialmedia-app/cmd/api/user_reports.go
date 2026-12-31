package main

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

type ReportUserPayload struct {
	Reason  string `json:"reason" validate:"required,oneof=spam harassment hate violence nudity impersonation other" example:"harassment"`
	Details string `json:"details" validate:"max=500" example:"Sending me abusive comments"`
}

// reportUserHandler godoc
//
//	@Summary		Report a user
//	@Description	You can report a user once. Reasons: spam, harassment, hate, violence, nudity, impersonation, other.
//	@Tags			Users
//	@Accept			json
//	@Produce		json
//	@Param			userID	path	int	true	"User ID"
//	@Param			payload	body	ReportUserPayload	true	"Why you are reporting them"
//	@Success		201	{object}	store.UserReport
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		409	{object}	error	"Already reported"
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/{userID}/report [post]
func (app *application) reportUserHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := app.readOtherUserID(w, r, "you can't report yourself")
	if !ok {
		return
	}

	var payload ReportUserPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	ctx := r.Context()
	reporterID := getUserFromContext(r).ID

	// This works even if one of them has blocked the other
	reportID, err := app.store.UserReports.Create(ctx, reporterID, userID, payload.Reason, payload.Details)
	if errors.Is(err, store.ErrConflict) {
		app.conflictResponse(w, r, errors.New("you have already reported this user"))
		return
	}
	if err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	report, err := app.store.UserReports.GetByID(ctx, reportID, reporterID)
	if err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	if err := app.jsonResponse(w, http.StatusCreated, report); err != nil {
		app.internalServerError(w, r, err)
	}
}

// getMyReportsHandler godoc
//
//	@Summary		List the reports I submitted
//	@Description	Your reports against users, newest first
//	@Tags			Profile
//	@Produce		json
//	@Param			limit	query	int	false	"1 to 20 (default 20)"
//	@Param			offset	query	int	false	"Number to skip"
//	@Success		200	{array}	store.UserReport
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/me/reports [get]
func (app *application) getMyReportsHandler(w http.ResponseWriter, r *http.Request) {
	page, ok := app.readPage(w, r)
	if !ok {
		return
	}

	list, err := app.store.UserReports.GetByReporter(r.Context(), getUserFromContext(r).ID, page)
	app.sendList(w, r, list, err)
}

// getMyReportHandler godoc
//
//	@Summary		Get one report I submitted
//	@Description	Returns the report only if you sent it
//	@Tags			Profile
//	@Produce		json
//	@Param			reportID	path	int	true	"Report ID"
//	@Success		200	{object}	store.UserReport
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		ApiKeyAuth
//	@Router			/users/me/reports/{reportID} [get]
func (app *application) getMyReportHandler(w http.ResponseWriter, r *http.Request) {
	reportID, err := strconv.ParseInt(chi.URLParam(r, "reportID"), 10, 64)
	if err != nil {
		app.badRequestResponse(w, r, errors.New("report ID must be a number"))
		return
	}

	report, err := app.store.UserReports.GetByID(r.Context(), reportID, getUserFromContext(r).ID)
	if err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	if err := app.jsonResponse(w, http.StatusOK, report); err != nil {
		app.internalServerError(w, r, err)
	}
}
