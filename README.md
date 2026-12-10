# Forge

Forge is an experimental 3D game-development editor.

## Getting started

Download this repository and open `index.html` in a modern desktop browser (Edge, Chrome or Firefox). No dependencies, server or installation are required.

## Version 0.1.0

- Perspective 3D viewport with orbit, pan and zoom.
- Explorer: create cubes, spheres and planes; select, duplicate and delete objects.
- Inspector: edit position, rotation, scale, color, name and anchor metadata.
- Animator: a 10-second timeline with transform keyframes and linear interpolation.
- Scripting panel: store source text on objects, with Lua, Python, C#, C and C++ language labels.
- Undo/redo, local JSON project export and import.
- Dark editor UI.

## Controls

| Key / action | Function |
| --- | --- |
| Drag viewport | Orbit |
| Shift + drag | Pan |
| Mouse wheel | Zoom |
| E / R / T | Move / rotate / scale tool |
| Drag object with tool active | Transform |
| Ctrl+D | Duplicate |
| Delete | Delete selected |
| Ctrl+Z / Ctrl+Y | Undo / redo |
| Ctrl+S | Export project |
| Escape | Select mode |

To animate: select an object, set its transform and add a key at time 0. Move the timeline to another time, edit the transform, then add a second key. Play to preview interpolation.

## Current limitations

This is a browser-based prototype, not a full native game engine. The renderer uses Canvas 2D with 3D projection and approximate depth sorting. The scripting panel stores source text but does not execute it. Anchor is metadata, not simulated physics. Mesh editing, extrusion, game runtime, terminal commands, native executable packaging and AI assistant are not included. No browser runtime test has been completed yet.

