package gate

import (
	"errors"
	"os"
	"path/filepath"
)

// ErrGateRevoked is returned when the center has permanently revoked this Gate device.
var ErrGateRevoked = errors.New("gate identity revoked")

func isRevokedMarkerPresent(markerPath string) bool {
	if markerPath == "" {
		return false
	}
	_, err := os.Stat(markerPath)
	// Fail closed if marker state cannot be verified.
	return err == nil || !os.IsNotExist(err)
}

func writeRevokedMarker(markerPath string) error {
	if markerPath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(markerPath), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(markerPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.WriteString("revoked\n")
	serr := f.Sync()
	cerr := f.Close()
	return errors.Join(werr, serr, cerr)
}
