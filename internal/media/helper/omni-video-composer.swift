import Foundation
import AVFoundation
import CoreGraphics
import CoreMedia
import CoreText
import ImageIO
import UniformTypeIdentifiers

struct ShotSpec: Codable {
    let id: String
    let index: Int
    let title: String
    let scene: String?
    let framing: String?
    let camera_move: String?
    let duration_sec: Double
    let visual_prompt: String?
    let mood: String?
    let speaker: String?
    let dialogue: String?
    let subtitle: String?
    let transition: String?
    let keyframe_path: String?
    let video_clip_path: String?
    let continuity_mode: String?
    let start_time_sec: Double?
    let end_time_sec: Double?
}

struct DramaManifest: Codable {
    let title: String
    let episode: String?
    let genre: String?
    let mood: String?
    let width: Int?
    let height: Int?
    let fps: Int?
    let hook_line: String?
    let outro_line: String?
    let shots: [ShotSpec]
    let master_audio: String?
    let output_mp4: String?
    let cover_png: String?
}

struct ComposerOutput: Codable {
    let ok: Bool
    let output: String
    let cover: String?
    let duration: Double
    let size_bytes: Int64
    let width: Int
    let height: Int
    let fps: Int
    let shots: Int
    let error: String?
}

struct MoodPalette {
    let top: (CGFloat, CGFloat, CGFloat)
    let mid: (CGFloat, CGFloat, CGFloat)
    let bot: (CGFloat, CGFloat, CGFloat)
    let accent: (CGFloat, CGFloat, CGFloat)
    let glow: (CGFloat, CGFloat, CGFloat)
}

func paletteForMood(_ mood: String, shotIdx: Int) -> MoodPalette {
    let shift = CGFloat(shotIdx % 3) * 0.035
    switch mood.lowercased() {
    case "romance":
        return MoodPalette(
            top: (0.14 + shift, 0.08, 0.22),
            mid: (0.34, 0.14 + shift, 0.28),
            bot: (0.09, 0.05, 0.12),
            accent: (0.98, 0.56, 0.68),
            glow: (1.0, 0.78, 0.58)
        )
    case "ancient":
        return MoodPalette(
            top: (0.06, 0.12 + shift, 0.14),
            mid: (0.13, 0.24, 0.23 + shift),
            bot: (0.05, 0.07, 0.08),
            accent: (0.91, 0.72, 0.36),
            glow: (0.85, 0.36, 0.28)
        )
    case "cyber":
        return MoodPalette(
            top: (0.04, 0.06, 0.16 + shift),
            mid: (0.11 + shift, 0.07, 0.28),
            bot: (0.03, 0.04, 0.09),
            accent: (0.18, 0.88, 0.96),
            glow: (0.94, 0.25, 0.72)
        )
    case "action":
        return MoodPalette(
            top: (0.12 + shift, 0.07, 0.08),
            mid: (0.28, 0.12, 0.09 + shift),
            bot: (0.05, 0.04, 0.06),
            accent: (0.98, 0.52, 0.22),
            glow: (0.96, 0.28, 0.24)
        )
    default: // suspense
        return MoodPalette(
            top: (0.05, 0.08 + shift, 0.17),
            mid: (0.10 + shift, 0.14, 0.26),
            bot: (0.03, 0.04, 0.08),
            accent: (0.44, 0.62, 1.0),
            glow: (0.96, 0.64, 0.26)
        )
    }
}

func makeCGColor(_ rgb: (CGFloat, CGFloat, CGFloat), alpha: CGFloat = 1.0) -> CGColor {
    return CGColor(colorSpace: CGColorSpaceCreateDeviceRGB(), components: [rgb.0, rgb.1, rgb.2, alpha])!
}

func drawRoundedRect(_ ctx: CGContext, rect: CGRect, radius: CGFloat, fill: CGColor, stroke: CGColor? = nil, lineWidth: CGFloat = 1.0) {
    let path = CGPath(roundedRect: rect, cornerWidth: radius, cornerHeight: radius, transform: nil)
    ctx.saveGState()
    ctx.addPath(path)
    ctx.setFillColor(fill)
    ctx.fillPath()
    if let sc = stroke {
        ctx.addPath(path)
        ctx.setStrokeColor(sc)
        ctx.setLineWidth(lineWidth)
        ctx.strokePath()
    }
    ctx.restoreGState()
}

func makeFont(_ name: String, size: CGFloat) -> CTFont {
    return CTFontCreateWithName(name as CFString, size, nil)
}

func drawTextBox(_ ctx: CGContext, text: String, rect: CGRect, fontName: String, size: CGFloat, color: CGColor, align: CTTextAlignment = .center, lineSpacing: CGFloat = 6.0) {
    var alignment = align
    var ls = lineSpacing
    var lineBreak = CTLineBreakMode.byWordWrapping
    let settings: [CTParagraphStyleSetting] = [
        withUnsafePointer(to: &alignment) { CTParagraphStyleSetting(spec: .alignment, valueSize: MemoryLayout<CTTextAlignment>.size, value: $0) },
        withUnsafePointer(to: &ls) { CTParagraphStyleSetting(spec: .lineSpacingAdjustment, valueSize: MemoryLayout<CGFloat>.size, value: $0) },
        withUnsafePointer(to: &lineBreak) { CTParagraphStyleSetting(spec: .lineBreakMode, valueSize: MemoryLayout<CTLineBreakMode>.size, value: $0) }
    ]
    let para = CTParagraphStyleCreate(settings, settings.count)
    let font = makeFont(fontName, size: size)
    let attrs: [NSAttributedString.Key: Any] = [
        NSAttributedString.Key(rawValue: kCTFontAttributeName as String): font,
        NSAttributedString.Key(rawValue: kCTForegroundColorAttributeName as String): color,
        NSAttributedString.Key(rawValue: kCTParagraphStyleAttributeName as String): para
    ]
    let attrStr = NSAttributedString(string: text, attributes: attrs)
    let framesetter = CTFramesetterCreateWithAttributedString(attrStr)
    let path = CGMutablePath()
    path.addRect(rect)
    let frame = CTFramesetterCreateFrame(framesetter, CFRange(location: 0, length: 0), path, nil)
    ctx.saveGState()
    ctx.textMatrix = .identity
    CTFrameDraw(frame, ctx)
    ctx.restoreGState()
}

