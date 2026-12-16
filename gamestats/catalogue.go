// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package gamestats turns a build's settings tables (package dltables) into a readable
// catalogue: stratagems, primaries, secondaries, support weapons, throwables and backpacks,
// each with its stats in named sections, the damage chain (projectile, beam, arc, explosion,
// damage row, status effects) followed for it. A catalogue flattens to rows keyed by item and
// field, which is what the shipped history of past builds and the build diff compare.
package gamestats

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/xypwn/filediver/dltables"
)

// Group names, in display order.
const (
	GroupStratagems = "Stratagems"
	GroupPrimaries  = "Primaries"
	GroupSidearms   = "Secondaries"
	GroupSupport    = "Support weapons"
	GroupThrowables = "Throwables"
	GroupBackpacks  = "Backpacks"
	GroupOther      = "Other gear"
	GroupArmour     = "Armour"
	GroupPassives   = "Armour passives"
	GroupHelldiver  = "Helldiver"
	GroupEnemies    = "Enemies"
	// GroupVideos (videos.go): what the ship's screens play.
)

// Groups lists the groups in display order.
var Groups = []string{GroupStratagems, GroupPrimaries, GroupSidearms, GroupSupport, GroupThrowables, GroupBackpacks, GroupOther,
	GroupArmour, GroupPassives, GroupHelldiver, GroupEnemies, GroupVideos}

// KeyStats is the section of an item's headline stats.
const KeyStats = "Key stats"

// Prop is one stat of an item.
type Prop struct {
	Section string // e.g. "Key stats", "Damage: projectile", "WeaponMagazineComponent"
	Key     string // stable key inside the item, e.g. "WeaponMagazineComponent.magazine_capacity"
	Label   string // human label
	Value   string
	Num     float64
	IsNum   bool
	Comment string // the game's own comment on the field, if known
	Guessed bool   // field name carried over across a layout change
}

// Item is one stratagem, weapon, throwable or backpack.
type Item struct {
	Key   string // stable across builds: "stratagem:<type>", "entity:<hash>"
	Group string
	Sub   string // stratagem category, weapon class
	Name  string
	Props []Prop
	seen  map[string]bool
}

// Catalogue is one build's items.
type Catalogue struct {
	Build string
	Items []*Item
}

// Text resolves localization ids (nil: ids stay numbers).
type Text func(id uint32) string

// Names resolves resource hashes to names (nil: hex).
type Names func(h uint64) string

type reader struct {
	b     *dltables.Build
	ents  *dltables.Entities
	text  Text
	names Names
	// settings rows by enum type name and value: "ProjectileType" -> value -> row
	rows map[string]map[uint64]*dltables.Node
	// weapon customization items by id
	attach map[uint32]*dltables.Node
	// current entity's default attachments (add_path resources), set per item
	extra []uint64
	// payload entity -> the stratagem that calls it in (ids.go)
	calledBy map[uint64]string
}

// Read builds the catalogue of a build.
func Read(b *dltables.Build, label string, text Text, names Names) (*Catalogue, error) {
	r := &reader{b: b, text: text, names: names, rows: map[string]map[uint64]*dltables.Node{}, calledBy: map[uint64]string{}}
	ents, err := b.Entities()
	if err != nil {
		return nil, fmt.Errorf("entities: %w", err)
	}
	r.ents = ents
	for _, t := range []struct{ table, enum string }{
		{"generated_projectile_settings.dl_bin", "ProjectileType"},
		{"generated_damage_settings.dl_bin", "DamageInfoType"},
		{"generated_explosion_settings.dl_bin", "ExplosionType"},
		{"generated_beam_settings.dl_bin", "BeamType"},
		{"generated_arc_settings.dl_bin", "ArcType"},
		{"generated_status_effect_settings.dl_bin", "StatusEffectType"},
	} {
		r.indexRows(t.table, t.enum)
	}
	r.attach = map[uint32]*dltables.Node{}
	if nodes, err := b.Decode("generated_weapon_customization_settings.dl_bin"); err == nil {
		for _, n := range nodes {
			for _, row := range n.Child("items").Children {
				if id := row.Child("id"); id != nil {
					r.attach[uint32(id.Uint())] = row
				}
			}
		}
	}
	c := &Catalogue{Build: label}
	c.Items = append(c.Items, r.stratagems()...)
	c.Items = append(c.Items, r.loadout()...)
	c.Items = append(c.Items, r.armour()...)
	c.Items = append(c.Items, r.helldiver()...)
	c.Items = append(c.Items, r.enemies()...)
	c.Items = append(c.Items, r.videos()...)
	rekeyStratagems(c.Items)
	SortItems(c.Items)
	return c, nil
}

