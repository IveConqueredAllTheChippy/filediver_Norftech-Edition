// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamestats

import (
	"sort"
	"strconv"
	"strings"
	"testing"
)

func TestStatField(t *testing.T) {
	for k, want := range map[string]string{
		"zones.#3.explosion_damage_multiplier":                                        "explosion_damage_multiplier",
		"ProjectileWeaponComponent.rounds_per_minute.y":                               "rounds_per_minute",
		"P.projectile_type>ProjectileType.damage_info_type>DamageInfoType.damage.[2]": "damage",
		"stratagem.cooldown_duration_success":                                         "cooldown_duration_success",
	} {
		if got := StatField(k); got != want {
			t.Errorf("StatField(%q) = %q", k, got)
		}
	}
}

func TestTrend(t *testing.T) {
	desc := map[string]string{"mod.530108754": "Provides #BONUS resistance to explosive damage.",
		"mod.626635789": "Increases melee damage by #BONUS."}
	p := func(key, v string) *Prop {
		pr := &Prop{Key: key, Value: v, Label: desc[key]}
		pr.Num, pr.IsNum = parseNum(v)
		return pr
	}
	for _, c := range []struct {
		group, key, old, now string
		up                   bool
		verdict              int
	}{
		{GroupPrimaries, "W.magazine_capacity", "30", "45", true, 1},
		{GroupStratagems, "stratagem.cooldown_duration_success", "100", "90", false, 1},
		{GroupPrimaries, "W.recoil.drift.vertical_recoil", "10", "12", true, -1},
		{GroupEnemies, "HealthComponent.health", "750", "1000", true, -1},
		{GroupEnemies, "zones.head.explosion_damage_multiplier", "1", "2", true, 1},
		{GroupPrimaries, "W.primary_fire_mode", "1", "2", true, 0},
		{GroupPrimaries, "W.field_1bc", "1", "2", true, 0},
		{GroupPassives, "mod.530108754", "×0.75", "×0.5", false, 1},
		{GroupPassives, "mod.626635789", "×1.4", "×2", true, 1},
	} {
		up, v, ok := Trend(c.group, p(c.key, c.now), c.old)
		if !ok || up != c.up || v != c.verdict {
			t.Errorf("%s %s %s->%s: up %v verdict %d ok %v", c.group, c.key, c.old, c.now, up, v, ok)
		}
	}
	if _, _, ok := Trend(GroupPrimaries, p("W.stationary", "true"), "false"); ok {
		t.Error("bools get no arrow")
	}
}

// Every named numeric stat that ever changes in the shipped history has a polarity entry,
// so no arrow there is grey for want of a decision.
func TestPolarityCoversHistory(t *testing.T) {
	h, err := EmbeddedHistory()
	if err != nil {
		t.Fatal(err)
	}
	missing := map[string]int{}
	for _, hp := range h.Props {
		if Unnamed(&Prop{Key: hp.Key}) || hp.Section == SectionIDs {
			continue // ids and hashes get no arrows
		}
		vals := map[float64]bool{}
		for _, r := range hp.Runs {
			if r.Absent || r.Value == "true" || r.Value == "false" {
				continue
			}
			if f, err := strconv.ParseFloat(strings.TrimLeft(r.Value, "×+"), 64); err == nil {
				vals[f] = true
			}
		}
		if len(vals) < 2 {
			continue
		}
		f := StatField(hp.Key)
		if strings.HasPrefix(hp.Key, "mod.") {
			f = hp.Key + " " + hp.Label
			if strings.HasPrefix(hp.Label, "Modifier ") {
				continue // a passive modifier the game gives no description for
			}
		}
		if pol, _ := PolarityOf(hp.Key, hp.Label); pol == PolarityUnknown {
			missing[f]++
		}
	}
	var keys []string
	for k := range missing {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) > 0 {
		t.Errorf("%d changing stats without a polarity: %v", len(keys), keys)
	}
}
