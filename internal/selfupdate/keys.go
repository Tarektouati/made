package selfupdate

// SignatureName is the release asset holding the minisign signature of
// checksums.txt.
const SignatureName = ChecksumsName + ".minisig"

// LastUnsignedVersion is the last release published without SignatureName. Every
// later release must be signed by a key in trustedKeys.
const LastUnsignedVersion = "v0.8.0"

// releasePublicKey is the minisign public key (the second line of minisign.pub)
// that signs checksums.txt of every release after LastUnsignedVersion. install.sh
// holds the same key in MINISIGN_PUBKEY; TestReleaseKeyMatchesInstallScript checks
// they agree. To rotate the key, add the new one to trustedKeys for a release
// before signing with it.
//
// Key ID D19EDB6556ED6F54 (an Ed25519 key, made with minisign -G -E).
const releasePublicKey = "RWRUb+1WZdue0bt4kdcvrQ8vYnY+YhtTClGRiX/ya3mN4eC/3iBhRrML"

// placeholderPublicKey is an all-zero key ID and key, which trustedKeys leaves out.
// releasePublicKey held it until the real key was made; release.yml refuses to
// release, and TestReleaseKeyMatchesInstallScript fails, if it ever does again.
const placeholderPublicKey = "RWQAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

// trustedKeys are the keys a release signature may come from. Tests replace it.
var trustedKeys = mustTrustedKeys(releasePublicKey)

// mustTrustedKeys parses keys, leaving out the placeholder, and panics on a
// malformed one: a mistyped key must fail the build's tests, not every update.
func mustTrustedKeys(keys ...string) []PublicKey {
	var out []PublicKey
	for _, s := range keys {
		if s == placeholderPublicKey {
			continue
		}
		k, err := ParsePublicKey(s)
		if err != nil {
			panic(err)
		}
		out = append(out, k)
	}
	return out
}

// signedComment is the trusted comment the release workflow signs checksums.txt
// of release tag with (minisign -t in .goreleaser.yaml). Checking it keeps a
// validly signed checksums.txt of one release from passing for another.
func signedComment(tag string) string {
	return "made " + tag + " " + ChecksumsName
}

// lastUnsigned is LastUnsignedVersion; tests lower it so their releases are signed.
var lastUnsigned = LastUnsignedVersion

// isSigned reports whether release tag must carry a signature.
func isSigned(tag string) bool {
	return Compare(tag, lastUnsigned) > 0
}
