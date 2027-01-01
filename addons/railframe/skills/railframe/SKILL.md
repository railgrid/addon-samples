---
name: railframe
description: Build deterministic code-first React/TSX motion-graphics videos and stills in Railframe projects, inspect frames via Playwright, and export storyboard, PNG, or MP4 renders.
tags:
  - video
  - motion
  - react
  - storyboard
  - railframe
---

# Railframe Video Studio Skill

Railframe turns an `apps.ai.railgrid.ai` `simple-webapp` Project into a deterministic React/TSX motion-graphics studio with deterministic frame-driven React/TSX APIs.

## Project Structure

Every Railframe VideoProject scaffolds these files in the backing `apps` project:

- `src/Root.tsx`: registers every `<Composition>` and `<Still>` (optionally grouped in `<Folder name="...">`) inside `<RailframeRoot>` (or `<StudioBridge>`).
- `src/main.tsx`: mounts `<Root />` (or uses `registerRoot(Root)`).
- `src/railframe/`: the clean-room deterministic runtime:
  - Structure: `Composition`, `Still`, `Folder`, `registerRoot`, `RailframeRoot`, `StudioBridge`
  - Timing & Context: `useCurrentFrame`, `useVideoConfig`, `useInputProps`, `delayRender`, `continueRender`
  - Layout & Sequencing: `AbsoluteFill`, `Sequence` (with `premountFor` / `postmountFor`), `Series` + `Series.Sequence`
  - Math & Motion: `interpolate`, `interpolateColors`, `spring`, `measureSpring`, `Easing` (`linear`, `ease`, `quad`, `cubic`, `poly`, `sin`, `circle`, `exp`, `elastic`, `bounce`, `back`, `bezier`, `in`, `out`, `inOut`), `random(seed)`
  - Media & Fonts: `staticFile`, `Img`, `Audio` / `AudioTrack` (supports dynamic `volume={(frame) => ...}` and `playbackRate`), `Video` / `OffthreadVideo` (deterministic frame-accurate seek during Playwright capture), `loadGoogleFont`
- `src/compositions/`: React/TSX scene components and styleframe stills.
- `public/`: static images, videos, and audio files referenced via `staticFile("...")`.

## Determinism Rules (Required)

Every frame `N` is rendered independently when Playwright seeks `window.__railframeSeek(N)` (or `window.__RAILFRAME__.seek(N)`) or when the console MP4 exporter steps frame-by-frame:

1. **Drive all motion from `useCurrentFrame()`.** Never use CSS `transition`, CSS `@keyframes`, `requestAnimationFrame`, `setTimeout`, or `Date.now()` for visual animation.
2. **Use `random(seed)` instead of `Math.random()`.** Seeded PRNG guarantees frame `N` looks identical across previews, storyboards, and MP4 exports.
3. **Use `spring({ frame, fps, config })`, `measureSpring({ fps, config })`, `interpolate(...)`, and `interpolateColors(...)`.**
4. **Organize multi-composition projects** with `<Folder name="Marketing">`, `<Composition>`, and `<Still>` (for styleframes, contact sheets, and cover cards).
5. **Sequence scenes cleanly** with `<Sequence from={...} durationInFrames={...} premountFor={...} name="...">` or `<Series>` / `<Series.Sequence durationInFrames={...} name="...">`. Named sequences appear as clickable track bars on the Studio timeline.
6. **Media & fonts:**
   - Load images via `<Img src={staticFile("...")} />` (awaits `img.decode()`).
   - Load video plates via `<OffthreadVideo src={staticFile("shots/clip.mp4")} muted />` or `<Video>` (awaits exact frame seek on every `window.__railframeSeek(N)`).
   - Load Google Fonts via `loadGoogleFont('Archivo', { weights: ['600', '700', '800'] })` (holds `delayRender` until `document.fonts.load` settles).
   - Place `<Audio src={staticFile("audio/track.wav")} startFrom={0} volume={(f) => ...} />` inside compositions or `<Sequence>` blocks. Railframe collects cumulative audio manifests across all stepped frames, fetches audio safely from the API origin, applies volume curves via `OfflineAudioContext`, and encodes AAC alongside H.264.

## Workflow with Railframe MCP Tools

1. **Create a project:** call `create_video_project` with `displayName`, optional `name`, and optional `seedTemplate` (`marketing-demo` or `blank`).
2. **Edit compositions** using the workspace's `apps` file tools (`files-content` / `files-upload`) and sync the dev sandbox (`sync-development`), then call `list_compositions` (or `sync-compositions`) to refresh `status.compositions`.
3. **Inspect visually:** call `capture_frame` with `frame` or `frames: [0, 45, 90, 150]` and optional `format: "jpeg" | "png"` — it returns the actual rendered frame images so you can verify typography, spacing, contrast, and timing.
4. **Capture a storyboard:** call `record_storyboard` (or create a `RenderJob` with `mode: storyboard`) to save evenly spaced keyframes into Postgres.
5. **Export PNG or MP4:** open the VideoProject in Railframe Studio to export lossless PNG stills (**Export PNG**) or H.264 + AAC MP4s (**Export MP4** with Draft / Standard / Master quality presets and Full / In–Out range trimming).
