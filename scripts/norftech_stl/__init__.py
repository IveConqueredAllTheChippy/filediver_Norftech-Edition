# SPDX-License-Identifier: GPL-3.0-or-later
# Copyright (C) 2026 IveConqueredAllTheChippy
"""Blender add-on: File > Export > 3D print (.stl).

Hands the scene as .glb to the small program norftech-stl (in bin), which does the work and is the
same one that Filediver has inside. See FORK.md 287.
"""

bl_info = {
    "name": "Norftech 3D Print Export",
    "author": "IveConqueredAllTheChippy",
    "version": (0, 1, 0),
    "blender": (4, 0, 0),
    "location": "File > Export > 3D print (.stl), or the 3D Print tab beside the view (N)",
    "description": "Detailed, closed STL files, ready for a 3D printer",
    "category": "Import-Export",
}

import json
import os
import shutil
import struct
import subprocess
import sys
import tempfile

import bpy
from bpy.props import BoolProperty, EnumProperty, FloatProperty, StringProperty
from bpy_extras.io_utils import ExportHelper


def program():
    name = "norftech-stl.exe" if sys.platform == "win32" else "norftech-stl"
    return os.path.join(os.path.dirname(os.path.abspath(__file__)), "bin", name)


class FinestLevels:
    """Shows every object as finely as it would be rendered, and puts everything back afterwards."""

    def __init__(self, context):
        self.context = context
        self.old = []

    def set(self, thing, name, value):
        old = getattr(thing, name)
        if old == value:
            return
        try:
            setattr(thing, name, value)
        except (AttributeError, RuntimeError):
            return  # linked from another file
        self.old.append((thing, name, old))

    def __enter__(self):
        self.set(self.context.scene.render, "use_simplify", False)
        for o in self.context.scene.objects:
            for m in o.modifiers:
                if m.type in {"SUBSURF", "MULTIRES"}:
                    self.set(m, "levels", max(m.levels, m.render_levels))

    def __exit__(self, *_):
        for thing, name, value in reversed(self.old):
            setattr(thing, name, value)


def write_glb(context, path, selected):
    wanted = {
        "filepath": path,
        "export_format": "GLB",
        "use_selection": selected,
        "use_visible": not selected,
        "export_apply": True,
        "export_yup": True,
        "export_animations": False,
        "export_rest_position_armature": False,  # the pose as it is now
        "export_materials": "EXPORT",
        "export_cameras": False,
        "export_lights": False,
        "export_extras": False,
        "export_morph": False,
    }
    known = bpy.ops.export_scene.gltf.get_rna_type().properties.keys()
    with FinestLevels(context):
        bpy.ops.export_scene.gltf(**{k: v for k, v in wanted.items() if k in known})


def has_relief(path):
    """Is there a normal map in the file?"""
    with open(path, "rb") as f:
        head = f.read(20)
        doc = json.loads(f.read(struct.unpack("<I", head[12:16])[0]))
    return any("normalTexture" in m for m in doc.get("materials", []))


