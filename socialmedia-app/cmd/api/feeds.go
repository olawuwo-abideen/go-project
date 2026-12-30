package main

import "net/http"

// getPersonalisedFeedHandler godoc
//
//	@Summary		Personalised feed
//	@Description	Posts picked for you: people you follow, tags you have liked, and popular posts. Your own posts are left out.
//	@Tags			Feed
//	@Produce		json
//	@Param			limit	query		int	false	"1 to 20 (default 20)"
//	@Param			offset	query		int	false	"Number to skip"
//	@Success		200		{array}		store.PostWithMetadata
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		500		{object}	error
//	@Security		ApiKeyAuth
//	@Router			/feed/personalised [get]
func (app *application) getPersonalisedFeedHandler(w http.ResponseWriter, r *http.Request) {
	page, ok := app.readPage(w, r)
	if !ok {
		return
	}

	feed, err := app.store.Posts.GetPersonalisedFeed(r.Context(), getUserFromContext(r).ID, page)
	app.sendList(w, r, feed, err)
}

// getTrendingFeedHandler godoc
//
//	@Summary		Trending feed
//	@Description	Posts from the last 7 days with the most likes and comments for their age
//	@Tags			Feed
//	@Produce		json
//	@Param			limit	query		int	false	"1 to 20 (default 20)"
//	@Param			offset	query		int	false	"Number to skip"
//	@Success		200		{array}		store.PostWithMetadata
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		500		{object}	error
//	@Security		ApiKeyAuth
//	@Router			/feed/trending [get]
func (app *application) getTrendingFeedHandler(w http.ResponseWriter, r *http.Request) {
	page, ok := app.readPage(w, r)
	if !ok {
		return
	}

	feed, err := app.store.Posts.GetTrendingFeed(r.Context(), getUserFromContext(r).ID, page)
	app.sendList(w, r, feed, err)
}

// getLatestFeedHandler godoc
//
//	@Summary		Latest feed
//	@Description	Everyone's posts, newest first
//	@Tags			Feed
//	@Produce		json
//	@Param			limit	query		int	false	"1 to 20 (default 20)"
//	@Param			offset	query		int	false	"Number to skip"
//	@Success		200		{array}		store.PostWithMetadata
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		500		{object}	error
//	@Security		ApiKeyAuth
//	@Router			/feed/latest [get]
func (app *application) getLatestFeedHandler(w http.ResponseWriter, r *http.Request) {
	page, ok := app.readPage(w, r)
	if !ok {
		return
	}

	feed, err := app.store.Posts.GetLatestFeed(r.Context(), getUserFromContext(r).ID, page)
	app.sendList(w, r, feed, err)
}
