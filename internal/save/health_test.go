package save

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func healthFixture(t *testing.T) (Store, Snapshot, Snapshot, []byte, []byte) {
	t.Helper()
	s, e := OpenStore(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	backup := loaded(t, 7)
	current := backup
	current.Day++
	current.Coins += 120
	if e = s.SaveNew(backup); e != nil {
		t.Fatal(e)
	}
	if e = s.Save(current); e != nil {
		t.Fatal(e)
	}
	return s, current, backup, healthBytes(t, s.Path()), healthBytes(t, s.Path()+".bak")
}

func healthBytes(t *testing.T, path string) []byte {
	t.Helper()
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func healthReview(t *testing.T, s Store) BackupReview {
	t.Helper()
	r, e := s.Health()
	if e != nil {
		t.Fatal(e)
	}
	return r
}

func TestGoSaveHealthIsReadOnlyAndSummarizesBothOwnedFiles(t *testing.T) {
	base := t.TempDir()
	s, e := OpenStore(base)
	if e != nil {
		t.Fatal(e)
	}
	v := healthReview(t, s)
	if v.Primary.Status != HealthMissing || v.Backup.Status != HealthMissing || v.CanRestore() {
		t.Fatalf("fresh root: %+v", v)
	}
	if _, e = os.Lstat(filepath.Join(base, profileFolder)); !os.IsNotExist(e) {
		t.Fatal("inspection created the profile namespace", e)
	}
	s, cur, bak, a, b := healthFixture(t)
	v = healthReview(t, s)
	if !v.CanRestore() || v.Same || v.Primary.Day != cur.Day || v.Backup.Day != bak.Day ||
		v.Primary.Coins != cur.Coins || v.Backup.Coins != bak.Coins || v.Backup.Plots == 0 || v.Backup.Animals == 0 ||
		v.Primary.Bytes != len(a) || v.Backup.Bytes != len(b) {
		t.Fatalf("wrong summaries: %+v", v)
	}
	if !bytes.Equal(a, healthBytes(t, s.Path())) || !bytes.Equal(b, healthBytes(t, s.Path()+".bak")) {
		t.Fatal("read-only review touched progress")
	}
	another, _, _, _, _ := healthFixture(t)
	if _, e = another.RestoreBackup(v); !errors.Is(e, ErrProtected) {
		t.Fatal("cross-profile witness was accepted", e)
	}
}

func TestGoSaveRecoveryAtomicallyInstallsBackupKeepsPrimaryAndSourceBytes(t *testing.T) {
	s, _, bak, a, b := healthFixture(t)
	v := healthReview(t, s)
	result, e := s.RestoreBackup(v)
	if e != nil || result.Snapshot != bak || result.Archived == "" || filepath.Base(result.Archived) != result.Archived ||
		!strings.HasSuffix(result.Archived, ".keep") {
		t.Fatal(result, e)
	}
	dir := filepath.Dir(s.Path())
	if !bytes.Equal(a, healthBytes(t, filepath.Join(dir, result.Archived))) ||
		!bytes.Equal(b, healthBytes(t, s.Path())) || !bytes.Equal(b, healthBytes(t, s.Path()+".bak")) {
		t.Fatal("recovery lost or rewrote protected original bytes")
	}
	reopen, rev, e := s.Observe()
	if e != nil || reopen != bak || rev != result.Revision {
		t.Fatal("reopened Go profile did not match the validated backup")
	}
	if again := healthReview(t, s); !again.Same || again.CanRestore() {
		t.Fatal("identical primary and backup must not recover again", again)
	}
	if _, e = s.RestoreBackup(v); !errors.Is(e, ErrReviewStale) {
		t.Fatal("second confirmation replay must fail closed", e)
	}
	reopen.Coins++
	if e = s.SaveObserved(reopen, &result.Revision); e != nil {
		t.Fatal("ordinary saves should resume from the new revision", e)
	}
}

func TestGoSaveRecoverySafelyHandlesMissingTruncatedAndUnsupportedPrimary(t *testing.T) {
	for _, tc := range []struct {
		name    string
		data    []byte
		missing bool
		want    HealthStatus
	}{
		{"missing", nil, true, HealthMissing},
		{"truncated", []byte{}, false, HealthInvalid},
		{"corrupt", []byte("{damaged"), false, HealthInvalid},
		{"future", []byte(`{"format":"cozy-farm-golang/v9","snapshot":{}}`), false, HealthUnsupported},
		{"oversized", bytes.Repeat([]byte("X"), maxBytes+1), false, HealthProtected},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, bak, _, b := healthFixture(t)
			var e error
			if tc.missing {
				e = os.Remove(s.Path())
			} else {
				e = os.WriteFile(s.Path(), tc.data, 0600)
			}
			if e != nil {
				t.Fatal(e)
			}
			v := healthReview(t, s)
			if v.Primary.Status != tc.want || v.Backup.Status != HealthOK {
				t.Fatal(v)
			}
			a, e := s.RestoreBackup(v)
			can := tc.want == HealthMissing || tc.want == HealthInvalid
			if v.CanRestore() != can {
				t.Fatal("review exposed an incorrect affordance", v)
			}
			if can {
				if e != nil || a.Snapshot != bak || (a.Archived == "") != tc.missing {
					t.Fatal(a, e)
				}
				if a.Archived != "" && !bytes.Equal(tc.data, healthBytes(t, filepath.Join(filepath.Dir(s.Path()), a.Archived))) {
					t.Fatal("readable damaged bytes were discarded")
				}
			} else if !errors.Is(e, ErrProtected) || !bytes.Equal(tc.data, healthBytes(t, s.Path())) {
				t.Fatal("unsupported/unbounded primary was replaced", a, e)
			}
			if !bytes.Equal(b, healthBytes(t, s.Path()+".bak")) {
				t.Fatal("backup was touched")
			}
		})
	}
}

