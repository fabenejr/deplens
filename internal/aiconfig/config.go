// Package aiconfig remembers which AI provider the user chose and keeps its
// key (ADR-0018). Everything lives in the user's own configuration, never in
// a repository: a project being analyzed must not be able to choose where
// data or keys are sent.
package aiconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/zalando/go-keyring"

	"github.com/fabenejr/deplens/internal/ai"
)

// Environment variables that override the saved choice.
const (
	EnvProvider = "DEPLENS_AI_PROVIDER"
	EnvModel    = "DEPLENS_AI_MODEL"
	EnvBaseURL  = "DEPLENS_AI_BASE_URL"
	// EnvDir moves the configuration folder.
	EnvDir = "DEPLENS_CONFIG_DIR"
)

// Where a key is kept.
const (
	InKeyring = "keychain"
	InFile    = "file"
)

const (
	service     = "deplens"
	configFile  = "config.json"
	secretsFile = "credentials.json"
)

// Saved is what deplens remembers about one provider.
type Saved struct {
	Model   string `json:"model,omitempty"`
	BaseURL string `json:"baseUrl,omitempty"`
	// KeyStore says where the key is: InKeyring, InFile or nowhere.
	KeyStore string `json:"keyStore,omitempty"`
}

// Config is the content of config.json.
type Config struct {
	Provider  string           `json:"provider,omitempty"`
	Providers map[string]Saved `json:"providers,omitempty"`
	// ChatGPT identifies this installation to OpenAI. Neither value is a
	// secret; both are kept after signing out, to be reused.
	ChatGPT *ChatGPTIdentity `json:"chatgpt,omitempty"`
}

// Store reads and writes the configuration.
type Store struct {
	Dir string
	Env func(string) string
}

// Default is the user's own configuration folder.
func Default() (*Store, error) {
	dir := os.Getenv(EnvDir)
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return nil, fmt.Errorf("finding the configuration folder: %w", err)
		}
		dir = filepath.Join(base, "deplens")
	}
	return &Store{Dir: dir, Env: os.Getenv}, nil
}

// Load reads config.json; a missing file is an empty configuration.
func (s *Store) Load() (Config, error) {
	c := Config{Providers: map[string]Saved{}}
	err := s.read(configFile, &c)
	if c.Providers == nil {
		c.Providers = map[string]Saved{}
	}
	return c, err
}

func (s *Store) save(c Config) error { return s.write(configFile, c) }

func (s *Store) read(name string, v any) error {
	b, err := os.ReadFile(filepath.Join(s.Dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s is not valid: %w", filepath.Join(s.Dir, name), err)
	}
	return nil
}

// write replaces a file atomically, readable only by the user.
func (s *Store) write(name string, v any) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Dir, name+".*") // created with mode 0600
	if err != nil {
		return err
	}
	_, err = tmp.Write(append(b, '\n'))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(s.Dir, name))
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// Login saves a provider's settings and key and makes it the default. It
// returns where the key went ("" when there is none). The operating system's
// keychain is used when there is one, otherwise a private file.
func (s *Store) Login(set ai.Settings) (string, error) {
	spec, err := ai.Lookup(set.Provider)
	if err != nil {
		return "", err
	}
	c, err := s.Load()
	if err != nil {
		return "", err
	}
	if err := s.deleteKey(spec.ID, c.Providers[spec.ID].KeyStore); err != nil {
		return "", err
	}
	saved := Saved{Model: set.Model}
	if spec.CustomURL {
		saved.BaseURL = set.BaseURL
	}
	if set.Key != "" {
		if saved.KeyStore, err = s.storeKey(spec.ID, set.Key); err != nil {
			return "", err
		}
	}
	c.Providers[spec.ID] = saved
	c.Provider = spec.ID
	return saved.KeyStore, s.save(c)
}

// storeKey puts a secret in the keychain, or in a private file when there is
// no keychain (or the secret does not fit in it).
func (s *Store) storeKey(id, key string) (string, error) {
	if keyring.Set(service, id, key) == nil {
		return InKeyring, nil
	}
	secrets := map[string]string{}
	if err := s.read(secretsFile, &secrets); err != nil {
		return "", err
	}
	secrets[id] = key
	return InFile, s.write(secretsFile, secrets)
}

// Use makes a provider the default and optionally changes its model.
func (s *Store) Use(id, model string) error {
	if _, err := ai.Lookup(id); err != nil {
		return err
	}
	c, err := s.Load()
	if err != nil {
		return err
	}
	if model != "" {
		saved := c.Providers[id]
		saved.Model = model
		c.Providers[id] = saved
	}
	c.Provider = id
	return s.save(c)
}

