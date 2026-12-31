package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

type UpdateReportPayload struct {
	Status string  `json:"status" validate:"required,oneof=pending reviewing resolved dismissed" example:"resolved"`
	Note   *string `json:"note" validate:"omitempty,max=1000" example:"Warned the user"`
}

// adminGetReportsHandler godoc
//
//	@Summary		Get reported content
//	@Description	Reports against users and comments, oldest first
//	@Tags			Admin
//	@Produce		json
//	@Param			type	query	string	false	"user or comment"
//	@Param			status	query	string	false	"pending, reviewing, resolved or dismissed"
//	@Param			limit	query	int	false	"1 to 20 (default 20)"
//	@Param			offset	query	int	false	"Number to skip"
//	@Success		200	{array}	store.AdminReport
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		500	{object}	error
//	@Security		AdminAuth
//	@Router			/admin/reports [get]
func (app *application) adminGetReportsHandler(w http.ResponseWriter, r *http.Request) {
	kind, ok := app.readChoice(w, r, "type", "user", "comment")
	if !ok {
		return
	}
	status, ok := app.readChoice(w, r, "status", "pending", "reviewing", "resolved", "dismissed")
	if !ok {
		return
	}
	page, ok := app.readPage(w, r)
	if !ok {
		return
	}

	reports, err := app.store.Admin.GetReports(r.Context(), store.ReportFilter{Type: kind, Status: status}, page)
	app.sendList(w, r, reports, err)
}

// adminGetReportHandler godoc
//
//	@Summary		Get report details
//	@Description	The ID looks like user-4 or comment-4
//	@Tags			Admin
//	@Produce		json
//	@Param			reportID	path	string	true	"Report ID, such as user-4"
//	@Success		200	{object}	store.AdminReport
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		AdminAuth
//	@Router			/admin/reports/{reportID} [get]
func (app *application) adminGetReportHandler(w http.ResponseWriter, r *http.Request) {
	app.sendAdminReport(w, r, chi.URLParam(r, "reportID"))
}

// adminUpdateReportHandler godoc
//
//	@Summary		Update a report
//	@Description	Changes the status. The person who sent the report can see the status, but not the note.
//	@Tags			Admin
//	@Accept			json
//	@Produce		json
//	@Param			reportID	path	string	true	"Report ID, such as user-4"
//	@Param			payload	body	UpdateReportPayload	true	"New status"
//	@Success		200	{object}	store.AdminReport
//	@Failure		400	{object}	error
//	@Failure		401	{object}	error
//	@Failure		404	{object}	error
//	@Failure		500	{object}	error
//	@Security		AdminAuth
//	@Router			/admin/reports/{reportID} [patch]
func (app *application) adminUpdateReportHandler(w http.ResponseWriter, r *http.Request) {
	var payload UpdateReportPayload
	if !app.readAndValidate(w, r, &payload) {
		return
	}

	reportID := chi.URLParam(r, "reportID")
	entry := app.audit(r, "report.update", "report", reportID, map[string]any{"status": payload.Status})

	if err := app.store.Admin.UpdateReport(r.Context(), reportID, payload.Status, payload.Note, entry); err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	app.sendAdminReport(w, r, reportID)
}

func (app *application) sendAdminReport(w http.ResponseWriter, r *http.Request, reportID string) {
	report, err := app.store.Admin.GetReport(r.Context(), reportID)
	if err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	if err := app.jsonResponse(w, http.StatusOK, report); err != nil {
		app.internalServerError(w, r, err)
	}
}
