# AI Short Drama Template & Pipeline Upgrade: Fixed Total Duration, Multi-Segment Continuity & Character Consistency

Date: 2026-12-20
Status: Approved (Option A)

## 1. Problem & Goals
AI video generation models produce short clips of 1–15s per call, whereas a vertical short drama episode typically requires a fixed target total duration of 2–3 minutes (120–180s). The existing `ai_short_drama` template and `internal/media` pipeline had three gaps:
1. No target total duration (`target_duration`) or single-clip duration window (`clip_duration_range`) input; prompts hardcoded 60–90s / 6–10 shots and dropped any shot duration >15s.
2. No clip-to-clip continuity mechanism: shots rendered independently in `i2v` mode, and `FFmpegAssembleDrama` concatenated raw segments without duration reconciliation or scene-switch transitions, leading to audio/video drift and jarring cuts across 15–30 clips.
3. Character consistency anchors (`hair_and_face`, `costume`, `distinctive_features`, `negative_prompt`) were dropped when parsing `cast_design.json`, and neither same-scene previous keyframes nor character anchors were propagated through video generation.

## 2. Architecture (Option A: Scene-Group Tail-Frame Chaining)

### 2.1 Duration Budget & Shot Splitting
- `n1` (`InputSchema`) adds:
  - `target_duration` (default `"150s"`, accepts `"2m"`, `"2.5m"`, `"3m"`, `"2:30"`, `"180s"`, `"120"`)
  - `clip_duration_range` (default `"5-10s"`, clamped strictly to `[1s, 15s]`)
  - `continuity_mode` (default `"tail_chain"`, options: `"tail_chain"`, `"flf2v"`, `"fast_parallel"`)
- `NormalizeWorkflow` automatically appends these three schema fields to existing saved `ai_short_drama` workflows without overwriting user-customized nodes.
- `DramaStoryboard` records `TargetDurationSec`, `ClipMinSec`, `ClipMaxSec`, `ContinuityStrategy`, `PlannedDurationSec`, and `ActualDurationSec`.
- `ReconcileStoryboardDurations(sb, targetSec, clipMin, clipMax, strategy)`:
  1. Assigns `SceneGroup` and `ContinuityMode` (`chain_tail`, `cut_same_scene`, `scene_switch`) when absent.
  2. Automatically splits any shot with `DurationSec > clipMax` into sequential `chain_tail` sub-shots (`shot_XXa`, `shot_XXb`, ...) within `[clipMin, clipMax]`, partitioning dialogue cleanly.
  3. Reconciles cumulative duration to `targetSec` (±8–10%): adjusts shot durations inside `[clipMin, clipMax]` and, when a storyboard is still significantly under target, inserts continuous reaction/establishing `chain_tail` beats within existing scenes.

### 2.2 Multi-Segment Video Continuity (Scene-Group Tail Chaining)
- `ShotSpec` adds `SceneGroup`, `ContinuityMode`, `WardrobeState`, `LightingAnchor`, `EndFramePrompt`, `TailFramePath`, and `ActualDurSec`.
- **Keyframes (`n8`)**: Grouped by `SceneGroup` — parallel across distinct scene groups, sequential inside each scene group so shot `i` receives locked character sheets + scene concept sheet + previous same-scene keyframe for lighting/composition/axis continuity.
- **Video Clips (`n10`)**: Grouped by `SceneGroup` — parallel across scene groups (concurrency 2), sequential inside each scene group. When shot `i` has `ContinuityMode == "chain_tail"` (and strategy != `"fast_parallel"`) and shot `i-1` produced a valid clip:
  - `FFmpegExtractLastFrame` extracts the exact last frame of `shot[i-1].VideoClipPath` to `assets/tail_frames/<prevID>_tail.png`.
  - Passes that tail frame as `FirstFrame` and `shot[i].KeyframePath` as `LastFrame` (mode `flf2v`), preserving seamless motion continuity.
- **Cascading QA Reroll**: `DramaPipeline.InvalidateForReroll(shotIDs)` automatically invalidates downstream `chain_tail` shots in the same `SceneGroup` whenever an upstream shot is rerolled.

### 2.3 Full-Chain Character Consistency
- `CharacterAsset` preserves `HairAndFace`, `Costume`, `DistinctiveFeatures`, `NegativePrompt`, and `ColorHex` alongside `AppearancePrompt`, `WardrobeVariants`, `SelectedRefPath`, and `Seed`.
- Both `GenerateKeyframesWithCast` (`n8`) and `RunVideoClipsStage` (`n10`) propagate locked character reference sheet paths, scene concept ref, `AnchorSummary()`, `WardrobeState`, `LightingAnchor`, `NegativePrompt`, and `Seed`.

### 2.4 Drift-Free FFmpeg Long-Video Assembly (`n13`) & QA (`n11`)
- `FFmpegAssembleDrama` probes every clip's actual duration with `ffprobe` and aligns each segment strictly to its target duration:
  - Trim cleanly if longer than target.
  - Gentle `setpts` tempo stretch (`<= 1.11x`) if slightly shorter (`>= 90%` of target).
  - `tpad=stop_mode=clone` hold if shorter than `90%` of target.
- Uses frame-accurate cuts on `chain_tail` boundaries and optional smooth `xfade` (`0.35s` fade/dissolve) on `scene_switch` boundaries, with automatic fallback to clean concat when segment counts are large or `xfade` is unavailable.
- `n11` QA prompt & output schema explicitly verify `continuity_score`, `character_consistency_score`, `duration_deviation_pct`, and `failed_shot_ids`.

## 3. Testing Plan
- Unit tests in `internal/media/media_v3_test.go`: duration parser (`2m`, `3m`, `2:30`, `5-10s`), `ReconcileStoryboardDurations` (splitting >15s shots into `chain_tail` clips + scaling/expanding to 180s), `CharacterAsset` full JSON parsing, `FFmpegExtractLastFrame` & `RunVideoClipsStage` tail-frame chaining + cascade reroll, and `FFmpegAssembleDrama` duration-aligned multi-clip assembly.
- Unit tests in `internal/workflow/workflow_v3_test.go` & `internal/state/workflow_v3_test.go`: template schema & legacy `NormalizeWorkflow` upgrade, plus interactive/auto `target_duration` propagation through `DramaPipeline`.
