// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamestats

// Armour, armour passives, the Helldiver and enemies.

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/xypwn/filediver/dltables"
	"github.com/xypwn/filediver/stingray"
)

// ---------------------------------------------------------------------------- armour

func (r *reader) armour() []*Item {
	var out []*Item
	passives := map[string]string{} // passive enum value -> its name
	if nodes, err := r.b.Decode("generated_customization_passive_bonuses.dl_bin"); err == nil {
		for _, n := range nodes {
			if it := r.passive(n); it != nil {
				passives[n.Child("passive_bonus").Text] = it.Name
				out = append(out, it)
			}
		}
	}
	nodes, err := r.b.Decode("generated_customization_armor_sets.dl_bin")
	if err != nil {
		return out
	}
	seen := map[string]bool{}
	for row, k := range nodes {
		id, name := k.Child("id"), r.textOf(k.Child("name_cased"))
		if id == nil || name == "" {
			continue
		}
		key := fmt.Sprintf("armour:%d", id.Uint())
		if seen[key] {
			continue
		}
		seen[key] = true
		typ := shortEnum(k.Child("type").Text)
		it := &Item{Key: key, Group: GroupArmour, Sub: humanize(typ), Name: name}
		add := func(k2, label, v string) { it.add(Prop{Section: KeyStats, Key: k2, Label: label, Value: v}) }
		// Weight: the armour pieces' (they agree; a cape or helmet may say Light)
		weight := ""
		for _, bt := range k.Path("body_types").Children {
			for _, p := range bt.Path("pieces").Children {
				if strings.HasSuffix(p.Child("type").Text, "_Armor") && weight == "" {
					weight = shortEnum(p.Child("weight").Text)
				}
			}
		}
		if weight != "" {
			add("weight", "Weight", weight)
		}
		add("rarity", "Rarity", shortEnum(k.Child("rarity").Text))
		if pb := k.Child("passive_bonus"); pb != nil && pb.Text != "" {
			v := passives[pb.Text]
			if v == "" {
				v = shortEnum(pb.Text)
			}
			add("passive", "Passive", v)
		}
		if d := r.textOf(k.Child("desc")); d != "" {
			it.add(Prop{Section: "Description", Key: "description", Label: "Description", Value: d})
		}
		r.tableIDs(it, "generated_customization_armor_sets.dl_bin", row)
		r.ids(it, "", "armor_set", k, 0)
		out = append(out, it)
	}
	return out
}

func (r *reader) passive(n *dltables.Node) *Item {
	name := r.textOf(n.Child("name_loc"))
	if name == "" {
		return nil
	}
	it := &Item{Key: "passive:" + name, Group: GroupPassives, Name: name}
	if strings.Contains(n.Child("passive_bonus").Text, "_Armor_") {
		it.Sub = "Armour"
	}
	for _, m := range n.Path("modifiers").Children {
		id := m.Child("modifier_id")
		if id == nil {
			continue
		}
		label := r.textOf(m.Child("desc_loc"))
		if label == "" {
			label = fmt.Sprintf("Modifier %d", id.Uint())
		}
		v := m.Child("value")
		p := Prop{Section: KeyStats, Key: fmt.Sprintf("mod.%d", id.Uint()), Label: label}
		if v != nil {
			p.Value, p.Num, p.IsNum = v.Text, v.Num, v.IsNum
			switch shortEnum(m.Child("modifier_type").Text) {
			case "Multiply":
				p.Value = "×" + v.Text
			case "Add":
				p.Value = "+" + v.Text
			}
		}
		it.add(p)
	}
	r.flatten(it, "Stat modifiers", "stat_modifiers", n.Child("stat_modifiers"), 0, "")
	r.tableIDs(it, "generated_customization_passive_bonuses.dl_bin", -1)
	r.ids(it, "", "passive", n, 0)
	return it
}

// ---------------------------------------------------------------------------- Helldiver

var helldiverEntity = stingray.Sum("content/fac_helldivers/cha_avatar/avatar_helldiver").Value

// Components read for enemies: health, movement and what they attack with. Gore, status
// effect receivers and the like are large and say little.
var enemyComponents = regexp.MustCompile(`^(Motion|ProjectileWeapon|BeamWeapon|ArcWeapon|SprayWeapon|MeleeAttack|WeaponData|WeaponMagazine|WeaponHeat|WeaponCharge|Explosive|DamageZoneShield|Shield|Trample|OverlapDamage|Woundable|Turret|Vehicle|SeekingMissile|Jumppack)Component$`)

// Components read for the Helldiver.
var helldiverComponents = regexp.MustCompile(`^(Avatar|Danger|Drownable|Drown|Motion|Woundable|Stamina|MeleeAttack|Inventory|Melee|Throwing|Stim|Healing|Fall|FallDamage|Ragdoll)Component$`)

