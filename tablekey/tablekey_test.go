// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package tablekey

import (
	"bytes"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"golang.org/x/crypto/nacl/box"
)

// A throwaway key pair made for the test; not the game's.
func testKeys(t *testing.T) *Keys {
	pub, priv, err := box.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &Keys{Public: *pub, Private: *priv}
}

func TestRoundTripAndOpen(t *testing.T) {
	k := testKeys(t)
	file := k.Format("test pair")
	got, err := Parse(file)
	if err != nil {
		t.Fatal(err)
	}
	if *got != *k {
		t.Fatal("keys differ after Format/Parse")
	}
	sealed, err := box.SealAnonymous(nil, []byte("LDLD table"), &k.Public, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if plain, ok := got.Open(sealed); !ok || string(plain) != "LDLD table" {
		t.Fatal("sealed box did not open")
	}
}

func TestCRLFSpacesAndCase(t *testing.T) {
	k := testKeys(t)
	s := strings.ReplaceAll(string(k.Format()), "\n", "\r\n")
	s = strings.Replace(s, "Public-Key:", "public-key :", 1)
	s = "\ufeff" + s
	got, err := Parse([]byte(s))
	if err != nil || *got != *k {
		t.Fatalf("err %v", err)
	}
}

func TestLuaFallback(t *testing.T) {
	k := testKeys(t)
	f := string(k.Format())
	pub := strings.Fields(strings.Split(f, "Public-Key: ")[1])[0]
	priv := strings.Fields(strings.Split(f, "Private-Key: ")[1])[0]
	lua := "-- stuff\nlocal PK = unhex('" + pub + "')\nlocal SK = unhex(\"" + priv + "\")\n"
	got, err := Parse([]byte(lua))
	if err != nil || *got != *k {
		t.Fatalf("err %v", err)
	}
}

func TestErrors(t *testing.T) {
	for _, src := range []string{
		"HD2-Table-Key-File: v2\n",
		"HD2-Table-Key-File: v1\nPublic-Key: 00\nPrivate-Key: 00\n",
		"HD2-Table-Key-File: v1\nEncryption: aes\n",
		"hello",
	} {
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("no error for %q", src)
		}
	}
}

func TestLooksPlainAndReadGameFile(t *testing.T) {
	if !LooksPlain([]byte("LTLD\x00\x00")) || LooksPlain(bytes.Repeat([]byte{0xa5}, 128)) {
		t.Error("LooksPlain")
	}
	k := testKeys(t)
	sealed, err := box.SealAnonymous(nil, []byte("LTLD-plain"), &k.Public, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	fsys := fstest.MapFS{
		"game/plain":  {Data: []byte("LTLD\x00")},
		"game/sealed": {Data: sealed},
	}
	if b, err := ReadGameFile(fsys, "plain", nil); err != nil || string(b) != "LTLD\x00" {
		t.Errorf("plain: %q %v", b, err)
	}
	var nilKeys *Keys
	for _, o := range []Opener{nil, nilKeys} {
		if _, err := ReadGameFile(fsys, "sealed", o); !errors.Is(err, ErrSealed) {
			t.Errorf("sealed without key (%T): %v", o, err)
		}
	}
	if b, err := ReadGameFile(fsys, "sealed", k); err != nil || string(b) != "LTLD-plain" {
		t.Errorf("sealed with key: %q %v", b, err)
	}
	if _, err := ReadGameFile(fsys, "sealed", &Keys{}); err == nil || errors.Is(err, ErrSealed) {
		t.Errorf("wrong key: %v", err)
	}
}
