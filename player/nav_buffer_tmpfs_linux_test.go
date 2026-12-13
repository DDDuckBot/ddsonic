package player

import (
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// realTmpfsEnv names the tmpfs mount the re-executed test runs against.
const realTmpfsEnv = "DDSONIC_TEST_NAV_TMPFS"

// TestNavBufferOnARealFullTmpfs runs the spool against a real 2 MiB tmpfs,
// mounted in a private user and mount namespace, so the reserve is read with
// the real statfs and a full filesystem fails a real write with ENOSPC. It is
// skipped where unprivileged namespaces are unavailable.
func TestNavBufferOnARealFullTmpfs(t *testing.T) {
	if mount := os.Getenv(realTmpfsEnv); mount != "" {
		realTmpfsCases(t, mount)
		return
	}
	unshare, err := exec.LookPath("unshare")
	if err != nil {
		t.Skip("unshare is not available")
	}
	mount := t.TempDir()
	probe := exec.Command(unshare, "-rm", "sh", "-c", `mount -t tmpfs -o size=2m tmpfs "$1"`, "sh", mount)
	if out, err := probe.CombinedOutput(); err != nil {
		t.Skipf("cannot mount a private tmpfs: %v: %s", err, out)
	}
	cmd := exec.Command(unshare, "-rm", "sh", "-c", `mount -t tmpfs -o size=2m tmpfs "$1" && shift && exec "$@"`,
		"sh", mount, os.Args[0], "-test.run=^TestNavBufferOnARealFullTmpfs$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), realTmpfsEnv+"="+mount)
	out, err := cmd.CombinedOutput()
	t.Logf("inside the namespace:\n%s", out)
	if err != nil {
		t.Fatalf("real tmpfs cases failed: %v", err)
	}
}

func realTmpfsCases(t *testing.T, mount string) {
	var st unix.Statfs_t
	if err := unix.Statfs(mount, &st); err != nil || st.Type != unix.TMPFS_MAGIC {
		t.Fatalf("%s is not the private tmpfs (statfs type %#x, %v)", mount, st.Type, err)
	}
	t.Setenv("TMPDIR", mount)

	t.Run("reserve read from the real filesystem", func(t *testing.T) {
		avail, size, ok := tempFilesystemSpace(mount)
		if !ok || size != 2<<20 || avail != 2<<20 {
			t.Fatalf("tempFilesystemSpace = (%d, %d, %v), want an empty 2 MiB tmpfs", avail, size, ok)
		}
		server := httptest.NewServer(chunkedBody(4 << 20))
		defer server.Close()
		nb, _, err := newNavBuffer(server.URL)
		if err != nil {
			t.Fatalf("newNavBuffer: %v", err)
		}
		t.Cleanup(func() { nb.Close() }) // so a failure here leaves the tmpfs empty
		read, readErr := io.Copy(io.Discard, nb.newReader())
		se := requireStorageError(t, readErr)
		if se.cause != nil || se.Error() != "Temporary storage low, buffering stopped to keep 209.7 kB free" {
			t.Fatalf("error = %q, want the reserve stop", se)
		}
		// A tenth of the filesystem, 209,715 B, is still free.
		if avail, _, _ := tempFilesystemSpace(mount); avail < 209_715 {
			t.Fatalf("%d bytes left free, below the 209,715 B reserve", avail)
		}
		if read != nb.bytesIn.Load() || read == 0 {
			t.Fatalf("reader got %d bytes before the error, want all %d spooled", read, nb.bytesIn.Load())
		}
		closeAndRequireEmpty(t, nb, mount)
	})

	t.Run("disk full", func(t *testing.T) {
		// With the free space unknown, nothing holds the spool back and the
		// filesystem itself refuses the write, as when another program has
		// taken the reserve.
		prev := navTempSpace
		t.Cleanup(func() { navTempSpace = prev })
		navTempSpace = func(string) (uint64, uint64, bool) { return 0, 0, false }
		server := httptest.NewServer(chunkedBody(4 << 20))
		defer server.Close()
		nb, _, err := newNavBuffer(server.URL)
		if err != nil {
			t.Fatalf("newNavBuffer: %v", err)
		}
		t.Cleanup(func() { nb.Close() }) // so a failure here leaves the tmpfs empty
		read, readErr := io.Copy(io.Discard, nb.newReader())
		requireStorageError(t, readErr)
		if !errors.Is(readErr, syscall.ENOSPC) || readErr.Error() != "Temporary storage write failed: no space left on device" {
			t.Fatalf("error = %q, want the write failure from a full filesystem", readErr)
		}
		if read != nb.bytesIn.Load() || read < 1<<20 {
			t.Fatalf("reader got %d bytes before the error, want all %d spooled", read, nb.bytesIn.Load())
		}
		if _, ok := nb.completedPath(); ok {
			t.Fatal("completedPath reported a download the full filesystem stopped")
		}
		closeAndRequireEmpty(t, nb, mount)
		if avail, _, _ := tempFilesystemSpace(mount); avail != 2<<20 {
			t.Fatalf("%d bytes free after Close, want the whole 2 MiB back", avail)
		}
	})

	t.Run("no room to create the spool", func(t *testing.T) {
		// A tmpfs whose only inode is its root: creating the spool fails
		// with a real ENOSPC although the free-space reading looks fine.
		full := filepath.Join(mount, "noinodes")
		if err := os.Mkdir(full, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := unix.Mount("tmpfs", full, "tmpfs", 0, "size=2m,nr_inodes=1"); err != nil {
			t.Fatalf("mount: %v", err)
		}
		t.Cleanup(func() { _ = unix.Unmount(full, 0); _ = os.Remove(full) })
		t.Setenv("TMPDIR", full)
		done := make(chan struct{})
		server := httptest.NewServer(advertisedBody(1<<20, done))
		defer server.Close()

		nb, _, err := newNavBuffer(server.URL)
		if err == nil {
			nb.Close()
			t.Fatal("newNavBuffer succeeded on a filesystem with no free inode")
		}
		requireStorageError(t, err)
		if !errors.Is(err, syscall.ENOSPC) || err.Error() != "Temporary storage write failed: no space left on device" {
			t.Fatalf("error = %q, want the creation failure without the path", err)
		}
		<-done // the request was cancelled, not left downloading
	})
}

func closeAndRequireEmpty(t *testing.T, nb *navBuffer, dir string) {
	t.Helper()
	path := nb.path
	if err := nb.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("spool after Close: %v, want removed", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("%d files left in %s", len(entries), filepath.Base(dir))
	}
}
