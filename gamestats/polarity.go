// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamestats

import (
	"bufio"
	_ "embed"
	"strconv"
	"strings"
	"sync"
)

// polarity.tsv: for every named stat that changes in the shipped history, which way is
// better for whoever owns it, with the game's own description of the field as the reason.
//
//go:embed data/polarity.tsv
var polarityTSV string

// Polarity tells which way a stat is better for its owner.
type Polarity int8

const (
	PolarityUnknown Polarity = iota // not listed: changed, but no better or worse
	MoreIsBetter
	LessIsBetter
	Neutral // listed as neither better nor worse (fire mode, position...)
)

type polarityEntry struct {
	p      Polarity
	reason string
}

var (
	polarityOnce sync.Once
	polarities   map[string]polarityEntry
)

func loadPolarities() {
	polarities = map[string]polarityEntry{}
	sc := bufio.NewScanner(strings.NewReader(polarityTSV))
	for sc.Scan() {
		line := sc.Text()
		if line == "" || line[0] == '#' {
			continue
		}
		f := strings.SplitN(line, "\t", 3)
		if len(f) < 2 {
			continue
		}
		e := polarityEntry{}
		switch f[1] {
		case "+":
			e.p = MoreIsBetter
		case "-":
			e.p = LessIsBetter
		case "=":
			e.p = Neutral
		default:
			continue
		}
		if len(f) > 2 {
			e.reason = f[2]
		}
		polarities[f[0]] = e
	}
}

// StatField returns the field a stat key ends in, without list indexes, zone numbers and
// vector parts: "zones.#3.explosion_damage_multiplier" -> "explosion_damage_multiplier",
// "ProjectileWeaponComponent.rounds_per_minute.y" -> "rounds_per_minute".
func StatField(key string) string {
	if i := strings.LastIndexByte(key, '>'); i >= 0 {
		key = key[i+1:]
	}
	segs := strings.Split(key, ".")
	for i := len(segs) - 1; i >= 0; i-- {
		s := segs[i]
		switch {
		case s == "" || s == "x" || s == "y" || s == "z" || s == "w":
			continue
		case strings.HasPrefix(s, "[") || strings.HasPrefix(s, "#"):
			continue
		}
		if _, err := strconv.Atoi(s); err == nil {
			continue
		}
		return s
	}
	return key
}

// PolarityOf returns the polarity of a stat and the reason for it. Armour passive modifiers
// ("mod.<id>") are read from the game's own description of the passive: "resistance",
// "reduces", "less" mean less is better, "increases", "higher", "more" that more is.
func PolarityOf(key, label string) (Polarity, string) {
	if strings.HasPrefix(key, "mod.") {
		return describedPolarity(label)
	}
	polarityOnce.Do(loadPolarities)
	e, ok := polarities[StatField(key)]
	if !ok {
		return PolarityUnknown, ""
	}
	return e.p, e.reason
}

func describedPolarity(desc string) (Polarity, string) {
	d := strings.ToLower(desc)
	// The first word that tells a direction decides ("increases ergonomics to reduce drag").
	first := func(words ...string) int {
		best := -1
		for _, w := range words {
			if i := strings.Index(d, w); i >= 0 && (best < 0 || i < best) {
				best = i
			}
		}
		return best
	}
	less := first("resistance", "reduce", "less ", "lower")
	more := first("increase", "higher", "more ", "faster", "extra")
	switch {
	case less >= 0 && (more < 0 || less < more):
		return LessIsBetter, "the passive's description: " + desc
	case more >= 0:
		return MoreIsBetter, "the passive's description: " + desc
	}
	return PolarityUnknown, ""
}

// Trend tells how a numeric stat moved from old to the prop's value: up or down, and
// whether that is better (+1), worse (-1) or neither/unknown (0) for the player. Enemy stats
// count the other way round: what is better for an enemy is worse for the player.
func Trend(group string, p *Prop, old string) (up bool, verdict int, ok bool) {
	o, err := strconv.ParseFloat(strings.TrimLeft(old, "×+"), 64)
	if err != nil { // text, and true/false: no arrow
		return
	}
	n := p.Num
	if !p.IsNum || p.Value == "true" || p.Value == "false" {
		if n, err = strconv.ParseFloat(strings.TrimLeft(p.Value, "×+"), 64); err != nil {
			return
		}
	}
	if n == o {
		return false, 0, false
	}
	up = n > o
	switch pol, _ := PolarityOf(p.Key, p.Label); pol {
	case MoreIsBetter:
		verdict = 1
	case LessIsBetter:
		verdict = -1
	default:
		return up, 0, true
	}
	if !up {
		verdict = -verdict
	}
	if group == GroupEnemies {
		verdict = -verdict
	}
	return up, verdict, true
}
