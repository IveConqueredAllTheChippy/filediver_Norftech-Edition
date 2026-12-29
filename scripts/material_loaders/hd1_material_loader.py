# SPDX-License-Identifier: GPL-3.0-or-later
# Copyright (C) 2026 IveConqueredAllTheChippy
# Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.
"""Materials of the first Helldivers game that glTF can't describe (FORK.md 252): ground that
mixes up to four materials, snow and sand on top of things, water, shields and things that
move. The same as the preview's hd1.frag and hd1_ground.frag, built from Blender's nodes.
extractor/material/hd1.go writes the "hd1_..." extras that this reads."""

from .filediver_material_loader_interface import FilediverMaterialLoaderInterface

from typing import Dict, Optional
import math
import re

import bpy

# the vertex colours, where they aren't a colour (extractor/geometry/hd1_colors.go)
COLOR_DATA = "_HD1_COLOR"


class Nodes:
    """Writes a node tree like a formula. A value is a number, a tuple or a node's output."""

    def __init__(self, tree: bpy.types.NodeTree):
        self.tree = tree
        self.count = 0
        self.fps = max(bpy.context.scene.render.fps, 1)

    def add(self, kind: str, inputs: dict = {}, output=0, **settings):
        node = self.tree.nodes.new(kind)
        node.location = ((self.count // 8) * 220 - 2400, 600 - (self.count % 8) * 260)
        node.hide = kind != "ShaderNodeTexImage"
        self.count += 1
        for name, value in settings.items():
            setattr(node, name, value)
        for name, value in inputs.items():
            self.put(node.inputs[name], value)
        return node.outputs[output]

    def put(self, socket, value):
        if isinstance(value, bpy.types.NodeSocket):
            self.tree.links.new(value, socket)
        elif isinstance(value, (tuple, list)):
            value = tuple(value)
            socket.default_value = value + (1.0,) if socket.type == "RGBA" and len(value) == 3 else value
        elif socket.type == "RGBA":
            socket.default_value = (value, value, value, 1.0)
        elif socket.type == "VECTOR":
            socket.default_value = (value, value, value)
        else:
            socket.default_value = value

    def math(self, operation: str, *values, clamp=False):
        return self.add("ShaderNodeMath", dict(enumerate(values)), operation=operation, use_clamp=clamp)

    def vector(self, operation: str, *values):
        return self.add("ShaderNodeVectorMath", dict(enumerate(values)),
                        output="Value" if operation == "DOT_PRODUCT" else "Vector", operation=operation)

    def mix(self, a, b, amount):
        """Mixes colours without a look at how bright they may be."""
        return self.add("ShaderNodeMixRGB", {"Fac": amount, "Color1": a, "Color2": b}, blend_type="MIX")

    def multiply(self, a, b):
        return self.add("ShaderNodeMixRGB", {"Fac": 1.0, "Color1": a, "Color2": b}, blend_type="MULTIPLY")

    def split(self, vector):
        node = self.add("ShaderNodeSeparateXYZ", {"Vector": vector}).node
        return node.outputs["X"], node.outputs["Y"], node.outputs["Z"]

    def join(self, x, y, z):
        return self.add("ShaderNodeCombineXYZ", {"X": x, "Y": y, "Z": z})

    def drive(self, socket, index: int, expression: str):
        """Lets a number follow the time, "t" in seconds."""
        curve = socket.driver_add("default_value", index) if index >= 0 else socket.driver_add("default_value")
        curve.driver.type = "SCRIPTED"
        curve.driver.expression = re.sub(r"\bt\b", f"(frame/{self.fps})", expression)

    def uv(self, scale=(1.0, 1.0), speed=(0.0, 0.0), steps=(0.0, 0.0)):
        """The texture coordinates times scale. Blender's go up where the game's go down."""
        node = self.add("ShaderNodeMapping", {
            "Vector": self.add("ShaderNodeTexCoord", output="UV"),
            "Location": (0.0, 1.0 - scale[1], 0.0),
            "Scale": (scale[0], scale[1], 1.0),
        }).node
        for i, sign in enumerate((1, -1)):
            if speed[i] == 0.0:
                continue
            move = f"t*{speed[i]:.6g}"
            if steps[0] > 0.0 and steps[1] > 0.0:
                move = f"floor({move}*{steps[i]:.6g})/{steps[i]:.6g}"
            start = node.inputs["Location"].default_value[i]
            self.drive(node.inputs["Location"], i, f"{start:.6g}{'+' if sign > 0 else '-'}{move}")
        return node.outputs["Vector"]

    def world_uv(self, scale):
        """Coordinates that lie flat on the world, seen from above."""
        return self.add("ShaderNodeMapping", {
            "Vector": self.add("ShaderNodeNewGeometry", output="Position"),
            "Scale": (scale[0], -scale[1], 1.0),
        })


class HD1MaterialLoader(FilediverMaterialLoaderInterface):
    def load_material(self, resource_path: str) -> None:
        pass  # built from scratch

    def preprocess_config(self, data, gltf, materialTextures, config):
        _ = data, gltf, materialTextures
        return config

    @classmethod
    def can_configure(cls, config: dict) -> bool:
        return "hd1_shader" in config.get("extras", {})

    @classmethod
    def key(cls) -> str:
        return "HD1"

    def get_material(self, config: dict, index: int) -> Optional[bpy.types.Material]:
        for material in bpy.data.materials:
            if material.get("gltfId") == index and material.get("hd1_shader") is not None:
                return material
        return None

    def add_material(self, config: dict, textures: Dict[str, bpy.types.Image]) -> bpy.types.Material:
        self.extras: dict = config["extras"]
        self.textures = textures
        material = bpy.data.materials.new(f"HD1 {config['name']}")
        material.use_nodes = True
        material.use_fake_user = True
        for name, value in self.extras.items():
            if value not in (None, []) and type(value) != int:
                material[name] = value
        material.node_tree.nodes.clear()
        self.n = Nodes(material.node_tree)

        shader = getattr(self, self.extras["hd1_shader"])(material, config)
        output = material.node_tree.nodes.new("ShaderNodeOutputMaterial")
        output.location = ((self.n.count // 8 + 1) * 220 - 2400, 600)
        material.node_tree.links.new(shader, output.inputs["Surface"])
        material["needsBakeUVs"] = False
        return material

    # --- parts ---

    def setting(self, name: str, default):
        value = self.extras.get(name)
        if not isinstance(value, list) or not all(isinstance(v, (int, float)) for v in value):
            return default
        if isinstance(default, tuple):
            return tuple(value) if len(value) == len(default) else default
        return value[0] if len(value) == 1 else default

    def has(self, name: str) -> bool:
        return isinstance(self.extras.get(name), int) and name in self.textures

    def image(self, name: str, uv, color=False):
        """A texture's colour and opacity."""
        image = self.textures[name]
        image.colorspace_settings.name = "sRGB" if color else "Non-Color"
        image.alpha_mode = "CHANNEL_PACKED"
        node = self.n.add("ShaderNodeTexImage", {"Vector": uv}, image=image, label=name).node
        return node.outputs["Color"], node.outputs["Alpha"]

    def map_uv(self, name: str, scale=(1.0, 1.0)):
        """The coordinates of a map, which some shaders move."""
        n = self.n
        if name not in (self.extras.get("hd1_moves") or []):
            return n.uv(scale)
        turn = self.setting("uv_rotation_speed", 0.0)
        if turn != 0.0:
            pivot = self.setting("uv_rotation_pivot", (0.5, 0.5))
            node = n.add("ShaderNodeVectorRotate", {
                "Vector": n.uv(), "Center": (pivot[0], 1.0 - pivot[1], 0.0),
            }, rotation_type="Z_AXIS").node
            n.drive(node.inputs["Angle"], -1, f"t*{turn:.6g}")
            return node.outputs["Vector"]
        speed = self.setting("uv_speed", (0.0, 0.0))
        return n.uv(scale, (speed[0] * scale[0], speed[1] * scale[1]), self.setting("uv_steps", (0.0, 0.0)))

    def pulse(self):
        """How bright the light is, for things that pulse."""
        amplitude = self.setting("pulse_amplitude", 0.0)
        frequency = self.setting("pulse_frequency", 0.0)
        if amplitude == 0.0 or frequency == 0.0:
            return 1.0
        value = self.n.add("ShaderNodeValue", label="pulse")
        self.n.drive(value, -1, f"1+{amplitude:.6g}*(1+sin(t*{frequency * math.tau:.6g}))")
        return value

    def principled(self, color, normal, glossiness, specular, **more):
        n = self.n
        return n.add("ShaderNodeBsdfPrincipled", {
            "Base Color": color,
            "Roughness": n.math("SUBTRACT", 1.0, glossiness, clamp=True),
            "Specular IOR Level": specular,
            **({} if normal is None else {"Normal": normal}),
            **more,
        })

    def bumps(self, color):
        return self.n.add("ShaderNodeNormalMap", {"Color": color})

    # --- shaders ---

    def ground(self, material, config):
        n = self.n
        mask = n.split(n.add("ShaderNodeAttribute", output="Vector", attribute_name=COLOR_DATA))

        def layer(prefix: str, uv, side: str):
            """The color, height, bumps, glossiness and specular strength of a material."""
            color, height, normal = 0.2, 0.5, (0.5, 0.5, 1.0)
            surface = (self.setting(side + "glossiness", 0.5), self.setting(side + "specular", 0.5), 0.0)
            if self.has(prefix + "diffuse_map"):
                color, height = self.image(prefix + "diffuse_map", uv, True)
            if self.has(prefix + "normal_map"):
                normal, _ = self.image(prefix + "normal_map", uv)
            if self.has(prefix + "material_map"):
                surface, _ = self.image(prefix + "material_map", uv)
            return color, height, normal, surface

        def weight(mask, height, sharpness):
            low = n.math("MULTIPLY", mask, height)
            high = n.math("SUBTRACT", 1.0, n.math("MULTIPLY", n.math("SUBTRACT", 2.0, height), n.math("SUBTRACT", 1.0, mask)))
            is_high = n.math("GREATER_THAN", mask, 0.4999)
            both = n.math("ADD", n.math("MULTIPLY", low, n.math("SUBTRACT", 1.0, is_high)), n.math("MULTIPLY", high, is_high))
            sharp = n.math("MULTIPLY_ADD", both, sharpness, (1.0 - sharpness) * 0.5, clamp=True)
            return n.math("MULTIPLY", sharp, n.math("GREATER_THAN", mask, 0.0))

        scale = self.setting("base_map_scale", (0.0, 0.0))
        # without a scale of its own it lies flat on the world, 20 m wide
        uv = n.uv(scale) if scale != (0.0, 0.0) else n.world_uv((0.05, 0.05))
        color, _, normal, surface = layer("", uv, "")
        below = 0.5
        for i, (prefix, side) in enumerate((("first_blend_", "red_"), ("second_blend_", "green_"), ("third_blend_", "blue_"))):
            if not any(self.has(prefix + slot) for slot in ("diffuse_map", "normal_map", "material_map")):
                continue
            top = layer(prefix, n.uv(self.setting(side + "maps_scale", (1.0, 1.0))), side)
            height = 1.0
            if i == 1:
                height = n.math("ADD", top[1], 0.5)
            elif i == 2:
                height = n.math("ADD", n.math("SUBTRACT", top[1], below), 1.0)
            amount = weight(mask[i], height, self.setting(side + "mask_sharpness", 1.0))
            if i == 1:
                below = n.math("ADD", 0.5, n.math("MULTIPLY", n.math("SUBTRACT", top[1], 0.5), amount))
            color = n.mix(color, top[0], amount)
            normal = n.mix(normal, top[2], amount)
            surface = n.mix(surface, top[3], amount)
        glossiness, specular, _ = n.split(surface)
        return self.principled(color, self.bumps(normal), glossiness, specular)

    def water(self, material, config):
        n = self.n
        waves = None
        if self.has("normal_map"):
            for i in range(2):  # two layers of waves drift over each other
                uv = n.uv(self.setting(f"layer{i}_normal_tile_scale", (1.0, 1.0)),
                          self.setting(f"layer{i}_normal_tile_scroll_speed", (0.0, 0.0)))
                color, _ = self.image("normal_map", uv)
                waves = color if waves is None else n.mix(waves, color, 0.5)
        else:
            waves = (0.5, 0.5, 1.0)
        normal = n.add("ShaderNodeNormalMap", {"Color": waves, "Strength": min(2.0 * self.setting("normal_contrast", 1.0), 10.0)})
        facing, power = self.setting("fresnel_settings", (0.0, 1.0))
        edge = n.math("POWER", n.add("ShaderNodeLayerWeight", {"Blend": 0.5, "Normal": normal}, output="Facing"), power)
        amount = n.math("MULTIPLY_ADD", edge, 1.0 - facing, facing, clamp=True)
        self.see_through(material)
        return self.principled(
            n.mix(self.setting("depth_color", (0.0, 0.0, 0.0)), self.setting("surface_albedo", (0.0, 0.0, 0.0)), amount),
            normal, 0.85, min(self.setting("specular_mask", 1.0), 1.0),
            Alpha=n.math("MULTIPLY_ADD", amount, 0.25, 0.75, clamp=True))

    def projector(self, material, config):
        """A decal. The importer lays the box's mesh on the ground (add_hd1_decals)."""
        color, alpha = self.image("diffuse_map", self.n.uv(), True) if self.has("diffuse_map") else (1.0, 0.0)
        self.see_through(material)
        return self.principled(color, None, 0.1, 0.1,
                               Alpha=self.n.math("MULTIPLY", alpha, self.setting("alpha", 1.0), clamp=True))

    def glow(self, material, config):
        """Light that is added to what is behind: a clear surface that shines."""
        n = self.n
        light, strength = self.setting("diffuse_rgb", (1.0, 1.0, 1.0)), self.setting("intensity", 1.0)
        if self.has("diffuse_map"):
            color, alpha = self.image("diffuse_map", self.map_uv("diffuse_map"), True)
            light = n.multiply(color, light)
            strength = n.math("MULTIPLY", alpha, strength)
        light = n.multiply(light, self.setting("color", (1.0, 1.0, 1.0)))
        if self.extras.get("hd1_vertex_color") == "glow":
            light = n.multiply(light, n.add("ShaderNodeVertexColor"))
        facing, side, power = self.setting("fresnel_params", (1.0, 1.0, 1.0))
        if facing != side:
            edge = n.math("POWER", n.add("ShaderNodeLayerWeight", {"Blend": 0.5}, output="Facing"), power)
            strength = n.math("MULTIPLY", strength, n.math("MULTIPLY_ADD", edge, side - facing, facing))
        strength = n.math("MULTIPLY", strength, self.pulse())
        self.see_through(material)
        clear = n.add("ShaderNodeBsdfTransparent")
        return n.add("ShaderNodeAddShader", {
            0: clear, 1: n.add("ShaderNodeEmission", {"Color": light, "Strength": strength}),
        })

    def surface(self, material, config):
        n = self.n
        blend = self.extras.get("hd1_blend", "opaque")
        color, alpha = self.setting("diffuse_rgb", (1.0, 1.0, 1.0)), 1.0
        tint = self.setting("tint_rgb", (0.5, 0.5, 0.5))
        if self.has("diffuse_map"):
            image, alpha = self.image("diffuse_map", self.map_uv("diffuse_map"), True)
            color = n.multiply(n.multiply(image, color), tuple(2.0 * v for v in tint))
        if self.has("scanline_map"):
            speed = self.setting("scanline_speed", (0.0, 0.0))
            line, amount = self.image("scanline_map", n.uv(self.setting("scanline_size", (1.0, 1.0)), speed), True)
            color = n.multiply(color, n.mix((1.0, 1.0, 1.0), line, n.math("MULTIPLY", amount, self.setting("scanline_intensity", 0.0), clamp=True)))
        elif self.extras.get("hd1_vertex_color") == "tint":
            color = n.multiply(color, n.add("ShaderNodeVertexColor"))

        normal, surface = (0.5, 0.5, 1.0), (1.0, 1.0, 1.0)
        if self.has("normal_map"):
            normal, _ = self.image("normal_map", self.map_uv("normal_map"))
        if self.has("material_map"):
            surface, _ = self.image("material_map", self.map_uv("material_map"))
        elif self.has("specular_map"):
            specular, glossiness = self.image("specular_map", n.uv())
            surface = n.join(glossiness, n.add("ShaderNodeRGBToBW", {"Color": specular}), 0.0)
        surface = n.vector("MULTIPLY", surface, (self.setting("glossiness", 0.5), self.setting("specular", 0.5), 0.0))
        fine = self.setting("detail_uv_scale", (1.0, 1.0))
        if self.has("detail_normal_map"):
            detail, _ = self.image("detail_normal_map", self.map_uv("normal_map", fine))
            normal = n.vector("ADD", normal, n.vector("SUBTRACT", detail, (0.5, 0.5, 1.0)))
        if self.has("detail_material_map"):
            detail, _ = self.image("detail_material_map", n.uv(fine))
            surface = n.vector("MULTIPLY", surface, n.vector("ADD", detail, detail))
        normal = n.add("ShaderNodeNormalMap", {"Color": normal, "Strength": self.setting("normal_intensity", 1.0)})

        if self.has("projected_texture"):  # snow, sand and moss on what faces up
            start, end = self.setting("projected_texture_threshold", (0.0, 1.0))
            sharpness = self.setting("projected_texture_sharpness", 1.0)
            bumpy = self.setting("projected_texture_normal_weight", 0.0)
            smooth = n.add("ShaderNodeNewGeometry", output="Normal")
            facing = n.split(n.vector("NORMALIZE", n.mix(smooth, normal, bumpy)))[2]
            low = n.math("DIVIDE", n.math("SUBTRACT", facing, start), max((1.0 - start) * end, 0.0001), clamp=True)
            size = self.setting("projected_texture_uv_scale", (1.0, 1.0))
            uv = n.world_uv(tuple(1.0 / (v or 1.0) for v in size))
            top, height = self.image("projected_texture", uv, True)
            low2 = n.math("MULTIPLY", n.math("MULTIPLY", low, 2.0), height)
            high2 = n.math("SUBTRACT", 1.0, n.math("MULTIPLY", n.math("MULTIPLY", n.math("SUBTRACT", 1.0, height), 2.0), n.math("SUBTRACT", 1.0, low)))
            is_high = n.math("GREATER_THAN", low, 0.4999)
            both = n.math("ADD", n.math("MULTIPLY", low2, n.math("SUBTRACT", 1.0, is_high)), n.math("MULTIPLY", high2, is_high))
            amount = n.math("MULTIPLY_ADD", both, sharpness, (1.0 - sharpness) * 0.5, clamp=True)
            color = n.mix(color, top, amount)
            up = (0.0, 0.0, 1.0)
            if self.has("projected_normal_map"):
                bump, _ = self.image("projected_normal_map", uv)
                up = n.vector("SUBTRACT", n.vector("ADD", bump, bump), (1.0, 1.0, 1.0))
            normal = n.vector("NORMALIZE", n.mix(normal, up, amount))
            if self.has("projected_material_map"):
                layer, _ = self.image("projected_material_map", uv)
                surface = n.mix(surface, layer, amount)

        glossiness, specular, _ = n.split(surface)
        more = {}
        if blend == "cutout":
            more["Alpha"] = n.math("GREATER_THAN", alpha, 0.5)
            self.see_through(material, True)
        elif blend == "alpha":
            more["Alpha"] = alpha
            self.see_through(material)
        if self.has("self_illumination_map"):
            light, _ = self.image("self_illumination_map", self.map_uv("self_illumination_map"), True)
            more["Emission Color"] = light
            more["Emission Strength"] = n.math("MULTIPLY", self.setting("self_illumination_multiplier", 1.0), self.pulse())
        return self.principled(color, normal, glossiness, specular, **more)

    def see_through(self, material, holes=False):
        if hasattr(material, "surface_render_method"):  # Blender 4.2 and newer
            material.surface_render_method = "DITHERED" if holes else "BLENDED"
        if holes:
            material.use_backface_culling = False