func drawCinemaKeyframe(ctx: CGContext, w: CGFloat, h: CGFloat, manifest: DramaManifest, shot: ShotSpec, isCover: Bool) {
    let cs = CGColorSpaceCreateDeviceRGB()
    let pal = paletteForMood(shot.mood ?? manifest.mood ?? "suspense", shotIdx: shot.index)

    // 1. Multi-stop vertical cinematic gradient
    let gradColors = [makeCGColor(pal.bot), makeCGColor(pal.mid), makeCGColor(pal.top)] as CFArray
    if let grad = CGGradient(colorsSpace: cs, colors: gradColors, locations: [0.0, 0.52, 1.0]) {
        ctx.drawLinearGradient(grad, start: CGPoint(x: w * 0.5, y: 0), end: CGPoint(x: w * 0.5, y: h), options: [])
    }

    // 2. Volumetric radial spotlights & atmospheric rim glow
    let spotX = w * (0.28 + CGFloat((shot.index * 37) % 45) / 100.0)
    let spotY = h * (0.58 + CGFloat((shot.index * 23) % 24) / 100.0)
    if let rad = CGGradient(colorsSpace: cs, colors: [makeCGColor(pal.glow, alpha: 0.42), makeCGColor(pal.glow, alpha: 0.0)] as CFArray, locations: [0.0, 1.0]) {
        ctx.drawRadialGradient(rad, startCenter: CGPoint(x: spotX, y: spotY), startRadius: 10, endCenter: CGPoint(x: spotX, y: spotY), endRadius: w * 0.72, options: [])
    }
    let rimX = w - spotX
    let rimY = h * 0.36
    if let rad2 = CGGradient(colorsSpace: cs, colors: [makeCGColor(pal.accent, alpha: 0.32), makeCGColor(pal.accent, alpha: 0.0)] as CFArray, locations: [0.0, 1.0]) {
        ctx.drawRadialGradient(rad2, startCenter: CGPoint(x: rimX, y: rimY), startRadius: 5, endCenter: CGPoint(x: rimX, y: rimY), endRadius: w * 0.60, options: [])
    }

    // 3. Diagonal cinematic light beams
    ctx.saveGState()
    ctx.setFillColor(makeCGColor(pal.accent, alpha: 0.07))
    for i in 0..<3 {
        let offset = CGFloat(i) * 180.0 - 90.0 + CGFloat(shot.index * 29 % 80)
        let beam = CGMutablePath()
        beam.move(to: CGPoint(x: offset, y: h))
        beam.addLine(to: CGPoint(x: offset + 110, y: h))
        beam.addLine(to: CGPoint(x: offset + 420, y: 0))
        beam.addLine(to: CGPoint(x: offset + 280, y: 0))
        beam.closeSubpath()
        ctx.addPath(beam)
        ctx.fillPath()
    }
    ctx.restoreGState()

    // 4. Stylized skyline / interior architectural backdrop
    ctx.saveGState()
    ctx.setFillColor(makeCGColor((0.02, 0.03, 0.06), alpha: 0.62))
    let horizonY = h * 0.30
    ctx.fill(CGRect(x: 0, y: 0, width: w, height: horizonY))
    var bx: CGFloat = 0
    var seed = shot.index * 97 + 13
    while bx < w {
        seed = (seed * 1103515245 + 12345) & 0x7fffffff
        let bw = CGFloat(36 + (seed % 64))
        let bh = CGFloat(90 + ((seed / 7) % 240))
        ctx.setFillColor(makeCGColor((0.03, 0.04, 0.08), alpha: 0.72))
        ctx.fill(CGRect(x: bx, y: horizonY - 20, width: bw - 4, height: bh))
        // Glowing architectural window dots
        ctx.setFillColor(makeCGColor(pal.glow, alpha: 0.35))
        var wy = horizonY + 10
        while wy < horizonY + bh - 26 {
            var wx = bx + 8
            while wx < bx + bw - 14 {
                if ((Int(wx) + Int(wy) + shot.index) % 5) == 0 {
                    ctx.fill(CGRect(x: wx, y: wy, width: 6, height: 9))
                }
                wx += 14
            }
            wy += 20
        }
        bx += bw
    }
    ctx.restoreGState()

    // 5. Dramatic character / subject silhouette matched to shot framing
    let framing = shot.framing ?? "中景"
    ctx.saveGState()
    if framing.contains("特写") || framing.contains("近景") || isCover {
        // Heroic close-up portrait silhouette with glowing rim outline
        let cx = w * 0.50
        let headY = h * 0.61
        let headR: CGFloat = 86
        // Rim halo
        ctx.setFillColor(makeCGColor(pal.accent, alpha: 0.28))
        ctx.fillEllipse(in: CGRect(x: cx - headR - 12, y: headY - headR - 12, width: (headR + 12) * 2, height: (headR + 12) * 2))
        // Shoulders + Torso
        let body = CGMutablePath()
        body.move(to: CGPoint(x: cx - 220, y: h * 0.22))
        body.addQuadCurve(to: CGPoint(x: cx - 72, y: headY - 76), control: CGPoint(x: cx - 180, y: headY - 120))
        body.addLine(to: CGPoint(x: cx + 72, y: headY - 76))
        body.addQuadCurve(to: CGPoint(x: cx + 220, y: h * 0.22), control: CGPoint(x: cx + 180, y: headY - 120))
        body.closeSubpath()
        ctx.addPath(body)
        ctx.setFillColor(makeCGColor((0.04, 0.05, 0.09), alpha: 0.90))
        ctx.fillPath()
        ctx.addPath(body)
        ctx.setStrokeColor(makeCGColor(pal.accent, alpha: 0.55))
        ctx.setLineWidth(2.5)
        ctx.strokePath()
        // Head
        ctx.setFillColor(makeCGColor((0.05, 0.06, 0.11), alpha: 0.94))
        ctx.fillEllipse(in: CGRect(x: cx - headR, y: headY - headR, width: headR * 2, height: headR * 2))
        ctx.setStrokeColor(makeCGColor(pal.glow, alpha: 0.7))
        ctx.setLineWidth(2.5)
        ctx.strokeEllipse(in: CGRect(x: cx - headR, y: headY - headR, width: headR * 2, height: headR * 2))
    } else {
        // Two-character dramatic confrontation silhouette
        let positions: [(CGFloat, CGFloat, CGFloat)] = [
            (w * 0.32, h * 0.56, 56),
            (w * 0.68, h * 0.54, 52)
        ]
        for (px, py, pr) in positions {
            ctx.setFillColor(makeCGColor((0.04, 0.05, 0.10), alpha: 0.88))
            ctx.fillEllipse(in: CGRect(x: px - pr, y: py - pr, width: pr * 2, height: pr * 2))
            let torso = CGRect(x: px - pr * 1.65, y: h * 0.24, width: pr * 3.3, height: py - pr - h * 0.22)
            drawRoundedRect(ctx, rect: torso, radius: pr * 0.9, fill: makeCGColor((0.04, 0.05, 0.10), alpha: 0.88), stroke: makeCGColor(pal.accent, alpha: 0.45), lineWidth: 2.0)
        }
    }
    ctx.restoreGState()

    // 6. Soft cinematic bokeh particles & rain streaks
    ctx.saveGState()
    var bSeed = shot.index * 313 + 7
    for _ in 0..<26 {
        bSeed = (bSeed * 1664525 + 1013904223) & 0x7fffffff
        let rx = CGFloat(bSeed % Int(w))
        bSeed = (bSeed * 1664525 + 1013904223) & 0x7fffffff
        let ry = CGFloat(bSeed % Int(h))
        let rr = CGFloat(4 + (bSeed % 22))
        let col = (bSeed % 2 == 0) ? pal.glow : pal.accent
        ctx.setFillColor(makeCGColor(col, alpha: 0.14))
        ctx.fillEllipse(in: CGRect(x: rx - rr, y: ry - rr, width: rr * 2, height: rr * 2))
    }
    ctx.restoreGState()

    // 7. Cinematic top & bottom dark vignette for high-contrast titles & subtitles
    if let botGrad = CGGradient(colorsSpace: cs, colors: [makeCGColor((0, 0, 0), alpha: 0.86), makeCGColor((0, 0, 0), alpha: 0.0)] as CFArray, locations: [0.0, 1.0]) {
        ctx.drawLinearGradient(botGrad, start: CGPoint(x: 0, y: 0), end: CGPoint(x: 0, y: h * 0.42), options: [])
    }
    if let topGrad = CGGradient(colorsSpace: cs, colors: [makeCGColor((0, 0, 0), alpha: 0.72), makeCGColor((0, 0, 0), alpha: 0.0)] as CFArray, locations: [0.0, 1.0]) {
        ctx.drawLinearGradient(topGrad, start: CGPoint(x: 0, y: h), end: CGPoint(x: 0, y: h * 0.78), options: [])
    }

    // 8. Poster Cover Typography (or subtle film slate on individual shot frames)
    if isCover {
        let genreBadge = "\(manifest.genre ?? "AI 短剧") · \(manifest.episode ?? "第 1 集")"
        drawRoundedRect(ctx, rect: CGRect(x: w * 0.5 - 140, y: h * 0.78, width: 280, height: 42), radius: 21,
                        fill: makeCGColor(pal.accent, alpha: 0.28), stroke: makeCGColor(pal.accent, alpha: 0.8), lineWidth: 1.5)
        drawTextBox(ctx, text: genreBadge, rect: CGRect(x: w * 0.5 - 140, y: h * 0.78 + 4, width: 280, height: 32),
                    fontName: "PingFangSC-Semibold", size: 20, color: makeCGColor((1, 1, 1)))

        drawTextBox(ctx, text: manifest.title, rect: CGRect(x: 44, y: h * 0.30, width: w - 88, height: 150),
                    fontName: "PingFangSC-Semibold", size: 54, color: makeCGColor((1, 1, 1)), align: .center, lineSpacing: 10)

        if let hook = manifest.hook_line, !hook.isEmpty {
            drawRoundedRect(ctx, rect: CGRect(x: 52, y: h * 0.14, width: w - 104, height: 112), radius: 18,
                            fill: makeCGColor((0.05, 0.06, 0.10), alpha: 0.78), stroke: makeCGColor(pal.glow, alpha: 0.65), lineWidth: 1.5)
            drawTextBox(ctx, text: "“\(hook)”", rect: CGRect(x: 72, y: h * 0.14 + 14, width: w - 144, height: 84),
                        fontName: "PingFangSC-Medium", size: 24, color: makeCGColor((0.96, 0.97, 1.0)), align: .center, lineSpacing: 6)
        }
    } else {
        // Subtle corner camera slate badge
        let slate = String(format: "%@ · SHOT %02d · %@", manifest.episode ?? "EP.01", shot.index, framing)
        drawRoundedRect(ctx, rect: CGRect(x: 34, y: h - 86, width: 285, height: 34), radius: 10,
                        fill: makeCGColor((0.04, 0.05, 0.09), alpha: 0.62), stroke: makeCGColor((1, 1, 1), alpha: 0.18), lineWidth: 1.0)
        drawTextBox(ctx, text: slate, rect: CGRect(x: 44, y: h - 84, width: 265, height: 26),
                    fontName: "PingFangSC-Medium", size: 15, color: makeCGColor((0.88, 0.92, 0.98)), align: .left)

        // Subtle scene caption badge in upper-middle if visual prompt exists
        if !shot.title.isEmpty {
            drawTextBox(ctx, text: shot.title, rect: CGRect(x: 40, y: h - 140, width: w - 80, height: 42),
                        fontName: "PingFangSC-Semibold", size: 22, color: makeCGColor((0.95, 0.96, 1.0), alpha: 0.82), align: .left)
        }
    }
}

