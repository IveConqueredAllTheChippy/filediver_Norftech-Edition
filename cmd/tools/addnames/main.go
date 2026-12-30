// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command addnames adds newly found asset names to Filediver's name lists.
//
// It reads result files of a name guesser (plain lists, or tab separated
// files with a hash column), checks every name against the hash given on
// its line, and adds the names Filediver does not know yet:
//
//   - 64-bit names (file paths and other 64-bit ids) go to hashes/cracked.txt
//     and hashes/hashes.txt
//   - 32-bit ("thin") names go to the last section of hashes/thinhashes.txt
//
// Run it from the repository root:
//
//	go run ./cmd/tools/addnames path/to/found.txt path/to/found-names.txt
//
// A line is used like this:
//   - Lines starting with "#" or "//" and empty lines are skipped.
//   - If the line has a 16-digit hex field, a field of the line whose
//     MurmurHash64A equals it is taken as a 64-bit name (it may contain spaces).
//   - Else, if the line has a 32-bit id (8-digit hex or decimal), a field
//     whose thin hash (upper 32 bits of MurmurHash64A) equals it is taken
//     as a thin name.
//   - Else, a line that is one single name (a plain list, like the
//     guesser's found-names.txt) is taken as a 64-bit name, or as a thin name
//     with -thin. Such names cannot be checked: use only lists of hits.
//
// With -require file only lines that have a field "file" are read (in a
// guesser's found.txt: the file name hits, which are safe; "other" hits
// should be checked by eye first).
//
// Names are tried as written and in lower case. Lines whose hash matches no
// field are reported and skipped. With -n nothing is written.
package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
)

const thinSection = "// Found by name guessing (IveConqueredAllTheChippy's HD2 tools fork), added with cmd/tools/addnames"

var (
	reName  = regexp.MustCompile(`^[A-Za-z0-9_./:\-]+$`)
	reHex64 = regexp.MustCompile(`^(0x)?[0-9a-fA-F]{16}$`)
	reHex32 = regexp.MustCompile(`^(0x)?[0-9a-fA-F]{8}$`)
	reDec   = regexp.MustCompile(`^[0-9]{1,10}$`)
)

type stats struct {
	lines, wide, thin, unchecked, mismatch int
}

func isName(s string) bool {
	return reName.MatchString(s) && strings.ContainsAny(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")
}

// isChecked is the wider rule for a field that has to match a hash on its line: spaces and
// other signs are fine, there only has to be a letter.
func isChecked(s string) bool {
	return strings.ContainsFunc(s, unicode.IsLetter) && !strings.HasPrefix(s, "#") && !strings.HasPrefix(s, "//")
}

// candidates returns s and, if different, its lower-case form.
func candidates(s string) []string {
	if l := strings.ToLower(s); l != s {
		return []string{s, l}
	}
	return []string{s}
}

func readFile(path string, asThin bool, require string, wide, thin map[string]bool, st *stats, verbose bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimRight(sc.Text(), "\r")
		if t := strings.TrimSpace(line); t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "//") {
			continue
		}
		fields := strings.Split(line, "\t")
		for i := range fields {
			fields[i] = strings.TrimSpace(fields[i])
		}
		if require != "" && !slices.Contains(fields, require) {
			continue
		}
		st.lines++
		var h64 []uint64
		var h32 []uint32
		for _, fl := range fields {
			switch {
			case reHex64.MatchString(fl):
				v, _ := strconv.ParseUint(strings.TrimPrefix(fl, "0x"), 16, 64)
				h64 = append(h64, v)
			case reHex32.MatchString(fl) && !reDec.MatchString(fl):
				v, _ := strconv.ParseUint(strings.TrimPrefix(fl, "0x"), 16, 32)
				h32 = append(h32, uint32(v))
			case reDec.MatchString(fl):
				if v, err := strconv.ParseUint(fl, 10, 64); err == nil && v <= 0xffffffff {
					h32 = append(h32, uint32(v))
				}
				// an 8-digit decimal may also be meant as hex
				if reHex32.MatchString(fl) {
					v, _ := strconv.ParseUint(fl, 16, 32)
					h32 = append(h32, uint32(v))
				}
			}
		}
		found := false
		if len(h64) > 0 {
			for _, fl := range fields {
				if !isChecked(fl) || reHex64.MatchString(fl) {
					continue
				}
				for _, c := range candidates(fl) {
					if slices.Contains(h64, stingray.Sum(c).Value) {
						wide[c] = true
						found = true
						st.wide++
						break
					}
				}
			}
		}
		if !found && len(h32) > 0 {
			// also when a 64-bit field (e.g. an entity id) matched no name
			for _, fl := range fields {
				if !isChecked(fl) || reHex32.MatchString(fl) || reDec.MatchString(fl) {
					continue
				}
				for _, c := range candidates(fl) {
					if slices.Contains(h32, stingray.Sum(c).Thin().Value) {
						thin[c] = true
						found = true
						st.thin++
						break
					}
				}
			}
		}
		if !found && len(h64) == 0 && len(h32) == 0 && len(fields) == 1 && isName(fields[0]) {
			if asThin {
				thin[fields[0]] = true
			} else {
				wide[fields[0]] = true
			}
			found = true
			st.unchecked++
		}
		if !found && len(h64) == 0 && len(h32) == 0 {
			// header line or a line without a name: ignore quietly
			continue
		}
		if !found {
			st.mismatch++
			if verbose {
				fmt.Fprintf(os.Stderr, "%s:%d: hash matches no name on the line, skipped: %s\n", path, lineNo, line)
			}
		}
	}
	return sc.Err()
}

