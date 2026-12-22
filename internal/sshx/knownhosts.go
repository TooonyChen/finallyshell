package sshx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"finallyshell/internal/config"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

var knownHostsMu sync.Mutex

func hostKeyCallback(opts Options) (ssh.HostKeyCallback, error) {
	path := opts.KnownHosts
	if path == "" {
		path = filepath.Join(config.Dir(), "known_hosts")
	}
	knownHostsMu.Lock()
	err := prepareKnownHosts(path)
	knownHostsMu.Unlock()
	if err != nil {
		return nil, err
	}
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		// Reload under the lock: another session may have just trusted or
		// refreshed this host. Never hold the lock while asking the user.
		knownHostsMu.Lock()
		err := checkKnownHost(path, hostname, remote, key)
		knownHostsMu.Unlock()
		var keyErr *knownhosts.KeyError
		if err == nil || !errors.As(err, &keyErr) {
			return err // includes revoked keys and invalid certificates
		}
		if opts.AskHostKey == nil {
			if len(keyErr.Want) > 0 {
				return &HostKeyChangedError{Fingerprint: ssh.FingerprintSHA256(key), File: path}
			}
			return ErrHostKeyRejected
		}
		q := &HostKeyQuestion{
			Host: hostname, KeyType: key.Type(), Fingerprint: ssh.FingerprintSHA256(key),
			Previous: knownFingerprints(keyErr.Want), File: path, Answer: make(chan bool, 1),
		}
		ctx := opts.HostKeyContext
		if ctx == nil {
			ctx = context.Background()
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		opts.AskHostKey(q)
		timer := time.NewTimer(5 * time.Minute)
		defer timer.Stop()
		select {
		case ok := <-q.Answer:
			if !ok {
				return ErrHostKeyRejected
			}
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return ErrHostKeyTimeout
		}
		knownHostsMu.Lock()
		defer knownHostsMu.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		return saveKnownHost(path, hostname, remote, key, q.Previous)
	}, nil
}

func prepareKnownHosts(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDONLY, 0o600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	_, err = knownhosts.New(path)
	return err
}

func checkKnownHost(path, hostname string, remote net.Addr, key ssh.PublicKey) error {
	check, err := knownhosts.New(path)
	if err != nil {
		return err
	}
	return check(hostname, remote, key)
}

func knownFingerprints(keys []knownhosts.KnownKey) []string {
	var fingerprints []string
	for _, k := range keys {
		fingerprints = append(fingerprints, ssh.FingerprintSHA256(k.Key))
	}
	slices.Sort(fingerprints)
	return slices.Compact(fingerprints)
}

// saveKnownHost is called under knownHostsMu, after explicit confirmation.
func saveKnownHost(path, hostname string, remote net.Addr, key ssh.PublicKey, previous []string) error {
	// Parse the same bytes whose line numbers are edited. The process mutex
	// cannot stop an SSH client or editor from changing the source file.
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "known_hosts.*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := writeKnownHostsFile(f, data); err != nil {
		return err
	}
	err = checkKnownHost(tmp, hostname, remote, key)
	var keyErr *knownhosts.KeyError
	if err == nil || !errors.As(err, &keyErr) {
		return err
	}
	// An answer to an earlier question cannot overwrite a newer decision.
	if !slices.Equal(previous, knownFingerprints(keyErr.Want)) {
		return &HostKeyChangedError{Fingerprint: ssh.FingerprintSHA256(key), File: path}
	}
	host := knownhosts.Normalize(hostname)
	lines := strings.SplitAfter(string(data), "\n")
	hashed := false
	for _, old := range keyErr.Want {
		line := lines[old.Line-1]
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "@") {
			return fmt.Errorf("cannot refresh a certificate authority entry in %s", path)
		}
		end := strings.IndexAny(trimmed, " \t")
		if end < 0 {
			return fmt.Errorf("invalid host key entry in %s", path)
		}
		pattern := trimmed[:end]
		if strings.HasPrefix(pattern, "|") {
			hashed = true
		}
		if pattern == host || strings.HasPrefix(pattern, "|") {
			lines[old.Line-1] = "" // one exact or hashed host
		} else {
			// A shared alias or wildcard must continue protecting every
			// other host. Exclude only this host from its old key.
			start := strings.Index(line, pattern)
			lines[old.Line-1] = line[:start] + "!" + host + "," + line[start:]
		}
	}
	updated := strings.Join(lines, "")
	if updated != "" && !strings.HasSuffix(updated, "\n") {
		updated += "\n"
	}
	pattern := host
	if hashed {
		pattern = knownhosts.HashHostname(host)
	}
	updated += knownhosts.Line([]string{pattern}, key) + "\n"
	// Write beside the original and close before renaming, also on Windows.
	// A failed write leaves the original file intact.
	f, err = os.OpenFile(tmp, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	if err := writeKnownHostsFile(f, []byte(updated)); err != nil {
		return err
	}
	if err := checkKnownHost(tmp, hostname, remote, key); err != nil {
		return err
	}
	current, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, data) {
		return ErrKnownHostsChanged
	}
	return os.Rename(tmp, path)
}

// Close before reopening or renaming on Windows, even when writing fails.
func writeKnownHostsFile(f *os.File, data []byte) error {
	_, err := f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}
