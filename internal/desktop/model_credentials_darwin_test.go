package desktop

import (
	"crypto/rand"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

// Use a disposable Keychain in CI; skip by default so an ordinary go test
// does not add entries to a developer's login Keychain.
func TestDarwinModelCredentialStore(t *testing.T) {
	if os.Getenv("STREAMANALYZER_TEST_KEYCHAIN") != "1" {
		t.Skip("requires an unlocked, disposable macOS Keychain")
	}
	account := "test-model-credential:" + rand.Text()
	store := systemModelCredentialStore{}
	t.Cleanup(func() {
		if err := store.Delete(account); err != nil {
			t.Errorf("clean up disposable credential: %v", err)
		}
	})

	if _, err := store.Get(account); !errors.Is(err, errModelCredentialNotFound) {
		t.Fatalf("unwritten credential: %v", err)
	}
	// This second native client writes a legacy-style generic password
	// under exactly the same service and account namespace.
	if err := mygo.Secrets.Service(modelCredentialService).Set(account, []byte("old test profile")); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get(account); err != nil || got != "old test profile" {
		t.Fatalf("read an existing generic password: len=%d err=%v", len(got), err)
	}
	long := strings.Repeat("测试模型🔑", 300)
	if err := store.Set(account, long); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get(account); err != nil || got != long {
		t.Fatalf("long Unicode profile did not round-trip: len=%d err=%v", len(got), err)
	}
	if err := store.Delete(account); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(account); !errors.Is(err, errModelCredentialNotFound) {
		t.Fatalf("deleted credential: %v", err)
	}
}