func savePNG(_ image: CGImage, to path: String) throws {
    let url = URL(fileURLWithPath: path)
    try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
    guard let dest = CGImageDestinationCreateWithURL(url as CFURL, UTType.png.identifier as CFString, 1, nil) else {
        throw NSError(domain: "OmniComposer", code: 1, userInfo: [NSLocalizedDescriptionKey: "Failed to create PNG destination: \(path)"])
    }
    CGImageDestinationAddImage(dest, image, nil)
    if !CGImageDestinationFinalize(dest) {
        throw NSError(domain: "OmniComposer", code: 2, userInfo: [NSLocalizedDescriptionKey: "Failed to finalize PNG: \(path)"])
    }
}

func loadCGImage(at path: String) -> CGImage? {
    let url = URL(fileURLWithPath: path)
    guard let src = CGImageSourceCreateWithURL(url as CFURL, nil) else { return nil }
    return CGImageSourceCreateImageAtIndex(src, 0, nil)
}

func renderKeyframes(manifest: DramaManifest) throws {
    let w = manifest.width ?? 720
    let h = manifest.height ?? 1280
    let cs = CGColorSpaceCreateDeviceRGB()

    for shot in manifest.shots {
        guard let kp = shot.keyframe_path, !kp.isEmpty else { continue }
        if FileManager.default.fileExists(atPath: kp), loadCGImage(at: kp) != nil {
            continue // preserve existing AI-generated image!
        }
        guard let ctx = CGContext(data: nil, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4, space: cs, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else {
            continue
        }
        drawCinemaKeyframe(ctx: ctx, w: CGFloat(w), h: CGFloat(h), manifest: manifest, shot: shot, isCover: false)
        if let img = ctx.makeImage() {
            try savePNG(img, to: kp)
        }
    }

    // Generate Poster Cover PNG
    if let coverPath = manifest.cover_png, !coverPath.isEmpty, let first = manifest.shots.first {
        guard let ctx = CGContext(data: nil, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4, space: cs, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else {
            return
        }
        if let kp = first.keyframe_path, let baseImg = loadCGImage(at: kp) {
            ctx.draw(baseImg, in: CGRect(x: 0, y: 0, width: CGFloat(w), height: CGFloat(h)))
            // Darken lower & upper areas for poster typography
            let pal = paletteForMood(manifest.mood ?? "suspense", shotIdx: 1)
            if let botGrad = CGGradient(colorsSpace: cs, colors: [makeCGColor((0, 0, 0), alpha: 0.88), makeCGColor((0, 0, 0), alpha: 0.0)] as CFArray, locations: [0.0, 1.0]) {
                ctx.drawLinearGradient(botGrad, start: CGPoint(x: 0, y: 0), end: CGPoint(x: 0, y: CGFloat(h) * 0.55), options: [])
            }
            let genreBadge = "\(manifest.genre ?? "AI 短剧") · \(manifest.episode ?? "第 1 集")"
            drawRoundedRect(ctx, rect: CGRect(x: CGFloat(w) * 0.5 - 140, y: CGFloat(h) * 0.80, width: 280, height: 42), radius: 21,
                            fill: makeCGColor(pal.accent, alpha: 0.34), stroke: makeCGColor(pal.accent, alpha: 0.85), lineWidth: 1.5)
            drawTextBox(ctx, text: genreBadge, rect: CGRect(x: CGFloat(w) * 0.5 - 140, y: CGFloat(h) * 0.80 + 4, width: 280, height: 32),
                        fontName: "PingFangSC-Semibold", size: 20, color: makeCGColor((1, 1, 1)))
            drawTextBox(ctx, text: manifest.title, rect: CGRect(x: 40, y: CGFloat(h) * 0.28, width: CGFloat(w) - 80, height: 150),
                        fontName: "PingFangSC-Semibold", size: 52, color: makeCGColor((1, 1, 1)), align: .center, lineSpacing: 10)
            if let hook = manifest.hook_line, !hook.isEmpty {
                drawRoundedRect(ctx, rect: CGRect(x: 48, y: CGFloat(h) * 0.12, width: CGFloat(w) - 96, height: 108), radius: 18,
                                fill: makeCGColor((0.04, 0.05, 0.09), alpha: 0.80), stroke: makeCGColor(pal.glow, alpha: 0.65), lineWidth: 1.5)
                drawTextBox(ctx, text: "“\(hook)”", rect: CGRect(x: 68, y: CGFloat(h) * 0.12 + 12, width: CGFloat(w) - 136, height: 84),
                            fontName: "PingFangSC-Medium", size: 23, color: makeCGColor((0.96, 0.97, 1.0)), align: .center, lineSpacing: 6)
            }
        } else {
            drawCinemaKeyframe(ctx: ctx, w: CGFloat(w), h: CGFloat(h), manifest: manifest, shot: first, isCover: true)
        }
        if let coverImg = ctx.makeImage() {
            try savePNG(coverImg, to: coverPath)
        }
    }
}

func easeInOut(_ t: CGFloat) -> CGFloat {
    let clamped = max(0.0, min(1.0, t))
    return clamped * clamped * (3.0 - 2.0 * clamped)
}

func drawKenBurnsImage(_ ctx: CGContext, img: CGImage, w: CGFloat, h: CGFloat, progress: CGFloat, move: String) {
    let p = easeInOut(progress)
    // Aspect-fill base rect
    let imgW = CGFloat(img.width)
    let imgH = CGFloat(img.height)
    let scaleFill = max(w / max(1, imgW), h / max(1, imgH))
    let baseW = imgW * scaleFill
    let baseH = imgH * scaleFill

    var zoom: CGFloat = 1.0
    var dx: CGFloat = 0.0
    var dy: CGFloat = 0.0
    switch move {
    case "zoom_in":
        zoom = 1.0 + 0.12 * p
    case "zoom_out":
        zoom = 1.13 - 0.12 * p
    case "pan_left":
        zoom = 1.12
        dx = 0.045 * w * (1.0 - 2.0 * p)
    case "pan_right":
        zoom = 1.12
        dx = -0.045 * w * (1.0 - 2.0 * p)
    case "tilt_up":
        zoom = 1.12
        dy = -0.04 * h * (1.0 - 2.0 * p)
    default:
        zoom = 1.02 + 0.06 * p
    }

    let drawW = baseW * zoom
    let drawH = baseH * zoom
    let drawX = (w - drawW) * 0.5 + dx
    let drawY = (h - drawH) * 0.5 + dy
    ctx.draw(img, in: CGRect(x: drawX, y: drawY, width: drawW, height: drawH))
}

func drawAspectFillImage(_ ctx: CGContext, img: CGImage, w: CGFloat, h: CGFloat) {
    let imgW = CGFloat(img.width)
    let imgH = CGFloat(img.height)
    let scaleFill = max(w / max(1, imgW), h / max(1, imgH))
    let drawW = imgW * scaleFill
    let drawH = imgH * scaleFill
    let drawX = (w - drawW) * 0.5
    let drawY = (h - drawH) * 0.5
    ctx.draw(img, in: CGRect(x: drawX, y: drawY, width: drawW, height: drawH))
}

final class VideoClipFrameReader {
    let durationSec: Double
    private let reader: AVAssetReader
    private let output: AVAssetReaderTrackOutput
    private var curImg: CGImage?
    private var curPTS: Double = 0
    private var nextImg: CGImage?
    private var nextPTS: Double = -1
    private var eof = false

    init?(path: String) {
        guard FileManager.default.fileExists(atPath: path) else { return nil }
        let asset = AVURLAsset(url: URL(fileURLWithPath: path))
        guard let track = asset.tracks(withMediaType: .video).first else { return nil }
        let dur = CMTimeGetSeconds(asset.duration)
        self.durationSec = dur.isFinite && dur > 0 ? dur : 0
        guard let r = try? AVAssetReader(asset: asset) else { return nil }
        let attrs: [String: Any] = [
            kCVPixelBufferPixelFormatTypeKey as String: Int(kCVPixelFormatType_32BGRA)
        ]
        let out = AVAssetReaderTrackOutput(track: track, outputSettings: attrs)
        out.alwaysCopiesSampleData = false
        guard r.canAdd(out) else { return nil }
        r.add(out)
        guard r.startReading() else { return nil }
        self.reader = r
        self.output = out
        if let first = Self.readNextFrame(from: out) {
            self.curImg = first.0
            self.curPTS = first.1
            if let second = Self.readNextFrame(from: out) {
                self.nextImg = second.0
                self.nextPTS = second.1
            } else {
                self.eof = true
            }
        } else {
            r.cancelReading()
            return nil
        }
    }

    private static func readNextFrame(from output: AVAssetReaderTrackOutput) -> (CGImage, Double)? {
        while let sb = output.copyNextSampleBuffer() {
            guard let pb = CMSampleBufferGetImageBuffer(sb) else { continue }
            let ptsTime = CMSampleBufferGetPresentationTimeStamp(sb)
            let pts = CMTimeGetSeconds(ptsTime)
            CVPixelBufferLockBaseAddress(pb, .readOnly)
            defer { CVPixelBufferUnlockBaseAddress(pb, .readOnly) }
            guard let baseAddr = CVPixelBufferGetBaseAddress(pb) else { continue }
            let w = CVPixelBufferGetWidth(pb)
            let h = CVPixelBufferGetHeight(pb)
            let bpr = CVPixelBufferGetBytesPerRow(pb)
            guard w > 0, h > 0, bpr > 0 else { continue }
            let data = Data(bytes: baseAddr, count: bpr * h)
            guard let provider = CGDataProvider(data: data as CFData) else { continue }
            let cs = CGColorSpaceCreateDeviceRGB()
            let bmp = CGBitmapInfo(rawValue: CGBitmapInfo.byteOrder32Little.rawValue | CGImageAlphaInfo.premultipliedFirst.rawValue)
            if let img = CGImage(width: w, height: h, bitsPerComponent: 8, bitsPerPixel: 32, bytesPerRow: bpr, space: cs, bitmapInfo: bmp, provider: provider, decode: nil, shouldInterpolate: true, intent: .defaultIntent) {
                return (img, pts.isFinite ? pts : 0)
            }
        }
        return nil
    }

    func frame(atSourceTime tSrc: Double) -> CGImage? {
        while !eof, let nImg = nextImg, nextPTS <= tSrc + 0.004 {
            curImg = nImg
            curPTS = nextPTS
            if let more = Self.readNextFrame(from: output) {
                nextImg = more.0
                nextPTS = more.1
            } else {
                nextImg = nil
                eof = true
            }
        }
        return curImg
    }

    func close() {
        reader.cancelReading()
    }
}

func extractLastFrame(videoPath: String, outPNG: String) throws -> ComposerOutput {
    guard FileManager.default.fileExists(atPath: videoPath) else {
        throw NSError(domain: "OmniComposer", code: 30, userInfo: [NSLocalizedDescriptionKey: "video file not found: \(videoPath)"])
    }
    let asset = AVURLAsset(url: URL(fileURLWithPath: videoPath))
    let dur = CMTimeGetSeconds(asset.duration)
    let safeDur = (dur.isFinite && dur > 0) ? dur : 0
    let gen = AVAssetImageGenerator(asset: asset)
    gen.appliesPreferredTrackTransform = true
    gen.requestedTimeToleranceBefore = CMTime(seconds: 0.25, preferredTimescale: 600)
    gen.requestedTimeToleranceAfter = .zero

    let candidates: [CMTime] = [
        CMTime(seconds: max(0.0, safeDur - 0.04), preferredTimescale: 600),
        CMTime(seconds: max(0.0, safeDur - 0.15), preferredTimescale: 600),
        .zero
    ]
    var extracted: CGImage?
    var lastErr: Error?
    for (idx, ts) in candidates.enumerated() {
        if idx > 0 {
            gen.requestedTimeToleranceBefore = .positiveInfinity
            gen.requestedTimeToleranceAfter = .positiveInfinity
        }
        do {
            let img = try gen.copyCGImage(at: ts, actualTime: nil)
            extracted = img
            break
        } catch {
            lastErr = error
        }
    }
    guard let cgImg = extracted else {
        throw lastErr ?? NSError(domain: "OmniComposer", code: 31, userInfo: [NSLocalizedDescriptionKey: "failed to extract last frame"])
    }
    try savePNG(cgImg, to: outPNG)
    let attrs = try FileManager.default.attributesOfItem(atPath: outPNG)
    let sz = (attrs[.size] as? NSNumber)?.int64Value ?? 0
    return ComposerOutput(
        ok: true,
        output: outPNG,
        cover: nil,
        duration: safeDur,
        size_bytes: sz,
        width: cgImg.width,
        height: cgImg.height,
        fps: 0,
        shots: 1,
        error: nil
    )
}

func probeVideo(videoPath: String) throws -> ComposerOutput {
    guard FileManager.default.fileExists(atPath: videoPath) else {
        throw NSError(domain: "OmniComposer", code: 32, userInfo: [NSLocalizedDescriptionKey: "video file not found: \(videoPath)"])
    }
    let asset = AVURLAsset(url: URL(fileURLWithPath: videoPath))
    let dur = CMTimeGetSeconds(asset.duration)
    let safeDur = (dur.isFinite && dur > 0) ? dur : 0
    var w = 0
    var h = 0
    var fps = 0
    if let vt = asset.tracks(withMediaType: .video).first {
        let transformed = vt.naturalSize.applying(vt.preferredTransform)
        w = Int(abs(transformed.width).rounded())
        h = Int(abs(transformed.height).rounded())
        if vt.nominalFrameRate > 0 {
            fps = Int(vt.nominalFrameRate.rounded())
        }
    }
    let attrs = try FileManager.default.attributesOfItem(atPath: videoPath)
    let sz = (attrs[.size] as? NSNumber)?.int64Value ?? 0
    return ComposerOutput(
        ok: true,
        output: videoPath,
        cover: nil,
        duration: safeDur,
        size_bytes: sz,
        width: w,
        height: h,
        fps: fps,
        shots: 1,
        error: nil
    )
}

func drawSubtitleOverlay(_ ctx: CGContext, w: CGFloat, h: CGFloat, shot: ShotSpec, pal: MoodPalette, alpha: CGFloat) {
    let rawSub = (shot.subtitle ?? shot.dialogue ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
    if rawSub.isEmpty || alpha <= 0.01 { return }

    ctx.saveGState()
    ctx.setAlpha(alpha)

    // Speaker tag pill above subtitle when spoken by a named character
    if let sp = shot.speaker, !sp.isEmpty, sp != "旁白" {
        let tagW: CGFloat = min(220, max(108, CGFloat(sp.count) * 26 + 44))
        let tagRect = CGRect(x: (w - tagW) * 0.5, y: 318, width: tagW, height: 34)
        drawRoundedRect(ctx, rect: tagRect, radius: 17, fill: makeCGColor(pal.accent, alpha: 0.88))
        drawTextBox(ctx, text: sp, rect: CGRect(x: tagRect.minX, y: tagRect.minY + 3, width: tagRect.width, height: 26),
                    fontName: "PingFangSC-Semibold", size: 19, color: makeCGColor((1, 1, 1)), align: .center)
    }

    // Crisp frosted dark subtitle card in Douyin/Reels safe zone
    let boxRect = CGRect(x: 42, y: 184, width: w - 84, height: 120)
    drawRoundedRect(ctx, rect: boxRect, radius: 18,
                    fill: makeCGColor((0.03, 0.04, 0.07), alpha: 0.74),
                    stroke: makeCGColor((1, 1, 1), alpha: 0.15), lineWidth: 1.0)
    drawTextBox(ctx, text: rawSub, rect: CGRect(x: boxRect.minX + 22, y: boxRect.minY + 12, width: boxRect.width - 44, height: boxRect.height - 20),
                fontName: "PingFangSC-Semibold", size: 28, color: makeCGColor((1.0, 0.99, 0.96)), align: .center, lineSpacing: 8)
    ctx.restoreGState()
}

func composeDramaMP4(manifest: DramaManifest) throws -> ComposerOutput {
    try renderKeyframes(manifest: manifest)

    let w = manifest.width ?? 720
    let h = manifest.height ?? 1280
    let fps = manifest.fps ?? 24
    guard let outMP4 = manifest.output_mp4, !outMP4.isEmpty else {
        throw NSError(domain: "OmniComposer", code: 10, userInfo: [NSLocalizedDescriptionKey: "output_mp4 is empty"])
    }
    let outURL = URL(fileURLWithPath: outMP4)
    try FileManager.default.createDirectory(at: outURL.deletingLastPathComponent(), withIntermediateDirectories: true)
    if FileManager.default.fileExists(atPath: outMP4) {
        try FileManager.default.removeItem(atPath: outMP4)
    }

    // Preload all shot keyframe CGImages
    var shotImages: [CGImage?] = []
    for sh in manifest.shots {
        if let kp = sh.keyframe_path, let img = loadCGImage(at: kp) {
            shotImages.append(img)
        } else {
            shotImages.append(nil)
        }
    }

    // Write video-only track via Hardware H.264 AVAssetWriter to temporary .mov
    let tmpVideoPath = outMP4 + ".video.mov"
    if FileManager.default.fileExists(atPath: tmpVideoPath) {
        try FileManager.default.removeItem(atPath: tmpVideoPath)
    }
    let tmpVideoURL = URL(fileURLWithPath: tmpVideoPath)
    defer { try? FileManager.default.removeItem(atPath: tmpVideoPath) }

    let writer = try AVAssetWriter(outputURL: tmpVideoURL, fileType: .mov)
    let videoSettings: [String: Any] = [
        AVVideoCodecKey: AVVideoCodecType.h264,
        AVVideoWidthKey: w,
        AVVideoHeightKey: h,
        AVVideoCompressionPropertiesKey: [
            AVVideoAverageBitRateKey: 4_200_000,
            AVVideoProfileLevelKey: AVVideoProfileLevelH264HighAutoLevel
        ]
    ]
    let writerInput = AVAssetWriterInput(mediaType: .video, outputSettings: videoSettings)
    writerInput.expectsMediaDataInRealTime = false
    let pbAttrs: [String: Any] = [
        kCVPixelBufferPixelFormatTypeKey as String: Int(kCVPixelFormatType_32BGRA),
        kCVPixelBufferWidthKey as String: w,
        kCVPixelBufferHeightKey as String: h
    ]
    let adaptor = AVAssetWriterInputPixelBufferAdaptor(assetWriterInput: writerInput, sourcePixelBufferAttributes: pbAttrs)
    guard writer.canAdd(writerInput) else {
        throw NSError(domain: "OmniComposer", code: 11, userInfo: [NSLocalizedDescriptionKey: "Cannot add H.264 writer input"])
    }
    writer.add(writerInput)
    guard writer.startWriting() else {
        throw writer.error ?? NSError(domain: "OmniComposer", code: 12, userInfo: [NSLocalizedDescriptionKey: "AVAssetWriter startWriting failed"])
    }
    writer.startSession(atSourceTime: .zero)

    let cs = CGColorSpaceCreateDeviceRGB()
    let bitmapInfo = CGBitmapInfo.byteOrder32Little.rawValue | CGImageAlphaInfo.premultipliedFirst.rawValue
    var frameIndex: Int64 = 0

    func appendFrame(_ drawBlock: (CGContext) -> Void) throws {
        while !writerInput.isReadyForMoreMediaData {
            Thread.sleep(forTimeInterval: 0.004)
        }
        guard let pool = adaptor.pixelBufferPool else {
            throw NSError(domain: "OmniComposer", code: 13, userInfo: [NSLocalizedDescriptionKey: "Missing pixelBufferPool"])
        }
        var pbOpt: CVPixelBuffer?
        let status = CVPixelBufferPoolCreatePixelBuffer(nil, pool, &pbOpt)
        guard status == kCVReturnSuccess, let pb = pbOpt else {
            throw NSError(domain: "OmniComposer", code: 14, userInfo: [NSLocalizedDescriptionKey: "CVPixelBufferPoolCreatePixelBuffer failed"])
        }
        CVPixelBufferLockBaseAddress(pb, [])
        if let baseAddr = CVPixelBufferGetBaseAddress(pb) {
            let bpr = CVPixelBufferGetBytesPerRow(pb)
            if let ctx = CGContext(data: baseAddr, width: w, height: h, bitsPerComponent: 8, bytesPerRow: bpr, space: cs, bitmapInfo: bitmapInfo) {
                ctx.interpolationQuality = .high
                drawBlock(ctx)
            }
        }
        CVPixelBufferUnlockBaseAddress(pb, [])
        let pts = CMTime(value: frameIndex, timescale: CMTimeScale(fps))
        if !adaptor.append(pb, withPresentationTime: pts) {
            throw writer.error ?? NSError(domain: "OmniComposer", code: 15, userInfo: [NSLocalizedDescriptionKey: "adaptor.append failed at frame \(frameIndex)"])
        }
        frameIndex += 1
    }

    let fw = CGFloat(w)
    let fh = CGFloat(h)
    let globalPal = paletteForMood(manifest.mood ?? "suspense", shotIdx: 1)

    // Render all shots sequentially (using real AI MP4 video clips when present, falling back to Ken Burns keyframes)
    var prevEndFrame: CGImage? = nil
    var prevWasVideoClip = false
    for (sIdx, shot) in manifest.shots.enumerated() {
        let shotFrames = max(fps, Int((shot.duration_sec * Double(fps)).rounded()))
        let shotDur = max(0.5, shot.duration_sec)
        let img = shotImages[sIdx]
        let prevImg = prevEndFrame ?? (sIdx > 0 ? shotImages[sIdx - 1] : nil)
        let pal = paletteForMood(shot.mood ?? manifest.mood ?? "suspense", shotIdx: shot.index)
        let move = shot.camera_move ?? "zoom_in"
        let trans = (shot.transition ?? "fade").lowercased()
        let isChainTail = (shot.continuity_mode?.lowercased() == "chain_tail")
        let xfadeFrames = isChainTail ? 0 : min(10, shotFrames / 5)

        let clipReader: VideoClipFrameReader? = {
            guard let vp = shot.video_clip_path, !vp.isEmpty else { return nil }
            return VideoClipFrameReader(path: vp)
        }()
        var lastRenderedFrame: CGImage? = img

        for f in 0..<shotFrames {
            try autoreleasepool {
                let progress = CGFloat(f) / CGFloat(max(1, shotFrames - 1))
                let frameFromClip: CGImage? = {
                    guard let reader = clipReader else { return nil }
                    let tOut = Double(f) / Double(fps)
                    let clipDur = reader.durationSec
                    let tSrc = (clipDur > 0.1 && clipDur < shotDur && (shotDur / clipDur) <= 1.11)
                        ? (tOut * (clipDur / shotDur))
                        : tOut
                    return reader.frame(atSourceTime: tSrc)
                }()
                if let fc = frameFromClip {
                    lastRenderedFrame = fc
                }
                try appendFrame { ctx in
                    ctx.setFillColor(makeCGColor((0.02, 0.03, 0.05)))
                    ctx.fill(CGRect(x: 0, y: 0, width: fw, height: fh))

                    if let fc = frameFromClip {
                        drawAspectFillImage(ctx, img: fc, w: fw, h: fh)
                    } else if let cur = img {
                        drawKenBurnsImage(ctx, img: cur, w: fw, h: fh, progress: progress, move: move)
                    }

                    // Cross-dissolve or flash transition on scene boundaries (skipped on frame-accurate chain_tail cuts)
                    if sIdx > 0 && f < xfadeFrames && !isChainTail {
                        let t = CGFloat(f) / CGFloat(max(1, xfadeFrames))
                        if trans == "flash" {
                            ctx.setFillColor(makeCGColor((1, 1, 1), alpha: (1.0 - t) * 0.72))
                            ctx.fill(CGRect(x: 0, y: 0, width: fw, height: fh))
                        } else if let prev = prevImg {
                            ctx.saveGState()
                            ctx.setAlpha(1.0 - t)
                            if prevWasVideoClip {
                                drawAspectFillImage(ctx, img: prev, w: fw, h: fh)
                            } else {
                                drawKenBurnsImage(ctx, img: prev, w: fw, h: fh, progress: 1.0, move: "zoom_in")
                            }
                            ctx.restoreGState()
                        }
                    }

                    // Opening title overlay in first 2.4 seconds of Shot 0
                    if sIdx == 0 && f < Int(Double(fps) * 2.4) {
                        let tSec = Double(f) / Double(fps)
                        var titleAlpha: CGFloat = 1.0
                        if tSec < 0.35 {
                            titleAlpha = CGFloat(tSec / 0.35)
                        } else if tSec > 1.85 {
                            titleAlpha = CGFloat(max(0.0, (2.4 - tSec) / 0.55))
                        }
                        ctx.saveGState()
                        ctx.setAlpha(titleAlpha)
                        drawRoundedRect(ctx, rect: CGRect(x: 56, y: fh * 0.62, width: fw - 112, height: 156), radius: 22,
                                        fill: makeCGColor((0.04, 0.05, 0.09), alpha: 0.78),
                                        stroke: makeCGColor(pal.accent, alpha: 0.7), lineWidth: 1.5)
                        let epLbl = "\(manifest.genre ?? "AI 短剧") · \(manifest.episode ?? "第 1 集")"
                        drawTextBox(ctx, text: epLbl, rect: CGRect(x: 72, y: fh * 0.62 + 104, width: fw - 144, height: 32),
                                    fontName: "PingFangSC-Medium", size: 18, color: makeCGColor(pal.accent))
                        drawTextBox(ctx, text: manifest.title, rect: CGRect(x: 72, y: fh * 0.62 + 16, width: fw - 144, height: 84),
                                    fontName: "PingFangSC-Semibold", size: 38, color: makeCGColor((1, 1, 1)))
                        ctx.restoreGState()
                    }

                    // Smooth subtitle fade in/out aligned with shot
                    var subAlpha: CGFloat = 1.0
                    if f < 5 {
                        subAlpha = CGFloat(f) / 5.0
                    } else if f > shotFrames - 5 {
                        subAlpha = CGFloat(shotFrames - f) / 5.0
                    }
                    drawSubtitleOverlay(ctx, w: fw, h: fh, shot: shot, pal: pal, alpha: subAlpha)

                    // Subtle top episode progress bar
                    let totalElapsed = (shot.start_time_sec ?? Double(sIdx) * 4.0) + Double(f) / Double(fps)
                    let totalEst = max(1.0, (manifest.shots.last?.end_time_sec ?? Double(manifest.shots.count) * 4.0) + 1.6)
                    let pct = CGFloat(min(1.0, totalElapsed / totalEst))
                    ctx.setFillColor(makeCGColor((1, 1, 1), alpha: 0.16))
                    ctx.fill(CGRect(x: 0, y: fh - 5, width: fw, height: 5))
                    ctx.setFillColor(makeCGColor(pal.accent, alpha: 0.92))
                    ctx.fill(CGRect(x: 0, y: fh - 5, width: fw * pct, height: 5))
                }
            }
        }
        clipReader?.close()
        prevEndFrame = lastRenderedFrame
        prevWasVideoClip = (clipReader != nil)
    }

    // Closing cliffhanger outro card (1.6 seconds)
    let outroFrames = Int(Double(fps) * 1.6)
    let outroText = (manifest.outro_line?.isEmpty == false) ? manifest.outro_line! : "未完待续 · 锁定下一集高能反转"
    for f in 0..<outroFrames {
        try autoreleasepool {
            let t = CGFloat(f) / CGFloat(max(1, outroFrames - 1))
            let fadeIn = min(1.0, t / 0.25)
            let fadeOut = t > 0.80 ? max(0.0, (1.0 - t) / 0.20) : 1.0
            let alpha = fadeIn * fadeOut
            try appendFrame { ctx in
                ctx.setFillColor(makeCGColor((0.03, 0.04, 0.07)))
                ctx.fill(CGRect(x: 0, y: 0, width: fw, height: fh))
                if let rad = CGGradient(colorsSpace: cs, colors: [makeCGColor(globalPal.accent, alpha: 0.26 * alpha), makeCGColor((0, 0, 0), alpha: 0.0)] as CFArray, locations: [0.0, 1.0]) {
                    ctx.drawRadialGradient(rad, startCenter: CGPoint(x: fw * 0.5, y: fh * 0.54), startRadius: 10, endCenter: CGPoint(x: fw * 0.5, y: fh * 0.54), endRadius: fw * 0.65, options: [])
                }
                ctx.saveGState()
                ctx.setAlpha(alpha)
                drawTextBox(ctx, text: "未完待续", rect: CGRect(x: 40, y: fh * 0.54, width: fw - 80, height: 84),
                            fontName: "PingFangSC-Semibold", size: 52, color: makeCGColor((1, 1, 1)))
                drawTextBox(ctx, text: outroText, rect: CGRect(x: 56, y: fh * 0.44, width: fw - 112, height: 70),
                            fontName: "PingFangSC-Medium", size: 24, color: makeCGColor(globalPal.accent))
                drawTextBox(ctx, text: "Produced by Omni AI Drama Studio", rect: CGRect(x: 40, y: 120, width: fw - 80, height: 34),
                            fontName: "PingFangSC-Regular", size: 15, color: makeCGColor((0.62, 0.68, 0.78)))
                ctx.restoreGState()
            }
        }
    }

    writerInput.markAsFinished()
    let finishSem = DispatchSemaphore(value: 0)
    writer.finishWriting { finishSem.signal() }
    finishSem.wait()
    if writer.status != .completed {
        throw writer.error ?? NSError(domain: "OmniComposer", code: 16, userInfo: [NSLocalizedDescriptionKey: "AVAssetWriter did not complete"])
    }

    // Mux H.264 video + WAV master audio into a standard playable .mp4 (H.264 + AAC)
    let comp = AVMutableComposition()
    let videoAsset = AVURLAsset(url: tmpVideoURL)
    let videoTracks = videoAsset.tracks(withMediaType: .video)
    guard let srcVTrack = videoTracks.first,
          let compVTrack = comp.addMutableTrack(withMediaType: .video, preferredTrackID: kCMPersistentTrackID_Invalid) else {
        throw NSError(domain: "OmniComposer", code: 17, userInfo: [NSLocalizedDescriptionKey: "Failed to build composition video track"])
    }
    let videoDur = videoAsset.duration
    try compVTrack.insertTimeRange(CMTimeRange(start: .zero, duration: videoDur), of: srcVTrack, at: .zero)

    if let audioPath = manifest.master_audio, !audioPath.isEmpty, FileManager.default.fileExists(atPath: audioPath) {
        let audioAsset = AVURLAsset(url: URL(fileURLWithPath: audioPath))
        if let srcATrack = audioAsset.tracks(withMediaType: .audio).first,
           let compATrack = comp.addMutableTrack(withMediaType: .audio, preferredTrackID: kCMPersistentTrackID_Invalid) {
            let aDur = CMTimeMinimum(audioAsset.duration, videoDur)
            if CMTimeGetSeconds(aDur) > 0.05 {
                try compATrack.insertTimeRange(CMTimeRange(start: .zero, duration: aDur), of: srcATrack, at: .zero)
            }
        }
    }

    guard let exporter = AVAssetExportSession(asset: comp, presetName: AVAssetExportPresetHighestQuality) else {
        throw NSError(domain: "OmniComposer", code: 18, userInfo: [NSLocalizedDescriptionKey: "Failed to create AVAssetExportSession"])
    }
    exporter.outputURL = outURL
    exporter.outputFileType = .mp4
    exporter.shouldOptimizeForNetworkUse = true

    let expSem = DispatchSemaphore(value: 0)
    exporter.exportAsynchronously { expSem.signal() }
    expSem.wait()
    if exporter.status != .completed {
        throw exporter.error ?? NSError(domain: "OmniComposer", code: 19, userInfo: [NSLocalizedDescriptionKey: "MP4 export failed: status=\(exporter.status.rawValue)"])
    }

    let attrs = try FileManager.default.attributesOfItem(atPath: outMP4)
    let sz = (attrs[.size] as? NSNumber)?.int64Value ?? 0
    return ComposerOutput(
        ok: true,
        output: outMP4,
        cover: manifest.cover_png,
        duration: CMTimeGetSeconds(videoDur),
        size_bytes: sz,
        width: w,
        height: h,
        fps: fps,
        shots: manifest.shots.count,
        error: nil
    )
}

@main
struct OmniVideoComposerMain {
    static func main() {
        let args = CommandLine.arguments
        guard args.count >= 3 else {
            fputs("usage: omni-video-composer <keyframes|compose|lastframe|probe> <path> [outPath]\n", stderr)
            exit(2)
        }
        let cmd = args[1]
        do {
            if cmd == "lastframe" {
                guard args.count >= 4 else {
                    fputs("usage: omni-video-composer lastframe <video.mp4> <out.png>\n", stderr)
                    exit(2)
                }
                let res = try extractLastFrame(videoPath: args[2], outPNG: args[3])
                let json = try JSONEncoder().encode(res)
                FileHandle.standardOutput.write(json)
                FileHandle.standardOutput.write(Data("\n".utf8))
                return
            }
            if cmd == "probe" {
                let res = try probeVideo(videoPath: args[2])
                let json = try JSONEncoder().encode(res)
                FileHandle.standardOutput.write(json)
                FileHandle.standardOutput.write(Data("\n".utf8))
                return
            }
            let manifestPath = args[2]
            let raw = try Data(contentsOf: URL(fileURLWithPath: manifestPath))
            let manifest = try JSONDecoder().decode(DramaManifest.self, from: raw)
            if cmd == "keyframes" {
                try renderKeyframes(manifest: manifest)
                let res = ComposerOutput(
                    ok: true,
                    output: manifest.cover_png ?? "",
                    cover: manifest.cover_png,
                    duration: 0,
                    size_bytes: 0,
                    width: manifest.width ?? 720,
                    height: manifest.height ?? 1280,
                    fps: manifest.fps ?? 24,
                    shots: manifest.shots.count,
                    error: nil
                )
                let json = try JSONEncoder().encode(res)
                FileHandle.standardOutput.write(json)
                FileHandle.standardOutput.write(Data("\n".utf8))
            } else if cmd == "compose" {
                let res = try composeDramaMP4(manifest: manifest)
                let json = try JSONEncoder().encode(res)
                FileHandle.standardOutput.write(json)
                FileHandle.standardOutput.write(Data("\n".utf8))
            } else {
                fputs("unknown command: \(cmd)\n", stderr)
                exit(2)
            }
        } catch {
            let res = ComposerOutput(ok: false, output: "", cover: nil, duration: 0, size_bytes: 0, width: 0, height: 0, fps: 0, shots: 0, error: error.localizedDescription)
            if let json = try? JSONEncoder().encode(res) {
                FileHandle.standardOutput.write(json)
                FileHandle.standardOutput.write(Data("\n".utf8))
            }
            fputs("error: \(error.localizedDescription)\n", stderr)
            exit(1)
        }
    }
}
