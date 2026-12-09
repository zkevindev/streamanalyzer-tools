package desktop

import (
	"errors"
	"sync"

	"lds.li/keychain"
)

type systemModelCredentialStore struct{}

// Keep the legacy service and per-profile account names. The file-based login
// keychain works without CGO or a data-protection keychain entitlement. Use
// raw bytes, not an external command or a file-backed credential fallback.
var modelKeychain = sync.OnceValues(func() (*keychain.PasswordStore, error) {
	return keychain.NewPasswordStore(keychain.PasswordStoreOptions{
		Service: modelCredentialService,
		Backend: keychain.BackendFile,
	})
})

func (systemModelCredentialStore) Get(account string) (string, error) {
	store, err := modelKeychain()
	if err != nil {
		return "", err
	}
	value, err := store.Get(account)
	if errors.Is(err, keychain.ErrItemNotFound) {
		return "", errModelCredentialNotFound
	}
	return string(value), err
}

func (systemModelCredentialStore) Set(account, value string) error {
	store, err := modelKeychain()
	if err != nil {
		return err
	}
	return store.Set(account, []byte(value))
}

func (systemModelCredentialStore) Delete(account string) error {
	store, err := modelKeychain()
	if err != nil {
		return err
	}
	return store.Delete(account)
}