func readLines(path string) ([]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	s := strings.TrimSuffix(string(b), "\n")
	if s == "" {
		return nil, nil
	}
	return strings.Split(s, "\n"), nil
}

func writeLines(path string, lines []string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), info.Mode())
}

// known returns the set of non-comment lines of the given hash files.
func known(paths ...string) (map[string]bool, error) {
	k := make(map[string]bool)
	for _, p := range paths {
		lines, err := readLines(p)
		if err != nil {
			return nil, err
		}
		for _, l := range hashes.ParseHashes(strings.Join(lines, "\n")) {
			k[l] = true
		}
	}
	return k, nil
}

func newOnes(set, have map[string]bool) []string {
	var out []string
	for s := range set {
		if !have[s] {
			out = append(out, s)
		}
	}
	slices.Sort(out)
	return out
}

func main() {
	repo := flag.String("repo", ".", "repository root (the folder that holds hashes/)")
	asThin := flag.Bool("thin", false, "treat plain lists (one name per line, no hash) as 32-bit thin names")
	dry := flag.Bool("n", false, "dry run: only report what would be added")
	list := flag.String("list", "", "also write the newly added names to this file")
	verbose := flag.Bool("v", false, "print every skipped line")
	require := flag.String("require", "", "only read lines that have a field equal to this word (e.g. \"file\" for the file hits of a guesser's found.txt)")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: addnames [options] FILE...\n\nAdds checked names from guesser result files to hashes/.\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}

	hdir := filepath.Join(*repo, "hashes")
	crackedPath := filepath.Join(hdir, "cracked.txt")
	hashesPath := filepath.Join(hdir, "hashes.txt")
	thinPath := filepath.Join(hdir, "thinhashes.txt")

	wide := make(map[string]bool)
	thin := make(map[string]bool)
	for _, p := range flag.Args() {
		var st stats
		if err := readFile(p, *asThin, *require, wide, thin, &st, *verbose); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		fmt.Printf("%s: %d lines, %d checked 64-bit, %d checked 32-bit, %d unchecked (plain list), %d hash mismatches\n",
			p, st.lines, st.wide, st.thin, st.unchecked, st.mismatch)
	}

	haveWide, err := known(hashesPath, crackedPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	haveThin, err := known(thinPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	addWide := newOnes(wide, haveWide)
	addThin := newOnes(thin, haveThin)
	fmt.Printf("new: %d 64-bit names (of %d read), %d thin names (of %d read)\n", len(addWide), len(wide), len(addThin), len(thin))

	if *list != "" {
		var out []string
		for _, s := range addWide {
			out = append(out, "64\t"+s)
		}
		for _, s := range addThin {
			out = append(out, "32\t"+s)
		}
		if err := os.WriteFile(*list, []byte(strings.Join(out, "\n")+"\n"), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	}
	if *dry || (len(addWide) == 0 && len(addThin) == 0) {
		return
	}

	if len(addWide) > 0 {
		// cracked.txt: append, then sort and dedupe like generate/tidy
		lines, err := readLines(crackedPath)
		if err == nil {
			lines = append(lines, addWide...)
			err = os.WriteFile(crackedPath, hashes.TidyHashes([]byte(strings.Join(lines, "\n")+"\n")), 0o644)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		// hashes.txt: keep the comment lines at the top, the rest sorted and unique, as
		// generate/combine writes it
		lines, err = readLines(hashesPath)
		if err == nil {
			n := 0
			for n < len(lines) && strings.HasPrefix(lines[n], "//") {
				n++
			}
			body := append(slices.Clone(lines[n:]), addWide...)
			slices.Sort(body)
			err = writeLines(hashesPath, append(lines[:n:n], slices.Compact(body)...))
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	}

	if len(addThin) > 0 {
		lines, err := readLines(thinPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		// our names live in the last section; create it on first use
		start := slices.Index(lines, thinSection)
		if start < 0 {
			lines = append(lines, thinSection)
			start = len(lines) - 1
		}
		section := append(slices.Clone(lines[start+1:]), addThin...)
		slices.Sort(section)
		section = slices.Compact(section)
		lines = append(lines[:start+1], section...)
		if err := writeLines(thinPath, lines); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	}
	fmt.Println("written: hashes/cracked.txt, hashes/hashes.txt, hashes/thinhashes.txt")
}
