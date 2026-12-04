package pairs

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"dirsync/src/localfs"
)

type Pair struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	PeerID      string    `json:"peerId"`
	PeerName    string    `json:"peerName"`
	Remote      string    `json:"remote"`
	LocalSource bool      `json:"localSource"`
	Revision    uint64    `json:"revision"`
	Compared    time.Time `json:"compared,omitempty"`
}

type savedPair struct {
	Pair
	Local          localfs.ApprovedFolder `json:"local"`
	RemoteRevision string                 `json:"remoteRevision,omitempty"`
}

type share struct {
	ID       string                 `json:"id"`
	PeerID   string                 `json:"peerId"`
	PeerName string                 `json:"peerName"`
	Name     string                 `json:"name"`
	Folder   localfs.ApprovedFolder `json:"folder"`
	Revision string                 `json:"revision"`
}

type settings struct {
	Pairs  map[string]savedPair `json:"pairs"`
	Shares map[string]share     `json:"shares"`
}

func readSettings(dir string) (settings, error) {
	data, err := os.ReadFile(filepath.Join(dir, "directory-pairs.json"))
	if errors.Is(err, os.ErrNotExist) {
		return settings{make(map[string]savedPair), make(map[string]share)}, nil
	}
	if err != nil {
		return settings{}, err
	}
	var config settings
	if err := json.Unmarshal(data, &config); err != nil || config.Pairs == nil || config.Shares == nil {
		return settings{}, errors.New("the saved directory pair settings are invalid")
	}
	return config, nil
}

func writeSettings(dir string, config settings) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".pairs-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := errors.Join(json.NewEncoder(file).Encode(config), file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, "directory-pairs.json"))
}
