// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package tablekey reads the key pair that opens the game's sealed settings tables
// (data/game/generated_*.dl_bin and the typelib, NaCl sealed boxes since 2024).
//
// Filediver ships no key. The user points the environment variable FILEDIVER_HD2_KEYFILE
// (EnvVar) at a key file of their own. Two formats are read:
//
// The key file format (".hd2key"), a small text file in the style of a PuTTY key file:
//
//	HD2-Table-Key-File: v1
//	Comment: anything (optional, may repeat)
//	Public-Key: <64 hex digits>
//	Private-Key: <64 hex digits>
//
// Header names are case-insensitive, blank lines and spaces inside the hex are ignored.
// As a fallback, any text file that has "PK" and "SK" each followed on the same line by
// 64 hex digits (for example a Lua-style settings file) is read too.
//
// The key is only ever held in memory; nothing here writes it.
package tablekey

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"

	"golang.org/x/crypto/nacl/box"
)

// EnvVar names the environment variable that holds the key file's path.
const EnvVar = "FILEDIVER_HD2_KEYFILE"

// Magic is the first header name of a key file.
const Magic = "HD2-Table-Key-File"

// Keys is the X25519 key pair of the sealed tables.
type Keys struct {
	Public, Private [32]byte
}

// ErrNoKeyFile is returned by FromEnv when EnvVar is not set.
var ErrNoKeyFile = errors.New(EnvVar + " is not set")

// FromEnv loads the key file named by EnvVar. It returns ErrNoKeyFile if the variable is unset.
func FromEnv() (*Keys, error) {
	path := os.Getenv(EnvVar)
	if path == "" {
		return nil, ErrNoKeyFile
	}
	return Load(path)
}

// FromEnvOptional is FromEnv for callers that work without a key: it returns nil, nil
// when EnvVar is unset, and the real error when the key file is set but unreadable.
func FromEnvOptional() (*Keys, error) {
	k, err := FromEnv()
	if errors.Is(err, ErrNoKeyFile) {
		return nil, nil
	}
	return k, err
}

// Opener opens a sealed table. *Keys is the only implementation; the interface lets
// packages hold "a key or none" without depending on the key's type.
type Opener interface {
	Open(sealed []byte) ([]byte, bool)
}

// ErrSealed is returned by ReadGameFile for a sealed table when no key is given.
var ErrSealed = errors.New("table is sealed: a table key file is needed (" + EnvVar + ")")

// LooksPlain tells whether b is a plaintext DataLibrary table or typelib (not sealed).
func LooksPlain(b []byte) bool {
	if bytes.HasPrefix(b, []byte("LTLD")) { // typelib
		return true
	}
	i := bytes.Index(b, []byte("LDLD"))
	return i >= 0 && i < 64
}

// ReadGameFile returns the plaintext of game/<name> in a build's data directory dataFS.
// Plain tables are returned as they are; sealed ones are opened with k. It returns
// ErrSealed for a sealed table when k is nil (or a nil *Keys).
func ReadGameFile(dataFS fs.FS, name string, k Opener) ([]byte, error) {
	b, err := fs.ReadFile(dataFS, "game/"+name)
	if err != nil {
		return nil, err
	}
	if LooksPlain(b) {
		return b, nil
	}
	if kk, isKeys := k.(*Keys); k == nil || (isKeys && kk == nil) {
		return nil, ErrSealed
	}
	p, ok := k.Open(b)
	if !ok {
		return nil, fmt.Errorf("%v: the table did not open with the given key", name)
	}
	return p, nil
}

// Load reads a key file in the key file format or, failing that, a text file with PK/SK lines.
func Load(path string) (*Keys, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	k, err := Parse(src)
	if err != nil {
		return nil, fmt.Errorf("%v: %w", path, err)
	}
	return k, nil
}

// Parse reads key file contents (see the package comment for the formats).
func Parse(src []byte) (*Keys, error) {
	if bytes.HasPrefix(bytes.TrimLeft(src, "\ufeff \t\r\n"), []byte(Magic)) {
		return parseKeyFile(src)
	}
	return parseLua(src)
}

func parseKeyFile(src []byte) (*Keys, error) {
	var pub, priv string
	sc := bufio.NewScanner(bytes.NewReader(src))
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if line == "" {
			continue
		}
		name, val, ok := strings.Cut(line, ":")
		if !ok {
			return nil, fmt.Errorf("key file line without \"Name: value\": %.20q", line)
		}
		name, val = strings.ToLower(strings.TrimSpace(name)), strings.TrimSpace(val)
		if first {
			if name != strings.ToLower(Magic) {
				return nil, errors.New("key file does not start with " + Magic)
			}
			if val != "v1" {
				return nil, fmt.Errorf("key file version %q not supported (want v1)", val)
			}
			first = false
			continue
		}
		switch name {
		case "public-key":
			pub += val
		case "private-key":
			priv += val
		case "comment", "encryption":
			if name == "encryption" && !strings.EqualFold(val, "none") {
				return nil, fmt.Errorf("encrypted key files are not supported (Encryption: %v)", val)
			}
		default:
			// unknown headers are ignored so later versions can add some
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return fromHex(pub, priv)
}

var luaKeyRe = map[string]*regexp.Regexp{
	"PK": regexp.MustCompile(`(?m)\bPK\b[^\n]*?\b([0-9a-fA-F]{64})\b`),
	"SK": regexp.MustCompile(`(?m)\bSK\b[^\n]*?\b([0-9a-fA-F]{64})\b`),
}

func parseLua(src []byte) (*Keys, error) {
	pk := luaKeyRe["PK"].FindSubmatch(src)
	sk := luaKeyRe["SK"].FindSubmatch(src)
	if pk == nil || sk == nil {
		return nil, errors.New("not a key file (" + Magic + ") and no PK/SK found")
	}
	return fromHex(string(pk[1]), string(sk[1]))
}

func fromHex(pub, priv string) (*Keys, error) {
	clean := func(s string) string { return strings.Join(strings.Fields(s), "") }
	var k Keys
	for _, f := range []struct {
		name string
		hex  string
		dst  *[32]byte
	}{{"Public-Key", clean(pub), &k.Public}, {"Private-Key", clean(priv), &k.Private}} {
		if f.hex == "" {
			return nil, fmt.Errorf("no %v in key file", f.name)
		}
		b, err := hex.DecodeString(f.hex)
		if err != nil || len(b) != 32 {
			return nil, fmt.Errorf("%v must be 64 hex digits", f.name)
		}
		copy(f.dst[:], b)
	}
	return &k, nil
}

// Open opens a sealed box made for this key pair. A nil *Keys opens nothing.
func (k *Keys) Open(sealed []byte) ([]byte, bool) {
	if k == nil {
		return nil, false
	}
	return box.OpenAnonymous(nil, sealed, &k.Public, &k.Private)
}

// Format returns the key pair in the key file format. Tools that make a key file for the
// user should write it only where the user asked, and never into a repository.
func (k *Keys) Format(comments ...string) []byte {
	var b strings.Builder
	b.WriteString(Magic + ": v1\nEncryption: none\n")
	for _, c := range comments {
		b.WriteString("Comment: " + strings.ReplaceAll(c, "\n", " ") + "\n")
	}
	b.WriteString("Public-Key: " + hex.EncodeToString(k.Public[:]) + "\n")
	b.WriteString("Private-Key: " + hex.EncodeToString(k.Private[:]) + "\n")
	return []byte(b.String())
}
