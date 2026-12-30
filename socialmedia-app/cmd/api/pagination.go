package main

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

const maxPageSize = 20

// readPage reads ?limit= and ?offset= from the URL. It sends the 400 itself if one is wrong.
func (app *application) readPage(w http.ResponseWriter, r *http.Request) (store.Page, bool) {
	page := store.Page{Limit: maxPageSize}
	qs := r.URL.Query()

	if v := qs.Get("limit"); v != "" {
		limit, err := strconv.Atoi(v)
		if err != nil || limit < 1 || limit > maxPageSize {
			app.badRequestResponse(w, r, errors.New("limit must be a number from 1 to 20"))
			return page, false
		}
		page.Limit = limit
	}

	if v := qs.Get("offset"); v != "" {
		offset, err := strconv.Atoi(v)
		if err != nil || offset < 0 {
			app.badRequestResponse(w, r, errors.New("offset must be 0 or more"))
			return page, false
		}
		page.Offset = offset
	}

	return page, true
}

// sendList sends the list, or a 500 if loading it failed.
func (app *application) sendList(w http.ResponseWriter, r *http.Request, list any, err error) {
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}

	if err := app.jsonResponse(w, http.StatusOK, list); err != nil {
		app.internalServerError(w, r, err)
	}
}
