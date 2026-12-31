package gcs_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/padok-team/burrito/internal/burrito/config"
	storageErrors "github.com/padok-team/burrito/internal/datastore/storage/error"
	"github.com/padok-team/burrito/internal/datastore/storage/gcs"
	"google.golang.org/api/googleapi"
)

// newBackend returns a GCS backend whose requests are answered with the given status and body.
func newBackend(t *testing.T, status int, body string) *gcs.GCS {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	t.Setenv("STORAGE_EMULATOR_HOST", server.URL)
	return gcs.New(config.GCSConfig{Bucket: "test-bucket"})
}

func TestSetReturnsUploadError(t *testing.T) {
	backend := newBackend(t, http.StatusForbidden, `{"error": {"code": 403, "message": "storage.objects.create denied"}}`)

	err := backend.Set("/layers/ns/layer/run/0/plan.bin", []byte("plan"), 0)
	if err == nil {
		t.Fatal("expected an error when GCS rejects the upload, got nil")
	}
	if storageErrors.NotFound(err) {
		t.Errorf("a rejected upload must not be reported as not found: %v", err)
	}
	var storageErr *storageErrors.StorageError
	if !errors.As(err, &storageErr) {
		t.Fatalf("expected a StorageError, got %T: %v", err, err)
	}
	var apiErr *googleapi.Error
	if !errors.As(errors.Unwrap(storageErr.Err), &apiErr) || apiErr.Code != http.StatusForbidden {
		t.Errorf("expected the GCS 403 to be wrapped, got: %v", err)
	}
}

func TestSetSucceeds(t *testing.T) {
	backend := newBackend(t, http.StatusOK, `{"bucket": "test-bucket", "name": "layers/ns/layer/run/0/plan.bin"}`)

	if err := backend.Set("/layers/ns/layer/run/0/plan.bin", []byte("plan"), 0); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}