// SortItems orders items by group, sub-group and name.
// rekeyStratagems keys stratagems by their name. Their table key is the
// StratagemType enum value, whose names are only known for 2024 builds: later
// builds number the values, and new stratagems shift the numbers, so the enum
// would match different stratagems across patches.
func rekeyStratagems(items []*Item) {
	count := map[string]int{}
	for _, it := range items {
		if it.Group == GroupStratagems && it.Name != "" {
			count[it.Name]++
		}
	}
	used := map[string]bool{}
	for _, it := range items {
		used[it.Key] = true
	}
	for _, it := range items {
		if it.Group != GroupStratagems || it.Name == "" || strings.HasPrefix(it.Key, "stratagem:name:") {
			continue
		}
		k := "stratagem:name:" + it.Name
		if count[it.Name] > 1 { // variants sharing a name: tell them apart by their code
			for _, p := range it.Props {
				if p.Section == KeyStats && p.Key == "code" {
					k += " [" + p.Value + "]"
				}
			}
		}
		if used[k] {
			continue
		}
		used[k] = true
		it.Key = k
	}
}

func SortItems(items []*Item) {
	sort.SliceStable(items, func(i, j int) bool {
		gi, gj := groupIndex(items[i].Group), groupIndex(items[j].Group)
		if gi != gj {
			return gi < gj
		}
		if items[i].Sub != items[j].Sub {
			return items[i].Sub < items[j].Sub
		}
		if a, b := strings.ToLower(items[i].Name), strings.ToLower(items[j].Name); a != b {
			return a < b
		}
		return items[i].Key < items[j].Key
	})
}

func groupIndex(g string) int {
	for i, x := range Groups {
		if x == g {
			return i
		}
	}
	return len(Groups)
}

// indexRows indexes a settings table's items[] by their "type" enum value.
func (r *reader) indexRows(table, enum string) {
	nodes, err := r.b.Decode(table)
	if err != nil {
		return
	}
	m := map[uint64]*dltables.Node{}
	for _, n := range nodes {
		items := n.Child("items")
		if items == nil {
			continue
		}
		for _, row := range items.Children {
			t := row.Child("type")
			if t == nil || !t.IsNum {
				continue
			}
			if _, dup := m[uint64(t.Num)]; !dup {
				m[uint64(t.Num)] = row
			}
		}
	}
	r.rows[enum] = m
}

func (r *reader) textOf(n *dltables.Node) string {
	if n == nil || r.text == nil {
		return ""
	}
	id := uint32(n.Uint())
	if id == 0 {
		return ""
	}
	return strings.TrimSpace(r.text(id))
}

func (r *reader) hashName(h uint64) string {
	if r.names != nil {
		if s := r.names(h); s != "" {
			return s
		}
	}
	return fmt.Sprintf("0x%016x", h)
}

// ---------------------------------------------------------------------------- stratagems

