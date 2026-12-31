package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/olawuwo-abideen/go-project/socialmedia-app/internal/store"
)

const maxFileName = 100

// uploadRule says what one endpoint accepts.
type uploadRule struct {
	field    string            // the name of the file in the form
	maxMB    int64             // biggest size
	types    map[string]string // accepted types, and the file ending for each
	wrongMsg string            // shown when the type isn't accepted
}

var (
	imageUpload = uploadRule{
		field:    "image",
		maxMB:    5,
		types:    map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp"},
		wrongMsg: "image must be a JPEG, PNG or WebP",
	}

	attachmentUpload = uploadRule{
		field:    "file",
		maxMB:    10,
		types:    map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "application/pdf": ".pdf"},
		wrongMsg: "file must be a JPEG, PNG, WebP or PDF",
	}
)

type upload struct {
	data        []byte
	contentType string
	name        string // what the user called it
	ending      string
}

// key makes the file's name in S3. It is new every time, so nothing is ever
// overwritten and phones never show an old cached picture.
func (u *upload) key(folder string, id int64) string {
	return fmt.Sprintf("%s/%d/%s%s", folder, id, uuid.New().String(), u.ending)
}

// readUpload reads the file from the form and checks it. It sends the error itself if
// something is wrong.
func (app *application) readUpload(w http.ResponseWriter, r *http.Request, rule uploadRule) (*upload, bool) {
	if !app.imagesAreOn(w) {
		return nil, false
	}

	// Give slow connections more time than a normal request
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(50 * time.Second))
	_ = rc.SetWriteDeadline(time.Now().Add(time.Minute))

	u, err := parseUpload(w, r, rule)
	if err != nil {
		app.badRequestResponse(w, r, err)
		return nil, false
	}

	return u, true
}

func (app *application) imagesAreOn(w http.ResponseWriter) bool {
	if app.images == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "image storage is not set up")
		return false
	}

	return true
}

func parseUpload(w http.ResponseWriter, r *http.Request, rule uploadRule) (*upload, error) {
	maxBytes := rule.maxMB << 20
	tooBig := fmt.Errorf("%s must be %d MB or smaller", rule.field, rule.maxMB)

	// A little extra room for the form around the file
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+64<<10)

	file, header, err := r.FormFile(rule.field)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, tooBig
		}
		return nil, fmt.Errorf("send it as a form file called %s", rule.field)
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, tooBig
	}

	// Look at the contents, because a file name can be changed to anything
	contentType := http.DetectContentType(data)
	ending, ok := rule.types[contentType]
	if !ok {
		return nil, errors.New(rule.wrongMsg)
	}

	return &upload{data: data, contentType: contentType, name: cleanFileName(header.Filename, ending), ending: ending}, nil
}

// cleanFileName keeps the name the user knows, without folders or hidden characters.
// The ending always matches what the file really is.
func cleanFileName(name, ending string) string {
	name = path.Base(strings.ReplaceAll(strings.ToValidUTF8(name, ""), `\`, "/"))
	name = strings.TrimSuffix(name, path.Ext(name))
	name = strings.TrimSpace(strings.Map(func(c rune) rune {
		if !unicode.IsPrint(c) || c == '/' {
			return -1
		}
		return c
	}, name))

	if letters := []rune(name); len(letters) > maxFileName {
		name = string(letters[:maxFileName])
	}
	if name == "" || name == "." {
		name = "file"
	}

	return name + ending
}

// setUpFileLinks lets the store package turn file names into links.
func (app *application) setUpFileLinks() {
	store.FileURL = func(key string) string {
		return app.imageURL(context.Background(), key)
	}
}

// deleteImages runs in the background, because an account can have hundreds of files.
func (app *application) deleteImages(keys []string) {
	go func() {
		for _, key := range keys {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			app.deleteImage(ctx, key)
			cancel()
		}
	}()
}
