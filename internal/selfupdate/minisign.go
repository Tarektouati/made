package selfupdate

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/blake2b"
)

// This file verifies minisign signatures (https://jedisct1.github.io/minisign/).
// Only the prehashed algorithm ("ED": Ed25519 over the BLAKE2b-512 of the file),
// which minisign has written by default since 0.10, is accepted.

// maxSignatureBytes bounds the download of a .minisig file, which is about 300 bytes.
const maxSignatureBytes = 4 << 10

const (
	untrustedPrefix = "untrusted comment: "
	trustedPrefix   = "trusted comment: "
)

// PublicKey is a minisign public key.
type PublicKey struct {
	id  [8]byte
	key ed25519.PublicKey
}

// ID returns the key ID as minisign prints it: 16 uppercase hex digits.
func (k PublicKey) ID() string { return keyID(k.id) }

func keyID(id [8]byte) string {
	return fmt.Sprintf("%016X", binary.LittleEndian.Uint64(id[:]))
}

// ParsePublicKey parses the base64 line of a minisign public key (the second line of
// a minisign.pub file, as given to minisign -P).
func ParsePublicKey(s string) (PublicKey, error) {
	b, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(s))
	if err != nil {
		return PublicKey{}, fmt.Errorf("invalid minisign public key: %w", err)
	}
	if len(b) != 2+8+ed25519.PublicKeySize || string(b[:2]) != "Ed" {
		return PublicKey{}, errors.New("invalid minisign public key")
	}
	var k PublicKey
	copy(k.id[:], b[2:10])
	k.key = ed25519.PublicKey(b[10:])
	return k, nil
}

// signature is a parsed .minisig file.
type signature struct {
	alg     string
	id      [8]byte
	sig     []byte
	trusted string
	global  []byte
}

// parseSignature parses a .minisig file: an untrusted comment line, the base64
// signature, a trusted comment line and the base64 global signature, with LF or CRLF
// line ends and nothing after but an empty line.
func parseSignature(b []byte) (signature, error) {
	var s signature
	if len(b) > maxSignatureBytes {
		return s, errors.New("signature file too large")
	}
	lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	if len(lines) == 5 && lines[4] == "" {
		lines = lines[:4]
	}
	if len(lines) != 4 {
		return s, errors.New("malformed signature file: want 4 lines")
	}
	if !strings.HasPrefix(lines[0], untrustedPrefix) {
		return s, errors.New("malformed signature file: no untrusted comment")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(lines[1])
	if err != nil || len(raw) != 2+8+ed25519.SignatureSize {
		return s, errors.New("malformed signature file: bad signature line")
	}
	s.alg = string(raw[:2])
	copy(s.id[:], raw[2:10])
	s.sig = raw[10:]
	trusted, ok := strings.CutPrefix(lines[2], trustedPrefix)
	if !ok {
		return s, errors.New("malformed signature file: no trusted comment")
	}
	s.trusted = trusted
	s.global, err = base64.StdEncoding.Strict().DecodeString(lines[3])
	if err != nil || len(s.global) != ed25519.SignatureSize {
		return s, errors.New("malformed signature file: bad global signature")
	}
	return s, nil
}

// verifySignature checks that sigFile is a minisign signature of msg by one of keys,
// with the trusted comment wantComment. The trusted comment is covered by the global
// signature, so checking it binds the signature to what the signer wrote there.
func verifySignature(msg, sigFile []byte, keys []PublicKey, wantComment string) error {
	s, err := parseSignature(sigFile)
	if err != nil {
		return err
	}
	if s.alg != "ED" {
		return fmt.Errorf("unsupported signature algorithm %q (want the prehashed ED)", s.alg)
	}
	var key *PublicKey
	for i := range keys {
		if keys[i].id == s.id {
			key = &keys[i]
			break
		}
	}
	if key == nil {
		return fmt.Errorf("signed with unknown key %s", keyID(s.id))
	}
	h := blake2b.Sum512(msg)
	if !ed25519.Verify(key.key, h[:], s.sig) {
		return errors.New("signature does not match")
	}
	if !ed25519.Verify(key.key, bytes.Join([][]byte{s.sig, []byte(s.trusted)}, nil), s.global) {
		return errors.New("trusted comment signature does not match")
	}
	if s.trusted != wantComment {
		return fmt.Errorf("trusted comment is %q, want %q", s.trusted, wantComment)
	}
	return nil
}