class EXPORT_OT_norftech_stl(bpy.types.Operator, ExportHelper):
    """Save a detailed, closed STL file, ready for a 3D printer"""

    bl_idname = "export_mesh.norftech_stl"
    bl_label = "Export 3D print"
    bl_options = {"PRESET"}

    filename_ext = ".stl"
    filter_glob: StringProperty(default="*.stl", options={"HIDDEN"})

    what: EnumProperty(
        name="Export",
        items=[
            ("VISIBLE", "Everything you see", "All visible objects become one print"),
            ("SELECTED", "Only what is selected", "The selected objects become one print"),
        ],
    )
    size: FloatProperty(
        name="Size (mm)", description="Longest side of the print in millimetres", default=150, min=10, max=2000, precision=0
    )
    real: BoolProperty(name="Life size", description="1 metre in Blender becomes 1 metre of print", default=False)
    relief: FloatProperty(
        name="Fine detail",
        description="How deep the detail drawn in the textures becomes: 1 as drawn, 2 twice as deep, 0 none",
        default=1, min=0, max=5,
    )

    _timer = None

    def draw(self, _context):
        col = self.layout.column()
        col.prop(self, "what", text="")
        row = col.row()
        row.enabled = not self.real
        row.prop(self, "size")
        col.prop(self, "real")
        col.prop(self, "relief")

    def execute(self, context):
        exe = program()
        if not os.path.isfile(exe):
            self.report({"ERROR"}, "The program norftech-stl is missing from the add-on. Install the zip again; if it "
                        "happens again, your virus scanner may have removed it")
            return {"CANCELLED"}
        if self.what == "SELECTED" and not context.selected_objects:
            self.report({"ERROR"}, "Nothing is selected")
            return {"CANCELLED"}
        if context.mode != "OBJECT":
            bpy.ops.object.mode_set(mode="OBJECT")
        self.folder = tempfile.mkdtemp(prefix="norftech-stl-")
        glb = os.path.join(self.folder, "model.glb")
        try:
            write_glb(context, glb, self.what == "SELECTED")
            self.drawn = has_relief(glb)
            if os.name != "nt" and not os.access(exe, os.X_OK):
                os.chmod(exe, 0o755)
            command = [exe, "-json", "-o", bpy.path.abspath(self.filepath), "-size", str(self.size),
                       "-relief", str(self.relief or -1)]
            if self.real:
                command.append("-real")
            self.answer = open(os.path.join(self.folder, "answer.json"), "w+b")
            self.work = subprocess.Popen(command + [glb], stdout=self.answer, stderr=subprocess.STDOUT,
                                         stdin=subprocess.DEVNULL, creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0))
        except (OSError, RuntimeError) as e:
            self.clean(context)
            self.report({"ERROR"}, f"It didn't work: {e}")
            return {"CANCELLED"}
        if bpy.app.background or context.window is None:
            self.work.wait()
            return self.finish(context)
        self._timer = context.window_manager.event_timer_add(0.2, window=context.window)
        context.window_manager.modal_handler_add(self)
        context.window.cursor_modal_set("WAIT")
        context.workspace.status_text_set("Making the 3D print file, this takes up to a minute. Esc stops it")
        return {"RUNNING_MODAL"}

    def modal(self, context, event):
        if event.type == "ESC":
            self.work.kill()
            self.work.wait()
            self.clean(context)
            self.report({"WARNING"}, "Stopped, no 3D print file was made")
            return {"CANCELLED"}
        if event.type == "TIMER" and self.work.poll() is not None:
            return self.finish(context)
        return {"RUNNING_MODAL"}

    def finish(self, context):
        self.answer.seek(0)
        text = self.answer.read().decode("utf-8", "replace").strip()
        self.clean(context)
        try:
            r = json.loads(text)
        except ValueError:
            r = {"ok": False, "error": text[-300:] or "the program stopped early"}
        if not r["ok"]:
            self.report({"ERROR"}, "It didn't work: " + r["error"])
            return {"CANCELLED"}
        for n in r.get("notes", []):
            self.report({"WARNING"}, n)
        if r["parts"] > 1:
            self.report({"WARNING"}, f"The print has {r['parts']} parts that don't touch each other")
        if not self.drawn and self.relief:
            self.report({"WARNING"}, "No normal maps found, so only the shapes themselves were made finer")
        self.report({"INFO"}, "Saved {}: {:.0f} x {:.0f} x {:.0f} mm".format(os.path.basename(self.filepath), *r["size_mm"]))
        return {"FINISHED"}

    def clean(self, context):
        if self._timer:
            context.window_manager.event_timer_remove(self._timer)
            self._timer = None
            context.window.cursor_modal_restore()
            context.workspace.status_text_set(None)
        if getattr(self, "answer", None):
            self.answer.close()
        shutil.rmtree(self.folder, ignore_errors=True)


class VIEW3D_PT_norftech_stl(bpy.types.Panel):
    bl_label = "3D Print"
    bl_space_type = "VIEW_3D"
    bl_region_type = "UI"
    bl_category = "3D Print"

    def draw(self, _context):
        self.layout.operator_context = "INVOKE_DEFAULT"
        self.layout.operator(EXPORT_OT_norftech_stl.bl_idname, text="Save for 3D printer", icon="EXPORT")


def menu(self, _context):
    self.layout.operator(EXPORT_OT_norftech_stl.bl_idname, text="3D print, detailed (.stl)")


classes = (EXPORT_OT_norftech_stl, VIEW3D_PT_norftech_stl)


def register():
    for c in classes:
        bpy.utils.register_class(c)
    bpy.types.TOPBAR_MT_file_export.append(menu)


def unregister():
    bpy.types.TOPBAR_MT_file_export.remove(menu)
    for c in reversed(classes):
        bpy.utils.unregister_class(c)