func (r *reader) stratagems() []*Item {
	nodes, err := r.b.Decode("generated_stratagem_settings.dl_bin")
	if err != nil {
		return nil
	}
	var out []*Item
	seen := map[string]bool{}
	for _, n := range nodes {
		items := n.Child("items")
		if items == nil {
			continue
		}
		for row, s := range items.Children {
			typ := s.Child("type")
			key := "stratagem:" + typ.Text
			if typ == nil || typ.Text == "" || seen[key] {
				continue
			}
			seen[key] = true
			it := &Item{Key: key, Group: GroupStratagems}
			it.Name = r.textOf(s.Child("name_cased"))
			if it.Name == "" {
				it.Name = s.Child("debug_name").Text
			}
			if it.Name == "" {
				it.Name = strings.TrimPrefix(typ.Text, "StratagemType_")
			}
			it.Sub = stratagemSub(s)
			var arrows []string
			for _, a := range s.Child("button_combination").Children {
				arrows = append(arrows, arrow(a.Text))
			}
			it.add(Prop{Section: KeyStats, Key: "code", Label: "Code", Value: strings.Join(arrows, " ")})
			for _, k := range []struct{ path, label string }{
				{"cooldown_duration_success", "Cooldown (s)"},
				{"spawn_time", "Call-in time (s)"},
				{"uses", "Uses"},
				{"cost", "Cost"},
				{"max_in_loadout", "Max in loadout"},
			} {
				if v := s.Path(k.path); v != nil {
					p := leafProp(KeyStats, k.path, k.label, v)
					if k.path == "uses" && v.Uint() == 0xffffffff {
						p.Value, p.Num = "unlimited", -1
					}
					it.add(p)
				}
			}
			if d := r.textOf(s.Child("description")); d != "" {
				it.add(Prop{Section: "Description", Key: "description", Label: "Description", Value: d})
			}
			r.flatten(it, "Stratagem", "stratagem", s, 0, "")
			// What the stratagem calls in.
			for i, p := range s.Path("payload").Children {
				h := p.Uint()
				if h == 0 {
					continue
				}
				r.entitySections(it, fmt.Sprintf("Payload %d", i+1), h)
				if r.calledBy[h] == "" {
					r.calledBy[h] = it.Name
				}
			}
			r.tableIDs(it, "generated_stratagem_settings.dl_bin", row)
			r.ids(it, "", "stratagem", s, 0)
			out = append(out, it)
		}
	}
	return out
}

func arrow(s string) string {
	switch {
	case strings.HasSuffix(s, "_Up"):
		return "↑"
	case strings.HasSuffix(s, "_Down"):
		return "↓"
	case strings.HasSuffix(s, "_Left"):
		return "←"
	case strings.HasSuffix(s, "_Right"):
		return "→"
	}
	return "?"
}

func stratagemSub(s *dltables.Node) string {
	f := s.Child("info_flags")
	on := func(n string) bool { c := f.Child(n); return c != nil && c.Text == "true" }
	switch {
	case on("support_weapon"):
		return "Support weapon"
	case on("backpack"):
		return "Backpack"
	case on("vehicle"):
		return "Vehicle"
	case on("orbital"):
		return "Orbital"
	case on("aerial"):
		return "Eagle"
	case on("turret"):
		return "Sentry / emplacement"
	}
	cat := s.Child("category")
	if cat != nil && cat.Text != "" {
		return humanize(strings.TrimPrefix(cat.Text, "StratagemCategoryType_"))
	}
	return "Other"
}

// ---------------------------------------------------------------------------- loadout

func (r *reader) loadout() []*Item {
	var out []*Item
	for _, res := range r.ents.With("LoadoutEntryComponent") {
		le := r.ents.Component(res, "LoadoutEntryComponent")
		typ := le.Child("type").Text
		group := loadoutGroup(typ)
		it := &Item{Key: fmt.Sprintf("entity:%016x", res), Group: group}
		it.Name = r.entityName(res)
		r.extra = nil
		r.attachments(it, res)
		if eq := r.comp(res, "EquipmentComponent"); eq != nil {
			if t := eq.Child("equipment_type"); t != nil {
				it.Sub = humanize(strings.TrimPrefix(t.Text, "EquipmentType_"))
			}
		}
		r.keyStats(it, res)
		r.entitySections(it, "", res)
		r.entityIDs(it, res)
		r.extra = nil
		out = append(out, it)
	}
	return out
}

