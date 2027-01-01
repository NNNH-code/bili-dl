// Package updatesign defines the signed update manifest format shared by the
// release signer and the client verifier. The client trusts only manifests
// signed by the embedded project public key, never the transport (GitHub or a
// third-party mirror) that delivered them.
package updatesign

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

const (
	ManifestName = "update-manifest.json"
	SigName      = "update-manifest.sig"
	Schema       = 1
	MaxManifest  = 2 << 20 // 2 MiB
	MaxSig       = 4 << 10 // 4 KiB
)

type Asset struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type Manifest struct {
	Schema       int     `json:"schema"`
	Version      string  `json:"version"`
	TagName      string  `json:"tag_name"`
	ReleaseName  string  `json:"release_name,omitempty"`
	Prerelease   bool    `json:"prerelease,omitempty"`
	ForceUpdate  bool    `json:"force_update,omitempty"`
	ManualUpdate bool    `json:"manual_update,omitempty"`
	HTMLURL      string  `json:"html_url,omitempty"`
	Notes        string  `json:"notes,omitempty"`
	PublishedAt  string  `json:"published_at,omitempty"`
	Assets       []Asset `json:"assets"`
}

func DecodeSeed(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "UPDATE_SIGNING_KEY=")
	s = strings.TrimSpace(s)
	seed, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("private key must be a base64 Ed25519 seed (32 bytes)")
	}
	return seed, nil
}

func Sign(seed, manifest []byte) (string, error) {
	if len(seed) != ed25519.SeedSize {
		return "", errors.New("invalid Ed25519 seed length")
	}
	priv := ed25519.NewKeyFromSeed(seed)
	sig := ed25519.Sign(priv, manifest)
	return base64.StdEncoding.EncodeToString(sig) + "\n", nil
}

func Verify(pub []byte, manifest []byte, sigText string) error {
	if len(pub) != ed25519.PublicKeySize {
		return errors.New("invalid public key")
	}
	s := strings.TrimSpace(sigText)
	if s == "" {
		return errors.New("missing manifest signature")
	}
	sig, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return fmt.Errorf("malformed manifest signature: %w", err)
	}
	if len(sig) != ed25519.SignatureSize {
		return errors.New("invalid manifest signature length")
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), manifest, sig) {
		return errors.New("manifest signature does not match the project public key")
	}
	return nil
}
