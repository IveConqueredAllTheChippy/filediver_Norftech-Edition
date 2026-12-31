from .filediver_material_loader_interface import FilediverMaterialLoaderInterface

from typing import Dict, Optional

from bpy.types import (
    BlendData,
    Material,
    ShaderNodeTexImage,
)
import bpy

class SkinMaterialLoader(FilediverMaterialLoaderInterface):
    material: Material = None

    def load_material(self, resource_path: str) -> None:
        if f"HD2 {self.key()}" not in bpy.data.materials:
            with bpy.data.libraries.load(str(resource_path / "Helldivers2 Shader v1.0.5.blend")) as (shader_blend, our_blend):
                our_blend: BlendData # not actually but they share member names 
                shader_blend: BlendData
                our_blend.materials = shader_blend.materials
        self.material = bpy.data.materials[f"HD2 {self.key()}"]
        self.material.use_fake_user = True

    def add_material(self, config: dict, textures: Dict[str, bpy.types.Image]) -> bpy.types.Material:
        object_mat = self.material.copy()
        object_mat.name = f"HD2 {self.key()} " + config["name"]

        print("    Applying textures")
        config_nodes: Dict[str, ShaderNodeTexImage] = object_mat.node_tree.nodes
        for usage, image in textures.items():
            image.colorspace_settings.name = "Non-Color"
            match usage:
                case "color_roughness":
                    config_nodes["Image Texture"].image = image
                case "normal_specular_ao":
                    config_nodes["Image Texture.001"].image = image
        print("    Finalizing material")
        # fork (FORK.md 273): the picture holds one face (this used to pick one of five at random)
        config_nodes["Value"].outputs[0].default_value = 0.0
        config_nodes["Mapping"].inputs["Location"].default_value = (0.0, 0.0, 0.0)
        config_nodes["Mapping"].inputs["Scale"].default_value = (1.0, 1.0, 1.0)
        self.add_skin_settings(object_mat, config["extras"])

        object_mat["needsBakeUVs"] = True
        return object_mat

    def add_skin_settings(self, material: bpy.types.Material, extras: dict) -> None:
        """fork (FORK.md 273): alpha is a position between two roughness settings, and light spreads below skin"""
        def setting(name: str, fallback: float) -> float:
            value = extras.get(name)
            return float(value[0]) if value else fallback

        nodes, links = material.node_tree.nodes, material.node_tree.links
        bsdf, colour = nodes["Principled BSDF"], nodes["Image Texture"]
        spread = nodes.new("ShaderNodeMapRange")
        spread.name = spread.label = "Roughness range"
        spread.location = (bsdf.location.x - 220, bsdf.location.y - 260)
        spread.inputs["To Min"].default_value = setting("min_roughness", 0.0)
        spread.inputs["To Max"].default_value = setting("max_roughness", 1.0)
        links.new(colour.outputs["Alpha"], spread.inputs["Value"])
        links.new(spread.outputs["Result"], bsdf.inputs["Roughness"])
        bsdf.inputs["Subsurface Weight"].default_value = 0.15
        bsdf.inputs["Subsurface Radius"].default_value = (1.0, 0.4, 0.3)
        bsdf.inputs["Subsurface Scale"].default_value = 0.005

    def preprocess_config(self, data, gltf, materialTextures, config):
        _ = data
        _ = gltf
        _ = materialTextures
        return config

    @classmethod
    def can_configure(cls, config: dict) -> bool:
        return "color_roughness" in config["extras"] and "normal_specular_ao" in config["extras"]

    @classmethod
    def key(cls) -> str:
        return "Skin"

    def get_material(self, config: dict, index: int) -> Optional[bpy.types.Material]:
        key = f"HD2 {self.key()} " + config["name"]
        i = 1
        while key in bpy.data.materials and bpy.data.materials[key]["gltfId"] != index:
            key = f"HD2 {self.key()} " + config["name"] + f".{i:03d}"
            i += 1
        if key in bpy.data.materials:
            return bpy.data.materials[key]
        return None