// comp returns an entity's component with its deltas and, for the item being read, its
// default attachments' deltas.
func (r *reader) comp(res uint64, name string) *dltables.Node {
	return r.ents.ComponentWith(res, name, r.extra)
}

// attachments lists a weapon's default attachments and takes their deltas into its stats
// (an ammo type or a magazine is what sets many weapons' projectile and capacity).
func (r *reader) attachments(it *Item, res uint64) {
	wc := r.ents.Component(res, "WeaponCustomizationComponent")
	if wc == nil {
		return
	}
	for _, d := range wc.Path("default_customizations").Children {
		slot, id := d.Child("slot"), d.Child("customization")
		if slot == nil || id == nil || id.Uint() == 0 {
			continue
		}
		row := r.attach[uint32(id.Uint())]
		name := fmt.Sprintf("%d", id.Uint())
		if row != nil {
			if t := r.textOf(row.Child("name_cased")); t != "" {
				name = t
			} else if dn := row.Child("debug_name"); dn != nil && dn.Text != "" {
				name = dn.Text
			}
			if ap := row.Child("add_path"); ap != nil && ap.Uint() != 0 {
				r.extra = append(r.extra, ap.Uint())
			}
		}
		sl := humanize(strings.TrimPrefix(slot.Text, "WeaponCustomizationSlot_"))
		it.add(Prop{Section: "Default attachments", Key: "attachment." + sl, Label: sl, Value: name})
	}
}

func (r *reader) entityName(res uint64) string {
	if enc := r.comp(res, "EncyclopediaEntryComponent"); enc != nil {
		if s := r.textOf(enc.Child("loc_name")); s != "" {
			return s
		}
	}
	n := r.hashName(res)
	if i := strings.LastIndexByte(n, '/'); i >= 0 {
		n = n[i+1:]
	}
	return n
}

// keyStats puts the stats players compare first, where the weapon has them.
func (r *reader) keyStats(it *Item, res uint64) {
	add := func(comp, path, label string) *dltables.Node {
		c := r.comp(res, comp)
		v := c.Path(path)
		if v == nil || v.Kind != dltables.KindLeaf {
			return nil
		}
		it.add(leafProp(KeyStats, comp+"."+path, label, v))
		return v
	}
	if pw := r.comp(res, "ProjectileWeaponComponent"); pw != nil {
		if pt := pw.Child("projectile_type"); pt != nil {
			if proj := r.rows["ProjectileType"][pt.Uint()]; proj != nil {
				if dmg := r.rows["DamageInfoType"][proj.Child("damage_info_type").Uint()]; dmg != nil {
					r.damageKey(it, dmg)
				}
				if n := proj.Child("num_projectiles"); n != nil && n.Float() > 1 {
					it.add(leafProp(KeyStats, "projectiles_per_shot", "Projectiles per shot", n))
				}
			}
		}
		add("ProjectileWeaponComponent", "rounds_per_minute.y", "Rounds per minute")
	}
	add("WeaponMagazineComponent", "magazine_capacity", "Magazine capacity")
	add("WeaponMagazineComponent", "magazines", "Magazines (spawn)")
	add("WeaponMagazineComponent", "magazines_max", "Magazines (max)")
	add("WeaponReloadComponent", "duration", "Reload time (s)")
	add("WeaponDataComponent", "ergonomics", "Ergonomics")
	add("WeaponDataComponent", "recoil_info.horizontal_recoil", "Horizontal recoil")
	add("WeaponDataComponent", "recoil_info.vertical_recoil", "Vertical recoil")
	add("WeaponDataComponent", "spread_info.horizontal", "Horizontal spread")
	add("WeaponDataComponent", "spread_info.vertical", "Vertical spread")
	add("ThrowableComponent", "max_carry", "Carried")
}

