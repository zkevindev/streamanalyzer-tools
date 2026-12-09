package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"
)

type updateRelaunch struct {
	Directory string    `json:"directory"`
	From      string    `json:"from"`
	To        string    `json:"to"`
	Expires   time.Time `json:"expires"`
}

func relaunchFile(executable string) (string, error) {
	base, err := dataDirectory("")
	if err != nil {
		return "", err
	}
	key := sha256.Sum256([]byte(filepath.Clean(executable)))
	return filepath.Join(base, ".update-relaunch-"+hex.EncodeToString(key[:12])+".json"), nil
}

// Consume the legacy relaunch marker on the first upgrade from an older desktop
// build. MyGo passes the custom data-directory argument directly on later upgrades.
func resumeUpdateDirectory(path, version string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	var record updateRelaunch
	decoder := json.NewDecoder(io.LimitReader(file, 32<<10))
	decodeErr := decoder.Decode(&record)
	_ = file.Close() // Windows requires the handle to be closed before removal.
	if decodeErr != nil || !record.Expires.After(time.Now()) || !filepath.IsAbs(record.Directory) {
		_ = os.Remove(path)
		return ""
	}
	if version != record.From && version != record.To {
		return ""
	}
	if os.Remove(path) != nil {
		return ""
	}
	return record.Directory
}
