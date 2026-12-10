package selfupdate

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"strings"
	"testing"

	"golang.org/x/crypto/blake2b"
)

// testSigner signs like minisign -S with a key derived from a fixed seed.
type testSigner struct {
	priv ed25519.PrivateKey
	id   [8]byte
}

func newTestSigner(seed byte) testSigner {
	s := testSigner{priv: ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))}
	for i := range s.id {
		s.id[i] = seed + byte(i)
	}
	return s
}

// publicKey returns the base64 line of the signer's minisign.pub.
func (s testSigner) publicKey() string {
	b := append([]byte("Ed"), s.id[:]...)
	return base64.StdEncoding.EncodeToString(append(b, s.priv.Public().(ed25519.PublicKey)...))
}

func (s testSigner) key(t *testing.T) PublicKey {
	t.Helper()
	k, err := ParsePublicKey(s.publicKey())
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// sign returns the .minisig file for msg with trusted comment.
func (s testSigner) sign(msg []byte, comment string) []byte {
	return s.signAlg("ED", msg, comment)
}

func (s testSigner) signAlg(alg string, msg []byte, comment string) []byte {
	signed := msg
	if alg == "ED" {
		h := blake2b.Sum512(msg)
		signed = h[:]
	}
	sig := ed25519.Sign(s.priv, signed)
	global := ed25519.Sign(s.priv, append(append([]byte{}, sig...), comment...))
	line := append(append([]byte(alg), s.id[:]...), sig...)
	return []byte("untrusted comment: signature from minisign secret key\n" +
		base64.StdEncoding.EncodeToString(line) + "\n" +
		"trusted comment: " + comment + "\n" +
		base64.StdEncoding.EncodeToString(global) + "\n")
}

// testKey signs the fake releases of the tests in this package.
var testKey = newTestSigner(7)

// TestMain trusts testKey instead of the release key, and treats every release
// as signed, so the update tests go through the signature check.
func TestMain(m *testing.M) {
	trustedKeys = []PublicKey{mustParse(testKey.publicKey())}
	lastUnsigned = "v0.0.0"
	os.Exit(m.Run())
}

func mustParse(s string) PublicKey {
	k, err := ParsePublicKey(s)
	if err != nil {
		panic(err)
	}
	return k
}

func TestVerifySignature(t *testing.T) {
	msg := []byte("abc  made_1.2.3_linux_amd64.tar.gz\n")
	const comment = "made v1.2.3 checksums.txt"
	keys := []PublicKey{newTestSigner(1).key(t), testKey.key(t)}
	good := testKey.sign(msg, comment)
	if err := verifySignature(msg, good, keys, comment); err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}
	crlf := bytes.ReplaceAll(good, []byte("\n"), []byte("\r\n"))
	if err := verifySignature(msg, crlf, keys, comment); err != nil {
		t.Errorf("CRLF signature rejected: %v", err)
	}
	if err := verifySignature(msg, bytes.TrimSuffix(good, []byte("\n")), keys, comment); err != nil {
		t.Errorf("signature without a final newline rejected: %v", err)
	}

	lines := strings.Split(string(good), "\n")
	withLine := func(i int, s string) []byte {
		l := append([]string{}, lines...)
		l[i] = s
		return []byte(strings.Join(l, "\n"))
	}
	otherComment := testKey.sign(msg, "made v1.2.2 checksums.txt")
	for _, c := range []struct {
		name    string
		msg     []byte
		sig     []byte
		keys    []PublicKey
		comment string
		wantErr string
	}{
		{"tampered message", append([]byte("x"), msg...), good, keys, comment, "signature does not match"},
		{"tampered trusted comment", msg, withLine(2, "trusted comment: made v1.2.3 checksums.txt "), keys, comment, "trusted comment signature does not match"},
		{"other release", msg, otherComment, keys, comment, `trusted comment is "made v1.2.2 checksums.txt"`},
		{"unknown key", msg, newTestSigner(2).sign(msg, comment), keys, comment, "signed with unknown key"},
		{"no keys", msg, good, nil, comment, "signed with unknown key"},
		{"wrong key with same id", msg, good, []PublicKey{withID(newTestSigner(3).key(t), testKey.id)}, comment, "signature does not match"},
		{"legacy Ed", msg, testKey.signAlg("Ed", msg, comment), keys, comment, `unsupported signature algorithm "Ed"`},
		{"bad base64", msg, withLine(1, "!!!"), keys, comment, "bad signature line"},
		{"short signature", msg, withLine(1, base64.StdEncoding.EncodeToString([]byte("EDshort"))), keys, comment, "bad signature line"},
		{"bad global", msg, withLine(3, "AAAA"), keys, comment, "bad global signature"},
		{"no untrusted comment", msg, withLine(0, "comment: x"), keys, comment, "no untrusted comment"},
		{"no trusted comment", msg, withLine(2, "made v1.2.3 checksums.txt"), keys, comment, "no trusted comment"},
		{"extra line", msg, append(append([]byte{}, good...), "junk\n"...), keys, comment, "want 4 lines"},
		{"empty", msg, nil, keys, comment, "want 4 lines"},
		{"too large", msg, bytes.Repeat([]byte("a"), maxSignatureBytes+1), keys, comment, "too large"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := verifySignature(c.msg, c.sig, c.keys, c.comment)
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("verifySignature = %v, want an error containing %q", err, c.wantErr)
			}
		})
	}
}

