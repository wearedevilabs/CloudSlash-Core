// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package certificate manages the Ed25519 signing keypair used to attest
// CloudSlash-generated artifacts (remediation plans, reports). The keypair is
// persisted as PEM under ~/.cloudslash/keys/ and generated on first use.
package certificate

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
)

// Keypair is a loaded (or freshly generated) Ed25519 signing identity.
type Keypair struct {
	// Fingerprint is a short, stable hex digest of the public key used to
	// identify the signer in audit trails.
	Fingerprint string
}

// LoadOrGenerate returns the keypair persisted at privPath/pubPath, generating
// and writing a fresh Ed25519 keypair if either file is missing or invalid.
func LoadOrGenerate(privPath, pubPath string) (*Keypair, error) {
	if kp, err := load(privPath, pubPath); err == nil {
		return kp, nil
	}
	return generate(privPath, pubPath)
}

func load(privPath, pubPath string) (*Keypair, error) {
	privPEM, err := os.ReadFile(privPath)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(privPEM)
	if block == nil {
		return nil, errors.New("certificate: malformed private key PEM")
	}
	priv, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	ed, ok := priv.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("certificate: private key is not Ed25519")
	}
	return &Keypair{Fingerprint: fingerprint(ed.Public().(ed25519.PublicKey))}, nil
}

func generate(privPath, pubPath string) (*Keypair, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}

	privDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(privPath), 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(privPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER}), 0o600); err != nil {
		return nil, err
	}

	pubDER, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(pubPath, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}), 0o644); err != nil {
		return nil, err
	}

	return &Keypair{Fingerprint: fingerprint(pub)}, nil
}

func fingerprint(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:8])
}
