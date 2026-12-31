package store

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
)

// FileURL makes a link to a file in S3. main.go sets it when the app starts.
var FileURL = func(key string) string { return "" }

// FileKey is the name of a file in S3, such as "profile-images/2/abc.jpg".
//
// The database holds the name, but apps need a link. So when a FileKey is sent as
// JSON it turns into a link by itself, and no handler has to remember to do it.
type FileKey string

func (k FileKey) MarshalJSON() ([]byte, error) {
	if k == "" {
		return json.Marshal("")
	}

	return json.Marshal(FileURL(string(k)))
}

// Attachment is a file sent in a chat.
type Attachment struct {
	URL  FileKey `json:"url"`
	Name string  `json:"name" example:"holiday.jpg"`
	Type string  `json:"type" example:"image/jpeg"`
	Size int64   `json:"size" example:"20480"` // bytes
}

// savedAttachment is how it looks in the database, with the key and not a link.
type savedAttachment struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

// Value and Scan let database/sql save and load an Attachment.
func (a Attachment) Value() (driver.Value, error) {
	data, err := json.Marshal(savedAttachment{Key: string(a.URL), Name: a.Name, Type: a.Type, Size: a.Size})
	return string(data), err
}

func (a *Attachment) Scan(src any) error {
	var saved savedAttachment
	if err := scanJSON(src, &saved); err != nil {
		return err
	}

	*a = Attachment{URL: FileKey(saved.Key), Name: saved.Name, Type: saved.Type, Size: saved.Size}
	return nil
}

func scanJSON(src, dest any) error {
	switch v := src.(type) {
	case []byte:
		return json.Unmarshal(v, dest)
	case string:
		return json.Unmarshal([]byte(v), dest)
	case nil:
		return errors.New("expected JSON but got NULL")
	default:
		return fmt.Errorf("expected JSON but got %T", src)
	}
}