func withID(k PublicKey, id [8]byte) PublicKey {
	k.id = id
	return k
}

func TestParsePublicKey(t *testing.T) {
	k := testKey.key(t)
	if got, want := k.ID(), "0E0D0C0B0A090807"; got != want {
		t.Errorf("ID() = %s, want %s (minisign prints the little-endian key ID)", got, want)
	}
	for _, s := range []string{"", "RWQ", "!!", base64.StdEncoding.EncodeToString(append([]byte("Xx"), make([]byte, 40)...))} {
		if _, err := ParsePublicKey(s); err == nil {
			t.Errorf("ParsePublicKey(%q) succeeded, want an error", s)
		}
	}
}

func TestMustTrustedKeysSkipsPlaceholder(t *testing.T) {
	if got := mustTrustedKeys(placeholderPublicKey); len(got) != 0 {
		t.Errorf("the placeholder key is trusted: %v", got)
	}
	if got := mustTrustedKeys(placeholderPublicKey, testKey.publicKey()); len(got) != 1 || got[0].id != testKey.id {
		t.Errorf("mustTrustedKeys = %v, want only the test key", got)
	}
	defer func() {
		if recover() == nil {
			t.Error("a malformed key did not panic")
		}
	}()
	mustTrustedKeys("not a key")
}

// TestVerifyMinisignVector verifies a signature made by another implementation,
// aead.dev/minisign v0.4.0 (an Ed25519 key, signed prehashed as minisign -S does),
// so the format is not only checked against testSigner. testdata/minisign holds its
// test-only public key, the signed checksums.txt and the .minisig; the secret key
// was never written to disk.
func TestVerifyMinisignVector(t *testing.T) {
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile("testdata/minisign/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	pubLines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(read("minisign.pub")), "\r\n", "\n")), "\n")
	if len(pubLines) != 2 {
		t.Fatalf("minisign.pub has %d lines, want 2", len(pubLines))
	}
	key, err := ParsePublicKey(pubLines[1])
	if err != nil {
		t.Fatal(err)
	}
	if want := "untrusted comment: minisign public key " + key.ID(); pubLines[0] != want {
		t.Errorf("minisign.pub names key %q, ID() = %s", pubLines[0], key.ID())
	}
	msg, sig := read("checksums.txt"), read("checksums.txt.minisig")
	keys := []PublicKey{key}
	if err := verifySignature(msg, sig, keys, "made v1.2.3 checksums.txt"); err != nil {
		t.Fatalf("verifySignature = %v, want success", err)
	}
	if err := verifySignature(append(msg, '\n'), sig, keys, "made v1.2.3 checksums.txt"); err == nil {
		t.Error("a changed checksums.txt verified")
	}
	if err := verifySignature(msg, sig, keys, "made v1.2.4 checksums.txt"); err == nil {
		t.Error("the signature verified for another release")
	}
}