func (r *reader) helldiver() []*Item {
	if !r.ents.Has(helldiverEntity, "HealthComponent") && !r.ents.Has(helldiverEntity, "AvatarComponent") {
		return nil
	}
	it := &Item{Key: "helldiver", Group: GroupHelldiver, Name: "Helldiver"}
	r.creatureSections(it, helldiverEntity, helldiverComponents)
	r.entityIDs(it, helldiverEntity)
	return []*Item{it}
}

// ---------------------------------------------------------------------------- enemies

var factions = []struct{ prefix, name string }{
	{"content/fac_bugs/", "Terminids"},
	{"content/fac_cyborgs/", "Automatons"},
	{"content/fac_illuminate/", "Illuminate"},
}

func (r *reader) enemies() []*Item {
	if r.names == nil {
		return nil
	}
	var out []*Item
	for _, res := range r.ents.With("HealthComponent") {
		path := r.names(res)
		faction := ""
		for _, f := range factions {
			if strings.HasPrefix(path, f.prefix) {
				faction = f.name
			}
		}
		if faction == "" || r.ents.Has(res, "LoadoutEntryComponent") {
			continue
		}
		name := ""
		if enc := r.comp(res, "EncyclopediaEntryComponent"); enc != nil {
			name = r.textOf(enc.Child("loc_name"))
		}
		base := path[strings.LastIndexByte(path, '/')+1:]
		if name == "" {
			name = humanize(base)
		} else if !strings.EqualFold(strings.ReplaceAll(name, " ", "_"), base) {
			name += " (" + base + ")" // variants share the encyclopedia name
		}
		it := &Item{Key: fmt.Sprintf("entity:%016x", res), Group: GroupEnemies, Sub: faction, Name: name}
		r.creatureSections(it, res, enemyComponents)
		r.entityIDs(it, res)
		out = append(out, it)
	}
	return out
}

// creatureSections lists a creature's health (with its body zones) first, then the
// components that match keep.
func (r *reader) creatureSections(it *Item, res uint64, keep *regexp.Regexp) {
	if hc := r.comp(res, "HealthComponent"); hc != nil {
		r.healthKey(it, hc)
		r.flatten(it, "Health", "HealthComponent", shallow(hc), 0, "")
		r.zones(it, hc)
	}
	var names []string
	for _, idx := range r.ents.Components[res] {
		if ct := r.ents.ByIndex[idx]; ct != nil {
			names = append(names, ct.Name)
		}
	}
	for _, name := range names {
		if name == "HealthComponent" || name == "LoadoutEntryComponent" {
			continue
		}
		if !keep.MatchString(name) {
			continue
		}
		c := r.comp(res, name)
		if c == nil {
			continue
		}
		r.flatten(it, humanizeComponent(name), name, c, 0, "")
	}
}

func (r *reader) healthKey(it *Item, hc *dltables.Node) {
	for _, k := range []struct{ path, label string }{
		{"health", "Health"},
		{"constitution", "Constitution"},
		{"default_damageable_zone_info.armor", "Armour (default zone)"},
		{"unit_size", "Size"},
	} {
		if v := hc.Path(k.path); v != nil && v.Text != "" {
			p := leafProp(KeyStats, "health."+k.path, k.label, v)
			if k.path == "unit_size" {
				p.Value = shortEnum(p.Value)
			}
			it.add(p)
		}
	}
}

// zones lists the body zones that have health or armour: a few fields each.
func (r *reader) zones(it *Item, hc *dltables.Node) {
	z := hc.Child("damageable_zones")
	if z == nil {
		return
	}
	fields := []struct{ name, label string }{
		{"health", "health"}, {"constitution", "constitution"}, {"armor", "armour"},
		{"damage_multiplier", "damage multiplier"}, {"projectile_durable_resistance", "durable resistance"},
		{"explosion_damage_multiplier", "explosion damage (x)"}, {"affects_main_health", "share to main health"},
		{"causes_death_on_death", "kills on death"},
	}
	for i, zone := range z.Children {
		if zone.Child("health") == nil { // later builds wrap each zone's info with its actors
			for _, c := range zone.Children {
				if c.Kind == dltables.KindStruct && c.Child("health") != nil {
					zone = c
					break
				}
			}
		}
		h := zone.Child("health")
		if h == nil || (h.Num == 0 && zone.Child("armor") != nil && zone.Child("armor").Num == 0) {
			continue
		}
		label := ""
		if n := zone.Child("zone_name"); n != nil && n.Text != "" && n.Text != "0" {
			label = n.Text
		}
		key := label
		if key == "" {
			key = fmt.Sprintf("#%d", i+1)
			label = "Zone " + key
		}
		label = humanize(label)
		for _, f := range fields {
			if v := zone.Child(f.name); v != nil {
				it.add(leafProp("Body zones", "zones."+key+"."+f.name, label+" › "+f.label, v))
			}
		}
	}
}
