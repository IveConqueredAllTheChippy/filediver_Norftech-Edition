// note - this file is meant to be included in vertex shaders, not to be used standalone
// hence the missing #version directive

// fork: the studio light rig (key, fill, rim), set relative to the camera so the model is
// always lit from the front-left. World-space directions, worked out on the CPU once per
// frame from the view (MaterialManager.SetStudioLightView) rather than per vertex.
layout(shared, binding = 12) uniform StudioLightBlock {
    vec3 key_dir;
    vec3 fill_dir;
    vec3 rim_dir;
};
