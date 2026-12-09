package config

import (
	"fmt"
	"os"

	"github.com/bjarneo/cliamp/internal/fileutil"
)

// LockConfig takes the lock every writer of config.toml at path holds from
// reading the file to replacing it, so that two writers, in one process or
// two (a player and `ddsonic setup`, or two players), never write over each
// other's change (#318, D5). The lock is config.toml.lock beside path, not
// path itself: an atomic save replaces path with a new file, and a lock on
// the old one would no longer exclude anyone. It is created private, like
// config.toml, and is empty. The returned function releases it.
//
// On Windows fileutil.LockFile takes no lock, so writers there are not
// serialized (as for the radio favorites).
func LockConfig(path string) (unlock func(), err error) {
	lock := path + ".lock"
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_RDONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("lock config: %w", err)
	}
	_ = f.Close()
	release, err := fileutil.LockFile(lock)
	if err != nil {
		return nil, fmt.Errorf("lock config: %w", err)
	}
	return func() { _ = release() }, nil
}
