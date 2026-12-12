package secret

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
)

const (
	// MaxChanges matches the kms batch limit, so one save is one wrap request.
	MaxChanges = 1000
	// MaxBodyBytes fits one 64 KB value or many small ones.
	MaxBodyBytes = 1 << 20
	// MaxValueBytes is the plaintext limit of one value.
	MaxValueBytes = 64 << 10
	maxFolderPath = 512
)

// The database checks the same formats.
var (
	folderPattern = regexp.MustCompile(`^[a-z0-9_-]{1,64}(/[a-z0-9_-]{1,64})*$`)
	keyPattern    = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,63}$`)
)

// Change is one staged row. A change deletes the key, renames it to NewKey, sets its Value, or renames and sets.
type Change struct {
	Key    string  `json:"key"`
	NewKey string  `json:"newKey"`
	Value  *string `json:"value"`
	Delete bool    `json:"delete"`
}

type SaveRequest struct {
	Folder  string   `json:"folder"`
	Changes []Change `json:"changes"`
}

// requestError is a 400 or 413 response for a request the client must fix.
type requestError struct {
	status        int
	code, message string
}

func (e requestError) Error() string { return e.code }

func invalid(message string) requestError {
	return requestError{http.StatusBadRequest, "INVALID_REQUEST", message}
}

// readSaveRequest decodes and validates the body. It does not read the database.
func readSaveRequest(r *http.Request, w http.ResponseWriter) (SaveRequest, error) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return SaveRequest{}, requestError{http.StatusRequestEntityTooLarge, "INVALID_REQUEST", "Send at most 1 MiB."}
	}
	if err != nil {
		return SaveRequest{}, invalid("Check your request body and try again.")
	}
	var request SaveRequest
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		return SaveRequest{}, invalid("Check your request body and try again.")
	}
	return request, request.validate()
}

func (request SaveRequest) validate() error {
	if !folderPattern.MatchString(request.Folder) || len(request.Folder) > maxFolderPath {
		return requestError{http.StatusBadRequest, "INVALID_FOLDER_PATH", "Use folder names of 1 to 64 characters: a-z, 0-9, _ and -. The whole path can have at most 512 characters."}
	}
	if len(request.Changes) == 0 || len(request.Changes) > MaxChanges {
		return invalid("Send 1 to 1000 changes.")
	}
	keys := map[string]bool{}
	newKeys := map[string]bool{}
	for _, change := range request.Changes {
		if !keyPattern.MatchString(change.Key) || change.NewKey != "" && !keyPattern.MatchString(change.NewKey) {
			return requestError{http.StatusBadRequest, "INVALID_SECRET_KEY", "Use keys of 1 to 64 characters: A-Z, 0-9 and _, not starting with a digit."}
		}
		if change.Value != nil && len(*change.Value) > MaxValueBytes {
			return requestError{http.StatusBadRequest, "SECRET_VALUE_TOO_LARGE", "Each value can have at most 64 KB."}
		}
		switch {
		case change.Delete && (change.NewKey != "" || change.Value != nil):
			return invalid("A deleted key cannot have a new key or a value.")
		case !change.Delete && change.NewKey == "" && change.Value == nil:
			return invalid("Each change needs delete, newKey, or value.")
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
	// A rename may take the name of a key that this request deletes, because deletes run first.
	// Chains and swaps (A→B with B→C, or A↔B) are not supported.
	for _, change := range request.Changes {
		if newKeys[change.Key] && !change.Delete {
			return invalid("Rename keys in separate saves when one rename uses another key's name.")
		}
	}
	return nil
}