func TestGoSaveRecoveryRejectsStaleFilesAndCooperatingWriter(t *testing.T) {
	for _, name := range []string{"primary", "backup", "writer"} {
		t.Run(name, func(t *testing.T) {
			s, cur, _, a, b := healthFixture(t)
			v := healthReview(t, s)
			want := ErrReviewStale
			switch name {
			case "primary":
				cur.Coins++
				if e := s.Save(cur); e != nil {
					t.Fatal(e)
				}
				a, b = healthBytes(t, s.Path()), healthBytes(t, s.Path()+".bak")
			case "backup":
				cur.Coins += 50
				update, e := encodeNative(cur)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.WriteFile(s.Path()+".bak", update, 0600); e != nil {
					t.Fatal(e)
				}
				b = update
			case "writer":
				dir, e := s.root(false)
				if e != nil {
					t.Fatal(e)
				}
				defer dir.Close()
				release, e := acquireWriter(dir)
				if e != nil {
					t.Fatal(e)
				}
				defer release()
				want = ErrBusy
			}
			out, e := s.RestoreBackup(v)
			if !errors.Is(e, want) || out.Archived != "" || !bytes.Equal(a, healthBytes(t, s.Path())) ||
				!bytes.Equal(b, healthBytes(t, s.Path()+".bak")) {
				t.Fatal(out, e)
			}
		})
	}
}

func TestGoSaveRecoveryPublishFailureKeepsBothVersions(t *testing.T) {
	s, _, _, a, b := healthFixture(t)
	v := healthReview(t, s)
	failure := fmt.Errorf("synthetic publishing failure")
	res, e := s.restoreBackup(v, func(_ *os.Root, name string, latest []byte) error {
		if name != progressFile || !bytes.Equal(latest, b) {
			t.Fatalf("not an exact reviewed publish: %s", name)
		}
		return failure
	})
	if !errors.Is(e, failure) || res.Archived == "" || !bytes.Equal(a, healthBytes(t, s.Path())) ||
		!bytes.Equal(b, healthBytes(t, s.Path()+".bak")) ||
		!bytes.Equal(a, healthBytes(t, filepath.Join(filepath.Dir(s.Path()), res.Archived))) {
		t.Fatal("failed publish must preserve primary, reviewed backup and known-good archive", e)
	}
	if retried, e := s.RestoreBackup(v); e != nil || retried.Archived == res.Archived {
		t.Fatal("retry must use a distinct no-clobber archive", retried, e)
	}
}
