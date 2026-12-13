package datastore

import (
	"crypto/tls"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/util/cert"
)

func TestStartTLSLoadsMountedKeyPair(t *testing.T) {
	dir := t.TempDir()
	crt, key, err := cert.GenerateSelfSignedCertKey("localhost", nil, nil)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "tls.crt"), crt, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "tls.key"), key, 0600))

	// Stop after Echo loads the key pair, before it starts serving requests.
	ready := errors.New("ready to serve")
	sc := echo.StartConfig{
		Address:         "127.0.0.1:0",
		TLSConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		BeforeServeFunc: func(*http.Server) error { return ready },
	}
	require.ErrorIs(t, startTLS(t.Context(), sc, echo.New(), dir), ready)
	require.Len(t, sc.TLSConfig.Certificates, 1)
}