func (r *reader) damageKey(it *Item, dmg *dltables.Node) {
	set := func(path, label string) {
		if v := dmg.Path(path); v != nil {
			it.add(leafProp(KeyStats, "damage."+path, label, v))
		}
	}
	set("damage.[0]", "Damage")
	set("damage.[1]", "Durable damage")
	set("armor_penetration_per_angle.[0]", "Armour penetration")
	set("demolition_strength", "Demolition")
	set("force_strength", "Stagger")
	set("force_impulse", "Push")
	set("element_type", "Element")
}

// ---------------------------------------------------------------------------- components

// Components worth showing, in order; others follow alphabetically.
var componentOrder = []string{"EncyclopediaEntryComponent", "LoadoutEntryComponent", "ProjectileWeaponComponent",
	"BeamWeaponComponent", "ArcWeaponComponent", "SprayWeaponComponent", "WeaponMagazineComponent",
	"WeaponRoundsComponent", "WeaponReloadComponent", "WeaponChargeComponent", "WeaponHeatComponent",
	"WeaponWindUpComponent", "WeaponDataComponent", "MeleeAttackComponent", "ThrowableComponent",
	"ExplosiveComponent", "BombardmentComponent", "EagleComponent", "TurretComponent", "HealthComponent",
	"ShieldComponent", "JumppackComponent", "DepositComponent", "HellpodRackComponent", "VehicleComponent",
	"MountComponent", "EquipmentComponent", "SeekingMissileComponent"}

// Components that hold no stats a player would read.
var skipComponents = regexp.MustCompile(`^(Animation|Audio|Visibility|LocalUnit|Tag|Foley|Effect|Footstep|Ragdoll|Noise|Spottable|Character|UnitCustomization|MaterialSwap|MaterialVariables|Attachable|Interactable|Ability|Physics|Collision|Behavior|Sensor|Hit|Corpse|Hellpod$|HellpodPayload|Wieldable|WeaponWielder|WeaponCustomization|WeaponFlashlight|WeaponLaser|Unit|Avatar|Danger|Encyclopedia)`)

// Components read for a stratagem's payload (what it calls in); the rest is plumbing.
var payloadComponents = regexp.MustCompile(`^(Bombardment|Eagle|EagleSpawner|Turret|ProjectileWeapon|BeamWeapon|ArcWeapon|SprayWeapon|WeaponData|WeaponMagazine|WeaponRounds|WeaponReload|WeaponCharge|WeaponHeat|WeaponWindUp|Health|Explosive|Mine|Minefield|MineSpawner|Thrower|Deposit|Jumppack|Recharge|Shield|DamageZoneShield|HellpodRack|Vehicle|VehicleMotion|Mount|SeekingMissile|OrbitalAbility|Displacement|Throwable|MeleeAttack|StratagemFiresupport|Prospector|Detector)Component$`)

// Components whose nested lists are per-zone detail (hit zones etc.): only their own fields.
var shallowComponents = map[string]bool{"HealthComponent": true, "VehicleComponent": true, "ShieldComponent": true}

