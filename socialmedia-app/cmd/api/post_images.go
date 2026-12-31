package main

import (
	"errors"
	"net/http"

	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

// addPostImageHandler godoc
//
//	@Summary		Add an image to my post
//	@Description	A JPEG, PNG or WebP of up to 5 MB. Send one at a time, up to 4 for each post.
//	@Tags			Posts
//	@Accept			multipart/form-data
//	@Produce		json
//	@Param			postID	path		int		true	"Post ID"
//	@Param			image	formData	file	true	"Image"
//	@Success		201		{object}	store.PostImage
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		403		{object}	error	"Not your post"
//	@Failure		404		{object}	error
//	@Failure		409		{object}	error	"The post already has 4 images"
//	@Failure		500		{object}	error
//	@Failure		503		{object}	error	"S3 is not set up"
//	@Security		ApiKeyAuth
//	@Router			/posts/{postID}/images [post]
func (app *application) addPostImageHandler(w http.ResponseWriter, r *http.Request) {
	post := getPostFromCtx(r)
	ctx := r.Context()

	// Say so before they wait for an upload. AddImage checks again.
	if len(post.Images) >= store.MaxPostImages {
		app.conflictResponse(w, r, store.ErrTooManyImages)
		return
	}

	file, ok := app.readUpload(w, r, imageUpload)
	if !ok {
		return
	}

	key := file.key("post-images", post.ID)
	if err := app.images.Upload(ctx, key, file.contentType, file.data); err != nil {
		app.internalServerError(w, r, err)
		return
	}

	image, err := app.store.Posts.AddImage(ctx, post.ID, key)
	if err != nil {
		app.deleteImages([]string{key}) // it isn't on the post, so don't keep the file

		if errors.Is(err, store.ErrTooManyImages) {
			app.conflictResponse(w, r, err)
			return
		}
		app.notFoundOr500(w, r, err)
		return
	}

	if err := app.jsonResponse(w, http.StatusCreated, image); err != nil {
		app.internalServerError(w, r, err)
	}
}

// deletePostImageHandler godoc
//
//	@Summary		Remove an image from my post
//	@Description	Deletes the file too
//	@Tags			Posts
//	@Param			postID	path	int	true	"Post ID"
//	@Param			imageID	path	int	true	"Image ID"
//	@Success		204		"Deleted"
//	@Failure		400		{object}	error
//	@Failure		401		{object}	error
//	@Failure		403		{object}	error	"Not your post"
//	@Failure		404		{object}	error
//	@Failure		500		{object}	error
//	@Security		ApiKeyAuth
//	@Router			/posts/{postID}/images/{imageID} [delete]
func (app *application) deletePostImageHandler(w http.ResponseWriter, r *http.Request) {
	imageID, ok := app.readID(w, r, "imageID", "image")
	if !ok {
		return
	}

	key, err := app.store.Posts.DeleteImage(r.Context(), getPostFromCtx(r).ID, imageID)
	if err != nil {
		app.notFoundOr500(w, r, err)
		return
	}

	app.deleteImages([]string{key})
	w.WriteHeader(http.StatusNoContent)
}