// Logout forgets a provider and deletes its saved key.
func (s *Store) Logout(id string) error {
	if _, err := ai.Lookup(id); err != nil {
		return err
	}
	c, err := s.Load()
	if err != nil {
		return err
	}
	if err := s.deleteKey(id, c.Providers[id].KeyStore); err != nil {
		return err
	}
	delete(c.Providers, id)
	if c.Provider == id {
		c.Provider = ""
	}
	return s.save(c)
}

func (s *Store) deleteKey(id, where string) error {
	switch where {
	case InKeyring:
		if err := keyring.Delete(service, id); err != nil && !errors.Is(err, keyring.ErrNotFound) {
			return fmt.Errorf("deleting the key from the keychain: %w", err)
		}
	case InFile:
		secrets := map[string]string{}
		if err := s.read(secretsFile, &secrets); err != nil {
			return err
		}
		delete(secrets, id)
		return s.write(secretsFile, secrets)
	}
	return nil
}

func (s *Store) savedKey(id, where string) (string, error) {
	switch where {
	case InKeyring:
		key, err := keyring.Get(service, id)
		if errors.Is(err, keyring.ErrNotFound) {
			return "", nil
		}
		if err != nil {
			return "", fmt.Errorf("reading the key from the keychain: %w", err)
		}
		return key, nil
	case InFile:
		secrets := map[string]string{}
		if err := s.read(secretsFile, &secrets); err != nil {
			return "", err
		}
		return secrets[id], nil
	}
	return "", nil
}

// Choice is the provider that would be used, and why.
type Choice struct {
	Settings ai.Settings
	// KeyFrom is the environment variable or store holding the key; empty
	// when there is none.
	KeyFrom string
}

// Resolve picks the provider: the given id, DEPLENS_AI_PROVIDER, the saved
// default, or the first one with a key in the environment. Environment
// variables win over what was saved.
func (s *Store) Resolve(id, model string) (Choice, error) {
	env := func(k string) string { return strings.TrimSpace(s.Env(k)) }
	c, err := s.Load()
	if err != nil {
		return Choice{}, err
	}
	for _, v := range []string{env(EnvProvider), c.Provider} {
		if id == "" {
			id = v
		}
	}
	if id == "" {
		for _, spec := range ai.Specs() {
			// DEPLENS_AI_API_KEY alone does not say which server to use.
			if spec.ID != ai.CompatibleID && s.envKey(spec) != "" {
				id = spec.ID
				break
			}
		}
	}
	if id == "" {
		return Choice{}, ai.ErrNoKey
	}
	spec, err := ai.Lookup(id)
	if err != nil {
		return Choice{}, err
	}
	saved := c.Providers[id]
	ch := Choice{Settings: ai.Settings{Provider: id, Model: model}}
	for _, v := range []string{env(EnvModel), saved.Model} {
		if ch.Settings.Model == "" {
			ch.Settings.Model = v
		}
	}
	if spec.CustomURL {
		ch.Settings.BaseURL = saved.BaseURL
		if v := env(EnvBaseURL); v != "" {
			ch.Settings.BaseURL = v
		}
	}
	if id == ai.ChatGPTID {
		if saved.KeyStore != "" {
			ch.Settings.Tokens, ch.KeyFrom = s.chatGPTTokens(NewChatGPT(nil)), saved.KeyStore
		}
		return ch, nil
	}
	if name := s.envKey(spec); name != "" {
		ch.Settings.Key, ch.KeyFrom = env(name), name
		return ch, nil
	}
	// A saved key belongs to the server it was saved for.
	if spec.CustomURL && ch.Settings.BaseURL != saved.BaseURL {
		return ch, nil
	}
	ch.Settings.Key, err = s.savedKey(id, saved.KeyStore)
	if ch.Settings.Key != "" {
		ch.KeyFrom = saved.KeyStore
	}
	return ch, err
}

// envKey returns the name of the variable that holds spec's key.
func (s *Store) envKey(spec ai.Spec) string {
	for _, name := range spec.EnvKeys {
		if strings.TrimSpace(s.Env(name)) != "" {
			return name
		}
	}
	return ""
}

// Provider resolves and builds the provider.
func (s *Store) Provider(id, model string) (ai.Provider, error) {
	ch, err := s.Resolve(id, model)
	if err != nil {
		return nil, err
	}
	return ai.New(ch.Settings)
}