func (r *reader) entitySections(it *Item, prefix string, res uint64) {
	if prefix != "" {
		// A payload that is itself a loadout item (support weapon, backpack) is listed there.
		if le := r.ents.Component(res, "LoadoutEntryComponent"); le != nil {
			it.add(Prop{Section: prefix, Key: strings.ToLower(strings.ReplaceAll(prefix, " ", "")) + ".entity", Label: "Calls in",
				Value: r.entityName(res) + " (see " + loadoutGroup(le.Child("type").Text) + ")"})
			return
		}
	}
	var names []string
	for _, idx := range r.ents.Components[res] {
		if ct := r.ents.ByIndex[idx]; ct != nil {
			names = append(names, ct.Name)
		}
	}
	if len(names) == 0 { // entity without settings: still try the tables that know it
		for name := range r.ents.ByName {
			if r.ents.Has(res, name) {
				names = append(names, name)
			}
		}
	}
	rank := func(n string) int {
		for i, x := range componentOrder {
			if x == n {
				return i
			}
		}
		return len(componentOrder)
	}
	sort.Slice(names, func(i, j int) bool {
		ri, rj := rank(names[i]), rank(names[j])
		if ri != rj {
			return ri < rj
		}
		return names[i] < names[j]
	})
	pre := ""
	keyPre := ""
	if prefix != "" {
		pre = prefix + ": "
		keyPre = strings.ToLower(strings.ReplaceAll(prefix, " ", "")) + "."
		it.add(Prop{Section: prefix, Key: keyPre + "entity", Label: "Entity", Value: r.entityName(res) + " (" + r.hashName(res) + ")"})
	}
	for _, name := range names {
		if prefix != "" && !payloadComponents.MatchString(name) {
			continue
		}
		if skipComponents.MatchString(name) && rank(name) == len(componentOrder) {
			continue
		}
		c := r.comp(res, name)
		if c == nil {
			continue
		}
		if shallowComponents[name] {
			c = shallow(c)
		}
		r.flatten(it, pre+humanizeComponent(name), keyPre+name, c, 0, "")
	}
}

// shallow keeps a struct's own leaves and small fixed structs (vectors), not its lists.
func shallow(n *dltables.Node) *dltables.Node {
	cp := *n
	cp.Children = nil
	for _, c := range n.Children {
		if c.Kind == dltables.KindArray || (c.Kind == dltables.KindStruct && len(c.Children) > 4) {
			continue
		}
		cp.Children = append(cp.Children, c)
	}
	return &cp
}

func loadoutGroup(t string) string {
	switch {
	case strings.HasSuffix(t, "PrimaryWeapon"):
		return GroupPrimaries
	case strings.HasSuffix(t, "SidearmWeapon"):
		return GroupSidearms
	case strings.HasSuffix(t, "SupportWeapon"):
		return GroupSupport
	case strings.HasSuffix(t, "ThrowableWeapon"):
		return GroupThrowables
	case strings.HasSuffix(t, "Backpack"):
		return GroupBackpacks
	}
	return GroupOther
}

func humanizeComponent(n string) string {
	return humanize(strings.TrimSuffix(n, "Component"))
}

// Fields that hold no stats (audio, animation, effects, nodes, icons).
var noise = regexp.MustCompile(`(?i)(^name_upper$|^name_cased$|^short_name$|^description$|^name$|^video_id$|^id$|audio|wwise|_vo($|_)|^vo_|anim|particle|effect_path|_effect$|sound|shake|decal|icon|material|_node|node_|^nodes?$|crosshair|camera|hud|widget|video|fluff|loading_loc|_loc$|loc_name|_event|^event|light|_ui_|^ui_|debug|script|preset|shading|foley|_unit_path|unit_path$|^unit$|_scale$|_offset$|rotation|color|colour|lut|texture|mesh)`)

var noiseTags = map[string]bool{"wwise": true, "particles": true, "material": true, "camera_shake": true, "unit": true, "string": true}

// flatten adds every leaf of n as a prop, following damage chains for enum links.
type link struct {
	section, key string
	c            *dltables.Node
	depth        int
}

// flatten adds every leaf of n; linked settings rows (projectile, damage, ...) follow after
// the whole section.
func (r *reader) flatten(it *Item, section, key string, n *dltables.Node, depth int, labelPre string) {
	var pend []link
	r.flattenInto(it, section, key, n, depth, labelPre, &pend)
	for len(pend) > 0 {
		l := pend[0]
		pend = pend[1:]
		r.follow(it, l.section, l.key, l.c, l.depth, &pend)
	}
}

