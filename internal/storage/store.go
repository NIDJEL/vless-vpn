package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/NIDJEL/vless-vpn/internal/model"
)

const dataVersion = 1

type persistedData struct {
	Version       int                  `json:"version"`
	Profiles      []model.Profile      `json:"profiles"`
	Subscriptions []model.Subscription `json:"subscriptions"`
	Settings      model.Settings       `json:"settings"`
}

type Store struct {
	mu        sync.RWMutex
	dir       string
	path      string
	data      persistedData
	protector Protector
}

type Protector interface {
	Protect([]byte) ([]byte, error)
	Unprotect([]byte) ([]byte, error)
}

func New(dir string, protector Protector) (*Store, error) {
	if dir == "" {
		return nil, errors.New("data directory is required")
	}
	if protector == nil {
		return nil, errors.New("data protector is required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	store := &Store{
		dir: dir, path: filepath.Join(dir, "vault.dat"), protector: protector,
		data: persistedData{Version: dataVersion, Settings: model.DefaultSettings()},
	}
	if err := store.load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("load store: %w", err)
	}
	return store, nil
}

func (s *Store) Directory() string { return s.dir }

func (s *Store) ListProfiles() []model.ProfileSummary {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]model.ProfileSummary, len(s.data.Profiles))
	for i := range s.data.Profiles {
		result[i] = s.data.Profiles[i].Summary()
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}

func (s *Store) Profiles() []model.Profile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]model.Profile(nil), s.data.Profiles...)
}

func (s *Store) Profile(id string) (model.Profile, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, profile := range s.data.Profiles {
		if profile.ID == id {
			return profile, true
		}
	}
	return model.Profile{}, false
}

func (s *Store) SaveProfile(profile model.Profile) (model.Profile, error) {
	profile.Normalize()
	if err := profile.Validate(); err != nil {
		return model.Profile{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Profiles {
		if s.data.Profiles[i].ID == profile.ID {
			if s.data.Profiles[i].Name != profile.Name {
				profile.NameOverridden = true
			}
			profile.CreatedAt = s.data.Profiles[i].CreatedAt
			s.data.Profiles[i] = profile
			return profile, s.saveLocked()
		}
	}
	s.data.Profiles = append(s.data.Profiles, profile)
	return profile, s.saveLocked()
}

func (s *Store) DeleteProfile(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Profiles {
		if s.data.Profiles[i].ID == id {
			s.data.Profiles = append(s.data.Profiles[:i], s.data.Profiles[i+1:]...)
			if s.data.Settings.LastProfileID == id {
				s.data.Settings.LastProfileID = ""
			}
			return s.saveLocked()
		}
	}
	return os.ErrNotExist
}

func (s *Store) MergeSubscription(sourceID string, incoming []model.Profile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous := append([]model.Profile(nil), s.data.Profiles...)
	existingByID := make(map[string]model.Profile)
	kept := make([]model.Profile, 0, len(s.data.Profiles)+len(incoming))
	for _, profile := range s.data.Profiles {
		if profile.SourceID == sourceID {
			existingByID[profile.ID] = profile
			continue
		}
		kept = append(kept, profile)
	}
	for _, profile := range incoming {
		if old, exists := existingByID[profile.ID]; exists {
			profile.CreatedAt = old.CreatedAt
			if old.NameOverridden {
				profile.Name = old.Name
				profile.NameOverridden = true
			}
		}
		kept = append(kept, profile)
	}
	s.data.Profiles = kept
	if err := s.saveLocked(); err != nil {
		s.data.Profiles = previous
		return err
	}
	return nil
}

func (s *Store) ListSubscriptions() []model.Subscription {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := append([]model.Subscription(nil), s.data.Subscriptions...)
	for i := range result {
		result[i].URL = redactURL(result[i].URL)
	}
	return result
}

func (s *Store) Subscriptions() []model.Subscription {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]model.Subscription(nil), s.data.Subscriptions...)
}

func (s *Store) Subscription(id string) (model.Subscription, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, item := range s.data.Subscriptions {
		if item.ID == id {
			return item, true
		}
	}
	return model.Subscription{}, false
}

func (s *Store) SaveSubscription(item model.Subscription) (model.Subscription, error) {
	item.Normalize()
	if err := item.Validate(); err != nil {
		return model.Subscription{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Subscriptions {
		if s.data.Subscriptions[i].ID == item.ID {
			item.CreatedAt = s.data.Subscriptions[i].CreatedAt
			s.data.Subscriptions[i] = item
			return item, s.saveLocked()
		}
	}
	s.data.Subscriptions = append(s.data.Subscriptions, item)
	return item, s.saveLocked()
}

func (s *Store) UpdateSubscriptionResult(id string, at time.Time, message string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Subscriptions {
		if s.data.Subscriptions[i].ID == id {
			s.data.Subscriptions[i].LastRefresh = at.UTC()
			s.data.Subscriptions[i].LastError = message
			return s.saveLocked()
		}
	}
	return os.ErrNotExist
}

func (s *Store) DeleteSubscription(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Subscriptions {
		if s.data.Subscriptions[i].ID == id {
			s.data.Subscriptions = append(s.data.Subscriptions[:i], s.data.Subscriptions[i+1:]...)
			filtered := s.data.Profiles[:0]
			for _, profile := range s.data.Profiles {
				if profile.SourceID != id {
					filtered = append(filtered, profile)
				}
			}
			s.data.Profiles = filtered
			return s.saveLocked()
		}
	}
	return os.ErrNotExist
}

func (s *Store) Settings() model.Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data.Settings
}

func (s *Store) SaveSettings(settings model.Settings) error {
	settings.Normalize()
	if err := settings.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Settings = settings
	return s.saveLocked()
}

func (s *Store) load() error {
	ciphertext, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	plaintext, err := s.protector.Unprotect(ciphertext)
	if err != nil {
		return err
	}
	// Decode over defaults so settings added in newer versions keep their
	// intended value when an older vault does not contain the JSON field.
	data := persistedData{Settings: model.DefaultSettings()}
	if err := json.Unmarshal(plaintext, &data); err != nil {
		return err
	}
	if data.Version != dataVersion {
		return fmt.Errorf("unsupported data version %d", data.Version)
	}
	for i := range data.Profiles {
		data.Profiles[i].Normalize()
	}
	data.Settings.Normalize()
	s.data = data
	return nil
}

func (s *Store) saveLocked() error {
	plain, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	ciphertext, err := s.protector.Protect(plain)
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(s.dir, ".vault-*.tmp")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return err
	}
	if _, err := temp.Write(ciphertext); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return replaceFile(tempName, s.path)
}

func redactURL(value string) string {
	parsed, err := url.Parse(value)
	if err == nil && parsed.Scheme != "" && parsed.Host != "" {
		return parsed.Scheme + "://" + parsed.Host + "/…"
	}
	return "[redacted]"
}
