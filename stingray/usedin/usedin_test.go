// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy

package usedin

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"testing"

	"github.com/xypwn/filediver/stingray"
)

func TestVideoLinks(t *testing.T) {
	ls := VideoLinks()
	if len(ls) < 20 {
		t.Fatalf("got %d rows", len(ls))
	}
	var hw *VideoLink
	for i := range ls {
		if ls[i].Video == "content/videos/ship/ad_fl_hardwork_a" {
			hw = &ls[i]
		}
	}
	if hw == nil {
		t.Fatal("hardwork row missing")
	}
	// research note: thin(base name) is the table's video id
	if hw.VideoThin != 0x28d1d861 {
		t.Errorf("thin = %#x", hw.VideoThin)
	}
	if hw.Line != 1155808605 || len(hw.Events) != 1 || hw.Events[0] != 0x860adc17 {
		t.Errorf("row = %+v", *hw)
	}
	bank := stingray.FileID{Name: stingray.Sum("content/audio/us/cutscenes"), Type: stingray.Sum("wwise_bank")}
	if n := len(VideoLinksOf(bank)); n < 10 {
		t.Errorf("cutscenes bank: %d videos", n)
	}
	vid := stingray.FileID{Name: stingray.Sum("content/videos/ship/ad_fl_hardwork_a"), Type: stingray.Sum("bk2")}
	if n := len(VideoLinksOf(vid)); n != 1 {
		t.Errorf("hardwork video: %d rows", n)
	}
}

func TestScanAndSave(t *testing.T) {
	target := stingray.FileID{Name: stingray.Hash{Value: 0x1122334455667788}, Type: stingray.Sum("unit")}
	data := map[stingray.FileID][]byte{}
	a := stingray.FileID{Name: stingray.Hash{Value: 1}, Type: stingray.Sum("entity")}
	b := stingray.FileID{Name: stingray.Hash{Value: 2}, Type: stingray.Sum("entity")}
	var buf bytes.Buffer
	buf.Write([]byte{0, 0, 0})
	binary.Write(&buf, binary.LittleEndian, target.Name.Value)
	binary.Write(&buf, binary.LittleEndian, target.Name.Value)
	data[a] = buf.Bytes()
	data[b] = []byte("nothing here at all")
	read := func(id stingray.FileID) ([]byte, error) {
		if d, ok := data[id]; ok {
			return d, nil
		}
		return nil, errors.New("missing")
	}
	hits, err := Scan(context.Background(), []stingray.FileID{a, b, target}, read, nil, 0, target.Name.Value, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != a || hits[0].Count != 2 || hits[0].Offsets[0] != 3 {
		t.Fatalf("hits = %+v", hits)
	}

	idx := &Index{Users: map[stingray.FileID][]Use{target: {{By: a, Kind: KindPlacedUnit, Count: 3, Detail: 7}}}, Read: 1, Fingerprint: 42}
	var out bytes.Buffer
	if err := idx.Save(&out); err != nil {
		t.Fatal(err)
	}
	back, err := Load(&out)
	if err != nil {
		t.Fatal(err)
	}
	if u := back.UsersOf(target); len(u) != 1 || u[0].Count != 3 || back.Fingerprint != 42 {
		t.Fatalf("round trip: %+v", back)
	}
	var nilIdx *Index
	if nilIdx.UsersOf(target) != nil {
		t.Fatal("nil index")
	}
}
