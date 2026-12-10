# Forge

Forge is an experimental native Windows x64 3D scene editor written in Go.

## Download

The Windows build is published through [GitHub Releases](https://github.com/monsteri24/Game-Forge/releases). Download Forge.exe from the release assets when available and open it directly on Windows. The [Actions page](https://github.com/monsteri24/Game-Forge/actions) shows the build and publishing status.

## Features

- Perspective 3D viewport with orbit, pan and zoom
- Explorer and inspector, cube/sphere/plane primitives
- Move, rotate, scale, duplicate, delete
- Keyframe timeline and animation preview
- Script source editor, undo/redo and local JSON projects

## Build from source

With Go 1.23 installed, run the following in a Windows terminal from the repository root:

```
go build -trimpath -ldflags="-s -w -H=windowsgui" -o Forge.exe native/main.go
```

The previous browser prototype remains in index.html for reference. It is not the native application. Native and browser project formats differ.

## Limitations

This is a prototype. Script execution, actual physics simulation, mesh editing and an AI assistant are not included. Native Windows runtime testing has not been performed.
