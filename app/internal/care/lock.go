package care

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/gofrs/flock"
)

// WithLock serialises engine actions across processes. The GUI, the `care` CLI,
// an autostart launch, and a double-clicked second app instance all drive the
// SAME docker compose project (name: care-clinic); running two mutating actions
// at once races migrations and `compose up`/`down`. Callers wrap a whole
// operation (e.g. setup+start) in one WithLock so the lock is taken once.
//
// The lock lives in the temp dir keyed to the compose project, NOT inside the
// kit — uninstall deletes the kit, and on Windows a held lock file there would
// block removal.
func (e *Engine) WithLock(fn func() error) error {
	fl := flock.New(filepath.Join(os.TempDir(), composeProject+".lock"))
	locked, err := fl.TryLock()
	if err != nil {
		return err
	}
	if !locked {
		return fmt.Errorf("another CARE operation is already running — wait for it to finish")
	}
	defer func() { _ = fl.Unlock() }()
	return fn()
}
