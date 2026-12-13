package datastore

import (
	"context"
	"crypto/tls"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/util/cert"
)

func TestStartTLS_MountedKeyPair(t *testing.T) {
	dir := t.TempDir()
	crt, key, err := cert.GenerateSelfSignedCertKey("localhost", nil, nil)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "tls.crt"), crt, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "tls.key"), key, 0600))

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sc := echo.StartConfig{
		Address:          "127.0.0.1:0",
		TLSConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
		ListenerAddrFunc: func(net.Addr) { cancel() },
	}

	err = startTLS(ctx, sc, echo.New(), dir)
	assert.NoError(t, err)
	assert.Len(t, sc.TLSConfig.Certificates, 1)
}