func (r *reader) flattenInto(it *Item, section, key string, n *dltables.Node, depth int, labelPre string, pend *[]link) {
	if n == nil || depth > 6 {
		return
	}
	for _, c := range n.Children {
		m := c.Member
		if m != nil && (noiseTags[m.Tag()] || noise.MatchString(m.Name)) {
			continue
		}
		if c.Member == nil && n.Kind != dltables.KindArray {
			continue
		}
		ck := key + "." + c.Name
		switch c.Kind {
		case dltables.KindLeaf:
			if c.Text == "(out of range)" || c.Text == "(unknown type)" {
				continue
			}
			p := leafProp(section, ck, labelPre+labelOf(n, c), c)
			if m != nil {
				p.Comment = strings.TrimSpace(strings.TrimPrefix(m.Comment, "["+m.Tag()+"]"))
			}
			p.Guessed = c.NameGuessed
			if c.TypeName != "" && strings.HasPrefix(p.Value, c.TypeName+"_") {
				p.Value = strings.TrimPrefix(p.Value, c.TypeName+"_")
			}
			it.add(p)
			*pend = append(*pend, link{section, ck, c, depth})
		default:
			// Skip arrays of nothing but zero / None.
			if c.Kind == dltables.KindArray && allEmpty(c) {
				continue
			}
			r.flattenInto(it, section, ck, c, depth+1, labelPre+labelOf(n, c)+" › ", pend)
		}
	}
}

func allEmpty(n *dltables.Node) bool {
	if n.Kind == dltables.KindLeaf {
		return n.Text == "0" || n.Text == "false" || strings.HasSuffix(n.Text, "_None") || n.Text == ""
	}
	for _, c := range n.Children {
		if !allEmpty(c) {
			return false
		}
	}
	return true
}

// follow links enum values to their settings rows: projectile -> damage, explosion, ...
func (r *reader) follow(it *Item, section, key string, c *dltables.Node, depth int, pend *[]link) {
	if !c.IsNum || depth > 4 || (c.Member != nil && c.Member.Name == "type") {
		return
	}
	for _, enum := range []string{"ProjectileType", "DamageInfoType", "ExplosionType", "BeamType", "ArcType", "StatusEffectType"} {
		if c.TypeName != enum {
			continue
		}
		row := r.rows[enum][c.Uint()]
		if row == nil || strings.HasSuffix(c.Text, "_None") {
			return
		}
		what := strings.TrimSuffix(enum, "Type")
		if enum == "DamageInfoType" {
			what = "Damage"
		}
		r.flattenInto(it, section+" › "+humanize(what)+": "+shortEnum(c.Text), key+">"+enum, row, depth+1, "", pend)
		return
	}
}

func shortEnum(s string) string {
	if i := strings.IndexByte(s, '_'); i >= 0 {
		return s[i+1:]
	}
	return s
}

func labelOf(parent, c *dltables.Node) string {
	if c.Member == nil { // array element: [2] -> 3
		i, err := strconv.Atoi(strings.Trim(c.Name, "[]"))
		if err == nil {
			return "#" + strconv.Itoa(i+1)
		}
		return c.Name
	}
	return humanize(c.Name)
}

func leafProp(section, key, label string, v *dltables.Node) Prop {
	return Prop{Section: section, Key: key, Label: label, Value: v.Text, Num: v.Num, IsNum: v.IsNum}
}

func (it *Item) add(p Prop) {
	if it.seen == nil {
		it.seen = map[string]bool{}
	}
	id := StatID(p.Section, p.Key)
	if it.seen[id] { // first one wins
		return
	}
	it.seen[id] = true
	it.Props = append(it.Props, p)
}

// humanize turns snake_case and CamelCase into "Sentence case".
func humanize(s string) string {
	s = strings.ReplaceAll(s, "_", " ")
	var b strings.Builder
	prev := rune(0)
	for i, ch := range s {
		if i > 0 && unicode.IsUpper(ch) && unicode.IsLower(prev) {
			b.WriteByte(' ')
		}
		b.WriteRune(ch)
		prev = ch
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	if out == "" {
		return s
	}
	r := []rune(out)
	r[0] = unicode.ToUpper(r[0])
	low := strings.ToLower(string(r[1:]))
	return string(r[0]) + low
}
