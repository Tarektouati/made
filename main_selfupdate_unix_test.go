//go:build unix

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tarektouati/made/internal/selfupdate"
)

// addRelease adds release tag to f, for linux/amd64, with a shell script as the made
// binary that reports tag.
func (f *fakeReleases) addRelease(t *testing.T, tag string) {
	t.Helper()
	bin := []byte("#!/bin/sh\necho made " + tag + "\n")
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "made", Mode: 0o755, Size: int64(len(bin)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(bin); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	asset, _ := selfupdate.AssetName(tag, "linux", "amd64")
	f.files[tag+"/"+asset] = buf.Bytes()
	f.files[tag+"/"+selfupdate.ChecksumsName] = fmt.Appendf(nil, "%x  %s\n", sha256.Sum256(buf.Bytes()), asset)
}

// TestSelfUpdateReplaces installs v0.7.0, from before releases were signed, with
// --allow-unsigned: the signature check itself is tested in internal/selfupdate,
// which can swap in a test key.
func TestSelfUpdateReplaces(t *testing.T) {
	f := newFakeReleases(t, "v0.7.0")
	f.addRelease(t, "v0.7.0")
	in := manualInstall(t)
	useFakeInstall(t, f, in)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"self-update", "--allow-unsigned"}, &stdout, &stderr); code != 0 {
		t.Fatalf("run(self-update --allow-unsigned) = %d, want 0 (stderr: %s)", code, &stderr)
	}
	if want := "made: updated v0.6.0 -> v0.7.0\n"; stdout.String() != want {
		t.Errorf("stdout = %q, want %q", &stdout, want)
	}
	if want := "made: warning: v0.7.0 is not signed; checking it against checksums.txt only\n"; stderr.String() != want {
		t.Errorf("stderr = %q, want %q", &stderr, want)
	}
	if b, _ := os.ReadFile(in.Exe); !bytes.Contains(b, []byte("made v0.7.0")) {
		t.Errorf("%s = %q, want the v0.7.0 binary", in.Exe, b)
	}
}

func TestSelfUpdateUnwritableDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to any directory")
	}
	f := newFakeReleases(t, "v0.9.0")
	in := manualInstall(t)
	dir, err := filepath.EvalSymlinks(filepath.Dir(in.Exe))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	useFakeInstall(t, f, in)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"self-update"}, &stdout, &stderr); code != selfupdate.ExitNotWritable {
		t.Fatalf("run(self-update) = %d, want %d (stderr: %s)", code, selfupdate.ExitNotWritable, &stderr)
	}
	checkContains(t, "stderr", stderr.String(), []string{
		"made: cannot write to " + dir + ": permission denied\n",
		"made: hint: run sudo made self-update, or reinstall with: curl -fsSL https://raw.githubusercontent.com/Tarektouati/made/main/install.sh | sh\n",
	}, true)
	if b, _ := os.ReadFile(in.Exe); string(b) != oldBinary {
		t.Errorf("%s = %q, want the old binary", in.Exe, b)
	}
}

// TestSelfUpdateUnsigned checks a release from before signing is refused without
// --allow-unsigned, and a later release without a signature even with it.
func TestSelfUpdateUnsigned(t *testing.T) {
	f := newFakeReleases(t, "v0.9.0")
	f.addRelease(t, "v0.7.0")
	f.addRelease(t, "v0.9.0")
	in := manualInstall(t)
	useFakeInstall(t, f, in)
	checkRunCases(t, []runCase{
		{name: "old release", args: []string{"self-update", "v0.7.0"}, wantCode: selfupdate.ExitFailure, wantStderr: []string{
			"made: v0.7.0 is not signed: releases up to v0.8.0 were published without a signature\n",
			"made: hint: run made self-update --allow-unsigned v0.7.0 to install it with the checksum check only\n",
		}},
		{name: "signed release without signature", args: []string{"self-update", "--allow-unsigned"}, wantCode: selfupdate.ExitFailure, wantStderr: []string{
			"made: download failed: " + f.srv.URL + "/Tarektouati/made/releases/download/v0.9.0/checksums.txt.minisig: 404 Not Found\n",
		}},
	})
	if b, _ := os.ReadFile(in.Exe); string(b) != oldBinary {
		t.Errorf("%s = %q, want the old binary", in.Exe, b)
	}
}
