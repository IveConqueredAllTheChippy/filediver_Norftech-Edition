// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package buildarchive

import (
	"bytes"
	"compress/zlib"
	"container/list"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// chunkCache loads chunks from disk, checks them against their SHA-1 and
// keeps the most recently used ones in memory.
type chunkCache struct {
	dir      string
	maxBytes int64

	mu      sync.Mutex
	used    int64
	lru     *list.List               // of *cachedChunk, front = most recent
	byKey   map[string]*list.Element // sha -> element
	loading map[string]*pendingChunk
}

type cachedChunk struct {
	sha  string
	data []byte
}

type pendingChunk struct {
	done chan struct{}
	data []byte
	err  error
}

func newChunkCache(dir string, maxBytes int64) *chunkCache {
	return &chunkCache{
		dir:      dir,
		maxBytes: maxBytes,
		lru:      list.New(),
		byKey:    make(map[string]*list.Element),
		loading:  make(map[string]*pendingChunk),
	}
}

// get returns the uncompressed contents of the chunk. The returned
// slice is shared and must not be modified.
func (c *chunkCache) get(sha string) ([]byte, error) {
	c.mu.Lock()
	if el, ok := c.byKey[sha]; ok {
		c.lru.MoveToFront(el)
		data := el.Value.(*cachedChunk).data
		c.mu.Unlock()
		return data, nil
	}
	if p, ok := c.loading[sha]; ok {
		c.mu.Unlock()
		<-p.done
		return p.data, p.err
	}
	p := &pendingChunk{done: make(chan struct{})}
	c.loading[sha] = p
	c.mu.Unlock()

	p.data, p.err = c.load(sha)

	c.mu.Lock()
	delete(c.loading, sha)
	if p.err == nil {
		c.byKey[sha] = c.lru.PushFront(&cachedChunk{sha: sha, data: p.data})
		c.used += int64(len(p.data))
		for c.used > c.maxBytes && c.lru.Len() > 1 {
			el := c.lru.Back()
			cc := el.Value.(*cachedChunk)
			c.lru.Remove(el)
			delete(c.byKey, cc.sha)
			c.used -= int64(len(cc.data))
		}
	}
	c.mu.Unlock()
	close(p.done)
	return p.data, p.err
}

// errChunkMismatch means a chunk's contents do not match its name.
var errChunkMismatch = errors.New("contents do not match the chunk's SHA-1")

// loadAttempts is how often load tries to read a chunk; the waits between
// attempts double from firstRetryWait (about 8 s in total).
const loadAttempts = 6

var firstRetryWait = 250 * time.Millisecond // a variable so tests can shorten it

// load reads one chunk from disk. A failed read or check is retried,
// because slow, flaky or network drives can return short reads under load.
func (c *chunkCache) load(sha string) ([]byte, error) {
	var lastErr error
	for attempt := range loadAttempts {
		if attempt > 0 {
			time.Sleep(firstRetryWait << (attempt - 1))
		}
		data, err := c.loadOnce(sha)
		if err == nil {
			return data, nil
		}
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("buildarchive: chunk %v is missing from the store", sha)
		}
		lastErr = err
	}
	return nil, fmt.Errorf("buildarchive: chunk %v: %w", sha, lastErr)
}

func (c *chunkCache) loadOnce(sha string) ([]byte, error) {
	if len(sha) < 2 {
		return nil, fmt.Errorf("bad chunk name %q", sha)
	}
	base := filepath.Join(c.dir, sha[:2], sha)
	var data []byte
	if b, err := readWhole(base + ".z"); err == nil {
		zr, err := zlib.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		data, err = io.ReadAll(io.LimitReader(zr, maxChunkFileBytes+1))
		if err != nil {
			return nil, err
		}
		if len(data) > maxChunkFileBytes {
			return nil, errors.New("chunk is larger than any real chunk")
		}
	} else if errors.Is(err, os.ErrNotExist) {
		data, err = readWhole(base + ".raw")
		if err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	sum := sha1.Sum(data)
	if hex.EncodeToString(sum[:]) != sha {
		return nil, errChunkMismatch
	}
	return data, nil
}

// readWhole reads a whole file whose size does not change. Unlike
// [os.ReadFile] it waits and reads on when the file system reports end of
// file before the file's size is reached. Some network and virtual-machine
// file systems do that while they are still fetching the file; on a local
// disk it never happens.
func readWhole(name string) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := st.Size()
	if size < 0 || size > maxChunkFileBytes {
		return nil, fmt.Errorf("chunk file %v has an unexpected size of %v bytes", filepath.Base(name), size)
	}
	buf := make([]byte, size)
	off := 0
	var waited time.Duration
	wait := firstShortReadWait
	for off < len(buf) {
		n, err := f.ReadAt(buf[off:], int64(off))
		off += n
		if err != nil && err != io.EOF {
			return nil, err
		}
		if n > 0 || off == len(buf) {
			wait = firstShortReadWait
			continue
		}
		if waited >= maxShortReadWait {
			return nil, fmt.Errorf("chunk file %v: read only %v of %v bytes", filepath.Base(name), off, size)
		}
		time.Sleep(wait)
		waited += wait
		wait = min(2*wait, time.Second)
	}
	return buf, nil
}

// How long readWhole waits for the rest of a file that ended early.
var (
	firstShortReadWait = 10 * time.Millisecond
	maxShortReadWait   = 30 * time.Second
)

// maxChunkFileBytes guards against reading a huge file, or unpacking a
// huge chunk, by mistake; real chunks are about 1 MiB.
const maxChunkFileBytes = 64 << 20
