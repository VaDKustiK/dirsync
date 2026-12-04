package devices

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const protocol = "dirsync/1"

type identity struct {
	cert tls.Certificate
	id   string
}

func loadIdentity(dir string) (identity, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return identity{}, err
	}
	name := filepath.Join(dir, "device.key")
	seed, err := os.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		if err := createDeviceKey(dir, name); err != nil && !errors.Is(err, os.ErrExist) {
			return identity{}, err
		}
		seed, err = os.ReadFile(name)
	}
	if err != nil {
		return identity{}, err
	}
	if len(seed) != ed25519.SeedSize {
		return identity{}, errors.New("the stored DirSync device key is invalid")
	}

	key := ed25519.NewKeyFromSeed(seed)
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return identity{}, err
	}
	serial.Add(serial, big.NewInt(1))
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "DirSync device"},
		NotBefore:    now.Add(-time.Minute * 5),
		NotAfter:     now.AddDate(1, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		return identity{}, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return identity{}, err
	}
	return identity{cert: tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, id: fingerprint(leaf)}, nil
}

func createDeviceKey(dir, name string) error {
	seed := make([]byte, ed25519.SeedSize)
	rand.Read(seed)
	file, err := os.CreateTemp(dir, ".device-*.key")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(seed)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	// Publish only a complete key. Never replace an identity written by
	// another instance while this one was starting.
	return os.Link(file.Name(), name)
}

func fingerprint(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:])
}

func validID(id string) bool {
	decoded, err := hex.DecodeString(id)
	return err == nil && len(decoded) == sha256.Size && strings.ToLower(id) == id
}

func (i identity) tlsConfig(outgoing bool, expected string) *tls.Config {
	config := &tls.Config{
		Certificates:           []tls.Certificate{i.cert},
		MinVersion:             tls.VersionTLS13,
		NextProtos:             []string{protocol},
		SessionTicketsDisabled: true,
		VerifyConnection: func(state tls.ConnectionState) error {
			if state.NegotiatedProtocol != protocol || len(state.PeerCertificates) != 1 {
				return errors.New("the peer did not present a DirSync identity")
			}
			cert := state.PeerCertificates[0]
			now := time.Now()
			if _, ok := cert.PublicKey.(ed25519.PublicKey); !ok || !bytes.Equal(cert.RawIssuer, cert.RawSubject) ||
				now.Before(cert.NotBefore) || now.After(cert.NotAfter) ||
				cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature) != nil {
				return errors.New("the peer's DirSync identity is invalid")
			}
			id := fingerprint(cert)
			if id == i.id {
				return errors.New("cannot connect to this device's own identity")
			}
			if expected != "" && id != expected {
				return errors.New("the device identity changed")
			}
			return nil
		},
	}
	if outgoing {
		// VerifyConnection checks the app identity and any saved pin. New
		// identities also require mutual user approval of the TLS-bound code.
		config.InsecureSkipVerify = true
	} else {
		config.ClientAuth = tls.RequireAnyClientCert
	}
	return config
}

func pairingCode(state tls.ConnectionState) (string, error) {
	code, err := state.ExportKeyingMaterial("EXPORTER-DirSync-Pairing-v1", nil, 8)
	if err != nil {
		return "", err
	}
	text := strings.ToUpper(hex.EncodeToString(code))
	return strings.Join([]string{text[:4], text[4:8], text[8:12], text[12:]}, "-"), nil
}

func loadTrusted(dir string) (map[string]Peer, error) {
	devices := make(map[string]Peer)
	data, err := os.ReadFile(filepath.Join(dir, "trusted-devices.json"))
	if errors.Is(err, os.ErrNotExist) {
		return devices, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &devices); err != nil || devices == nil {
		return nil, errors.New("the stored trusted-devices list is invalid")
	}
	for id, device := range devices {
		if !validID(id) || device.ID != id {
			return nil, errors.New("the stored trusted-devices list is invalid")
		}
	}
	return devices, nil
}

func saveTrusted(dir string, devices map[string]Peer) error {
	file, err := os.CreateTemp(dir, ".trusted-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(devices)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, "trusted-devices.json"))
}
