package secret

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"time"
	"unicode/utf8"
)

const (
	MaxChanges    = 1000
	MaxBodyBytes  = 1 << 20
	MaxValueBytes = 64 << 10
	maxFolderPath = 512
	maxNoteLength = 60
)

var (
	folderPattern = regexp.MustCompile(`^[a-z0-9_-]{1,64}(/[a-z0-9_-]{1,64})*$`)
	keyPattern    = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,63}$`)
)

type Change struct {
	Key       string  `json:"key"`
	NewKey    string  `json:"newKey"`
	Value     *string `json:"value"`
	Note      *string `json:"note"`
	ExpiresOn *string `json:"expiresOn"`
	Delete    bool    `json:"delete"`
}

func validDate(value string) bool {
	date, err := time.Parse(time.DateOnly, value)
	return err == nil && date.Year() > 0
}

type SaveRequest struct {
	Folder  string   `json:"folder"`
	Changes []Change `json:"changes"`
}

type requestError struct {
	status        int
	code, message string
}

func (e requestError) Error() string { return e.code }

func invalid(message string) requestError {
	return requestError{http.StatusBadRequest, "INVALID_REQUEST", message}
}

var (
	errInvalidFolderPath = requestError{http.StatusBadRequest, "INVALID_FOLDER_PATH", "Use folder names of 1 to 64 characters: a-z, 0-9, _ and -. The whole path can have at most 512 characters."}
	errInvalidSecretKey  = requestError{http.StatusBadRequest, "INVALID_SECRET_KEY", "Use keys of 1 to 64 characters: A-Z, 0-9 and _, not starting with a digit."}
)

func validFolder(path string) bool {
	return folderPattern.MatchString(path) && len(path) <= maxFolderPath
}

func readSaveRequest(r *http.Request, w http.ResponseWriter) (SaveRequest, error) {
	var request SaveRequest
	if err := decodeBody(r, w, &request); err != nil {
		return SaveRequest{}, err
	}
	return request, request.validate()
}

func decodeBody(r *http.Request, w http.ResponseWriter, target any) error {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return requestError{http.StatusRequestEntityTooLarge, "INVALID_REQUEST", "Send at most 1 MiB."}
	}
	if err != nil {
		return invalid("Check your request body and try again.")
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if decoder.Decode(target) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		return invalid("Check your request body and try again.")
	}
	return nil
}

func (request SaveRequest) validate() error {
	if !validFolder(request.Folder) {
		return errInvalidFolderPath
	}
	if len(request.Changes) == 0 || len(request.Changes) > MaxChanges {
		return invalid("Send 1 to 1000 changes.")
	}
	keys := map[string]bool{}
	newKeys := map[string]bool{}
	for _, change := range request.Changes {
		if !keyPattern.MatchString(change.Key) || change.NewKey != "" && !keyPattern.MatchString(change.NewKey) {
			return errInvalidSecretKey
		}
		if change.Value != nil && len(*change.Value) > MaxValueBytes {
			return requestError{http.StatusBadRequest, "SECRET_VALUE_TOO_LARGE", "Each value can have at most 64 KB."}
		}
		if change.Note != nil && utf8.RuneCountInString(*change.Note) > maxNoteLength {
			return invalid("A note can have at most 60 characters.")
		}
		if change.ExpiresOn != nil && *change.ExpiresOn != "" && !validDate(*change.ExpiresOn) {
			return invalid("Use an expiry date such as 2027-01-31.")
		}
		edits := change.NewKey != "" || change.Value != nil || change.Note != nil || change.ExpiresOn != nil
		switch {
		case change.Delete && edits:
			return invalid("A deleted key cannot have other changes.")
		case !change.Delete && !edits:
			return invalid("Each change needs delete, newKey, value, note, or expiresOn.")
		case change.NewKey == change.Key:
			return invalid("A new key must differ from the key.")
		case keys[change.Key]:
			return invalid("Each key can appear in only one change.")
		case change.NewKey != "" && newKeys[change.NewKey]:
			return invalid("Two changes cannot rename to the same key.")
		}
		keys[change.Key] = true
		if change.NewKey != "" {
			newKeys[change.NewKey] = true
		}
	}
	for _, change := range request.Changes {
		if newKeys[change.Key] && !change.Delete {
			return invalid("Rename keys in separate saves when one rename uses another key's name.")
		}
	}
	return nil
}
