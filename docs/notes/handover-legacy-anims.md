# Handover: legacy animation preservation (2026-12-15)

## Where it is
- Work folder: `C:\hd2-archive-work\tools\filediver\branches\2026-12-15_legacy-anims`.
- Repo `fd`, branch **legacy-anims**, cut from fork `main` (`ecd853b`), because `batch-2026-12-15`
  (`995959f`) was neither on GitHub nor in any local clone. Nothing pushed. `legacy-anims.bundle` holds
  the commits (`ecd853b..legacy-anims`). FORK.md item **89** may need renumbering against the 85-88 batch.
- Test zip: `filediver-legacyanims-test1.zip` (GUI exe, TEST-STEPS.txt, legacyanim.exe, before/after
  shots). sha256 `3b1b9669644c3186557cba09f837e4aa9d4f814285d83c323e0c67ca0ce70063`.
- Reports: `reports\` (legacyanim runs per unit and build, `scan-<build>.txt`), renders in `renders\`,
  old-vs-new comparison in `regress\<build>\result.tsv` (+ pngs), `regress.sh` reruns it.

## The two units
- `0x5052ec6a928ccf1a` = `content/fac_helldivers/hellpod/ammo_rack/ammo_rack` (resupply pod).
- `0xb52beaae4f85c391` = `content/fac_helldivers/hellpod/weapon_rack/weapon_rack` (support weapon pod).
- **Cross-reference:** they share no file (no bones, state machine, geometry or material in common).
  They share bone names (rack, front/rear_shield, shield_lock_01..08) because they were rigged from the
  same pod template. The weapon rack shares its geometry group with `weapon_rack_wreck`.
- Their clips did not change from launch to 2026-12-08 (same sizes, same track fit). The clips were never
  broken: Filediver played them wrong.

## Causes (both in the preview, not in the data)
1. **Bone matrix slot clash** (ammo rack). Clip track i drives the node named by .bones entry i, and that
   node's matrix goes to slot i. A node the .bones file does not list kept its *node index* as its slot,
   which can be another node's .bones index. Both wrote the same matrix; the last one visited won, and the
   mesh followed the wrong bone. The ammo rack's .bones lists 19 bones the unit no longer has (arms, tubes:
   cut from the rig before launch), so 25 of its 47 nodes were off the list and 12 slots clashed.
   Fix: `unit.SkinSlots` gives such nodes slots after the last .bones index; the mesh loader
   (`stingray/unit/unit.go`), the player (`AnimationPreview.SampleMesh`) and the skeleton overlay use it.
2. **Skeleton map 0 for geometry-group meshes** (weapon rack). `geoUnitMeshInfos` left
   `SkeletonMapIdx` at 0. From 2024-03-06 the weapon rack's main mesh is on map 0, so it worked; in
   2024-02-08 and 2024-02-12 it is on map 3, so its vertices took another LOD's bones. Fix: take the map the
   unit's own mesh table gives that mesh name (the glTF exporter already does). This is the "engine
   change" Angelo suspected: the exporter tool reordered skeleton maps between 2024-02-12 and 2024-03-06.

Checked and ruled out: bind matrices are in mesh space in every build tried (`legacyanim` "skeleton map"
lines), node rest poses are identical across builds, the clips fit the rest pose (rotations included).

## Heuristics for old builds (what `legacyanim -scan` flags)
- `skinned-clashes`: a slot shared by a skinned node and another node under the old mapping. Fixed for all
  units by SkinSlots. 2024-02-08: 296 of 360 animated units flagged, 2026-12-08: 478 of 573; most clashes
  were harmless because the nodes had the same pose.
- `geo-meshes-off-map0`: geometry-group units whose meshes are not on map 0. Fixed by the lookup.
- Old vs new renders (`regress.sh`, first clip at 0.5 s, 40 sampled units per build): 2024-02-08, 4 units
  changed and all 4 look right now (mechanic, cargo worker, wall claw, cyborg MG); 2026-12-08, 0 changed.

## Unrot and export (planned, not done)
- glTF export maps clip tracks to nodes by bone name and meshes to skeleton maps by mesh name, so it should
  already be right for these units. Not checked in Blender yet: export ammo_rack and weapon_rack from
  2024-02-08 with their state machines and play deploy there. First step of the next pass.
- "Play in new game versions": the two racks' clips are byte-identical up to 2026-12-08 and the units only
  gained nodes, so nothing needs remapping for them. For units whose rig did change, the plan is a
  retarget step: map old tracks to new nodes by name, re-express each key in the new parent space using
  both builds' rest poses, drop tracks for bones that are gone, and write a new .animation (or glTF) for
  the new .bones order. `legacyanim -unit X -clip Y` against both builds shows which tracks need it.
- Writing .animation files back for the game is out of scope here (offline only; no game files touched).

## Tests
- `go test ./stingray/... ./cmd/filediver-gui/widgets/previews/`: ok (new `TestSkinSlots`).
- gridharness renders as above. GUI exe built (static, windowsgui); Angelo has not tested it.

## Open
- Angelo's GUI test (TEST-STEPS.txt) and his list of more units.
- Track names in the animation curve panel: a node missing from .bones still labels track = its node
  index (cosmetic, untouched).
