import Foundation
import AppKit
import ApplicationServices
import CoreGraphics
import ScreenCaptureKit

// Omni Computer Use Native macOS Helper (omni-cu-helper)
// Communicates via line-delimited JSON-RPC 2.0 on stdin/stdout so the Go host remains CGO_ENABLED=0.

struct RPCRequest: Decodable {
    let id: Int
    let method: String
    let params: [String: AnyCodable]?
}

struct AnyCodable: Decodable {
    let value: Any
    init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        if let v = try? c.decode(Bool.self) { value = v; return }
        if let v = try? c.decode(Int.self) { value = v; return }
        if let v = try? c.decode(Double.self) { value = v; return }
        if let v = try? c.decode(String.self) { value = v; return }
        if let v = try? c.decode([AnyCodable].self) { value = v.map { $0.value }; return }
        if let v = try? c.decode([String: AnyCodable].self) {
            var dict: [String: Any] = [:]
            for (k, val) in v { dict[k] = val.value }
            value = dict
            return
        }
        value = NSNull()
    }
}

func paramString(_ p: [String: AnyCodable]?, _ key: String, _ fallback: String = "") -> String {
    guard let v = p?[key]?.value else { return fallback }
    if let s = v as? String { return s }
    return "\(v)"
}

func paramInt(_ p: [String: AnyCodable]?, _ key: String, _ fallback: Int = 0) -> Int {
    guard let v = p?[key]?.value else { return fallback }
    if let i = v as? Int { return i }
    if let d = v as? Double { return Int(d) }
    return fallback
}

func paramDouble(_ p: [String: AnyCodable]?, _ key: String, _ fallback: Double = 0) -> Double {
    guard let v = p?[key]?.value else { return fallback }
    if let d = v as? Double { return d }
    if let i = v as? Int { return Double(i) }
    return fallback
}

func paramBool(_ p: [String: AnyCodable]?, _ key: String, _ fallback: Bool = false) -> Bool {
    guard let v = p?[key]?.value else { return fallback }
    if let b = v as? Bool { return b }
    return fallback
}

func writeJSONLine(_ obj: [String: Any]) {
    guard let data = try? JSONSerialization.data(withJSONObject: obj, options: []),
          var line = String(data: data, encoding: .utf8) else { return }
    line.append("\n")
    if let out = line.data(using: .utf8) {
        FileHandle.standardOutput.write(out)
    }
}

func writeResult(id: Int, result: Any) {
    writeJSONLine(["id": id, "result": result])
}

func writeError(id: Int, message: String) {
    writeJSONLine(["id": id, "error": message])
}

// MARK: - Permissions

func handlePermissions(prompt: Bool) -> [String: Any] {
    var screenOK = CGPreflightScreenCaptureAccess()
    if !screenOK && prompt {
        screenOK = CGRequestScreenCaptureAccess()
    }
    let axOpts = [kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String: prompt] as CFDictionary
    let axOK = AXIsProcessTrustedWithOptions(axOpts)
    return [
        "screenRecording": screenOK,
        "accessibility": axOK,
        "helperReady": true,
    ]
}

// MARK: - Frontmost App & Window

func axStringAttr(_ el: AXUIElement, _ attr: String) -> String {
    var raw: CFTypeRef?
    guard AXUIElementCopyAttributeValue(el, attr as CFString, &raw) == .success, let val = raw else {
        return ""
    }
    if let s = val as? String { return s }
    if let n = val as? NSNumber { return n.stringValue }
    return ""
}

func axBoolAttr(_ el: AXUIElement, _ attr: String, fallback: Bool = true) -> Bool {
    var raw: CFTypeRef?
    guard AXUIElementCopyAttributeValue(el, attr as CFString, &raw) == .success, let val = raw else {
        return fallback
    }
    if let b = val as? Bool { return b }
    if let n = val as? NSNumber { return n.boolValue }
    return fallback
}

func axFrame(_ el: AXUIElement) -> CGRect {
    var posRef: CFTypeRef?
    var sizeRef: CFTypeRef?
    var pt = CGPoint.zero
    var sz = CGSize.zero
    if AXUIElementCopyAttributeValue(el, kAXPositionAttribute as CFString, &posRef) == .success,
       let pr = posRef, CFGetTypeID(pr) == AXValueGetTypeID() {
        AXValueGetValue(pr as! AXValue, .cgPoint, &pt)
    }
    if AXUIElementCopyAttributeValue(el, kAXSizeAttribute as CFString, &sizeRef) == .success,
       let sr = sizeRef, CFGetTypeID(sr) == AXValueGetTypeID() {
        AXValueGetValue(sr as! AXValue, .cgSize, &sz)
    }
    return CGRect(origin: pt, size: sz)
}

func frontmostAppInfo() -> [String: Any] {
    guard let app = NSWorkspace.shared.frontmostApplication else {
        return ["appName": "", "bundleId": "", "pid": 0, "windowTitle": ""]
    }
    let appName = app.localizedName ?? ""
    let bundleId = app.bundleIdentifier ?? ""
    let pid = Int(app.processIdentifier)
    var winTitle = ""
    if AXIsProcessTrusted() {
        let axApp = AXUIElementCreateApplication(app.processIdentifier)
        var winRef: CFTypeRef?
        if AXUIElementCopyAttributeValue(axApp, kAXFocusedWindowAttribute as CFString, &winRef) == .success,
           let wr = winRef, CFGetTypeID(wr) == AXUIElementGetTypeID() {
            winTitle = axStringAttr(wr as! AXUIElement, kAXTitleAttribute)
        }
    }
    return [
        "appName": appName,
        "bundleId": bundleId,
        "pid": pid,
        "windowTitle": winTitle,
    ]
}

// MARK: - Screenshot (ScreenCaptureKit with screencapture fallback)

func resizeCGImage(_ img: CGImage, maxDim: Int) -> CGImage {
    let w = img.width
    let h = img.height
    if maxDim <= 0 || (w <= maxDim && h <= maxDim) {
        return img
    }
    let ratio = Double(maxDim) / Double(max(w, h))
    let nw = max(1, Int((Double(w) * ratio).rounded()))
    let nh = max(1, Int((Double(h) * ratio).rounded()))
    guard let cs = CGColorSpace(name: CGColorSpace.sRGB),
          let ctx = CGContext(
            data: nil,
            width: nw,
            height: nh,
            bitsPerComponent: 8,
            bytesPerRow: 0,
            space: cs,
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
          ) else {
        return img
    }
    ctx.interpolationQuality = .high
    ctx.draw(img, in: CGRect(x: 0, y: 0, width: nw, height: nh))
    return ctx.makeImage() ?? img
}

func pngDataFromCGImage(_ img: CGImage) -> Data? {
    let rep = NSBitmapImageRep(cgImage: img)
    return rep.representation(using: .png, properties: [:])
}

@available(macOS 14.0, *)
func captureScreenSCKit(maxDim: Int) async throws -> (Data, Int, Int, Double, Double, Double) {
    let content = try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: true)
    guard let display = content.displays.first else {
        throw NSError(domain: "omni-cu", code: 1, userInfo: [NSLocalizedDescriptionKey: "No active display found"])
    }
    let logicalW = Double(display.width)
    let logicalH = Double(display.height)
    let filter = SCContentFilter(display: display, excludingWindows: [])
    let cfg = SCStreamConfiguration()
    let targetMax = maxDim > 0 ? maxDim : 1280
    let scale = min(1.0, Double(targetMax) / max(logicalW, logicalH))
    cfg.width = max(1, Int((logicalW * scale).rounded()))
    cfg.height = max(1, Int((logicalH * scale).rounded()))
    cfg.showsCursor = true
    let img = try await SCScreenshotManager.captureImage(contentFilter: filter, configuration: cfg)
    guard let png = pngDataFromCGImage(img) else {
        throw NSError(domain: "omni-cu", code: 2, userInfo: [NSLocalizedDescriptionKey: "Failed to encode PNG"])
    }
    let outScale = Double(img.width) / max(1.0, logicalW)
    return (png, img.width, img.height, logicalW, logicalH, outScale)
}

func captureScreenFallback(maxDim: Int) throws -> (Data, Int, Int, Double, Double, Double) {
    let tmp = URL(fileURLWithPath: NSTemporaryDirectory()).appendingPathComponent("omni-cu-\(UUID().uuidString).png")
    defer { try? FileManager.default.removeItem(at: tmp) }
    let proc = Process()
    proc.executableURL = URL(fileURLWithPath: "/usr/sbin/screencapture")
    proc.arguments = ["-x", "-C", "-t", "png", tmp.path]
    try proc.run()
    proc.waitUntilExit()
    guard proc.terminationStatus == 0,
          let rawData = try? Data(contentsOf: tmp),
          let rep = NSBitmapImageRep(data: rawData),
          let cg = rep.cgImage else {
        throw NSError(domain: "omni-cu", code: 3, userInfo: [NSLocalizedDescriptionKey: "Screen capture denied or failed; grant Screen Recording permission in System Settings"])
    }
    let bounds = CGDisplayBounds(CGMainDisplayID())
    let logicalW = Double(bounds.width > 0 ? bounds.width : CGFloat(cg.width))
    let logicalH = Double(bounds.height > 0 ? bounds.height : CGFloat(cg.height))
    let scaled = resizeCGImage(cg, maxDim: maxDim)
    guard let png = pngDataFromCGImage(scaled) else {
        throw NSError(domain: "omni-cu", code: 4, userInfo: [NSLocalizedDescriptionKey: "PNG encoding failed"])
    }
    let outScale = Double(scaled.width) / max(1.0, logicalW)
    return (png, scaled.width, scaled.height, logicalW, logicalH, outScale)
}

func handleScreenshot(maxDim: Int) async throws -> [String: Any] {
    if !CGPreflightScreenCaptureAccess() {
        throw NSError(domain: "omni-cu", code: 10, userInfo: [NSLocalizedDescriptionKey: "Screen Recording permission not granted. Enable Omni in System Settings > Privacy & Security > Screen Recording."])
    }
    let info = frontmostAppInfo()
    let (png, w, h, lw, lh, scale): (Data, Int, Int, Double, Double, Double)
    if #available(macOS 14.0, *) {
        do {
            (png, w, h, lw, lh, scale) = try await captureScreenSCKit(maxDim: maxDim)
        } catch {
            (png, w, h, lw, lh, scale) = try captureScreenFallback(maxDim: maxDim)
        }
    } else {
        (png, w, h, lw, lh, scale) = try captureScreenFallback(maxDim: maxDim)
    }
    return [
        "base64": png.base64EncodedString(),
        "width": w,
        "height": h,
        "logicalWidth": lw,
        "logicalHeight": lh,
        "scale": scale,
        "appName": info["appName"] ?? "",
        "bundleId": info["bundleId"] ?? "",
        "windowTitle": info["windowTitle"] ?? "",
    ]
}

// MARK: - Accessibility UI Tree

let interactiveRoles: Set<String> = [
    "AXButton", "AXTextField", "AXTextArea", "AXSecureTextField", "AXSearchField",
    "AXCheckBox", "AXRadioButton", "AXPopUpButton", "AXMenuButton", "AXMenuItem",
    "AXLink", "AXTab", "AXTabGroup", "AXSlider", "AXComboBox", "AXSwitch",
    "AXRow", "AXCell", "AXStaticText", "AXHeading", "AXImage", "AXToolbar", "AXWindow"
]

func walkAX(_ el: AXUIElement, depth: Int, maxDepth: Int, count: inout Int, maxNodes: Int, truncated: inout Bool) -> [String: Any]? {
    if count >= maxNodes {
        truncated = true
        return nil
    }
    let role = axStringAttr(el, kAXRoleAttribute)
    let subrole = axStringAttr(el, kAXSubroleAttribute)
    let title = axStringAttr(el, kAXTitleAttribute)
    let desc = axStringAttr(el, kAXDescriptionAttribute)
    var val = axStringAttr(el, kAXValueAttribute)
    if role == "AXSecureTextField" {
        val = "***"
    } else if val.count > 160 {
        val = String(val.prefix(160)) + "…"
    }
    let frame = axFrame(el)
    let enabled = axBoolAttr(el, kAXEnabledAttribute, fallback: true)

    var childNodes: [[String: Any]] = []
    if depth < maxDepth {
        var childrenRef: CFTypeRef?
        if AXUIElementCopyAttributeValue(el, kAXChildrenAttribute as CFString, &childrenRef) == .success,
           let children = childrenRef as? [AXUIElement] {
            for ch in children {
                if count >= maxNodes {
                    truncated = true
                    break
                }
                if let node = walkAX(ch, depth: depth + 1, maxDepth: maxDepth, count: &count, maxNodes: maxNodes, truncated: &truncated) {
                    childNodes.append(node)
                }
            }
        }
    }

    let hasText = !title.isEmpty || !desc.isEmpty || !val.isEmpty
    let keep = interactiveRoles.contains(role) || hasText || !childNodes.isEmpty
    if !keep {
        return nil
    }
    // Flatten pure layout wrapper nodes with a single child and no labels
    if !hasText && !interactiveRoles.contains(role) && childNodes.count == 1 {
        return childNodes[0]
    }

    count += 1
    var out: [String: Any] = [
        "role": role,
        "x": round(frame.origin.x * 10) / 10,
        "y": round(frame.origin.y * 10) / 10,
        "w": round(frame.size.width * 10) / 10,
        "h": round(frame.size.height * 10) / 10,
        "enabled": enabled,
    ]
    if !subrole.isEmpty { out["subrole"] = subrole }
    if !title.isEmpty { out["title"] = title }
    if !desc.isEmpty { out["description"] = desc }
    if !val.isEmpty { out["value"] = val }
    if !childNodes.isEmpty { out["children"] = childNodes }
    return out
}

func handleUITree(maxDepth: Int, maxNodes: Int) throws -> [String: Any] {
    if !AXIsProcessTrusted() {
        throw NSError(domain: "omni-cu", code: 11, userInfo: [NSLocalizedDescriptionKey: "Accessibility permission not granted. Enable Omni in System Settings > Privacy & Security > Accessibility."])
    }
    guard let app = NSWorkspace.shared.frontmostApplication else {
        throw NSError(domain: "omni-cu", code: 12, userInfo: [NSLocalizedDescriptionKey: "No frontmost application"])
    }
    let axApp = AXUIElementCreateApplication(app.processIdentifier)
    var rootEl: AXUIElement = axApp
    var winTitle = ""
    var winRef: CFTypeRef?
    if AXUIElementCopyAttributeValue(axApp, kAXFocusedWindowAttribute as CFString, &winRef) == .success,
       let wr = winRef, CFGetTypeID(wr) == AXUIElementGetTypeID() {
        rootEl = wr as! AXUIElement
        winTitle = axStringAttr(rootEl, kAXTitleAttribute)
    }
    var count = 0
    var truncated = false
    let depthLimit = max(1, min(maxDepth > 0 ? maxDepth : 6, 10))
    let nodeLimit = max(20, min(maxNodes > 0 ? maxNodes : 220, 500))
    var elements: [[String: Any]] = []
    if let rootNode = walkAX(rootEl, depth: 0, maxDepth: depthLimit, count: &count, maxNodes: nodeLimit, truncated: &truncated) {
        elements.append(rootNode)
    }
    return [
        "appName": app.localizedName ?? "",
        "bundleId": app.bundleIdentifier ?? "",
        "windowTitle": winTitle,
        "elements": elements,
        "nodeCount": count,
        "truncated": truncated,
    ]
}

// MARK: - Mouse / Keyboard / Scroll Actions

func ensureAXForInput() throws {
    if !AXIsProcessTrusted() {
        throw NSError(domain: "omni-cu", code: 13, userInfo: [NSLocalizedDescriptionKey: "Accessibility permission not granted. Enable Omni in System Settings > Privacy & Security > Accessibility."])
    }
}

func postMouse(_ type: CGEventType, _ point: CGPoint, _ button: CGMouseButton, clickState: Int64 = 1) {
    if let ev = CGEvent(mouseEventSource: nil, mouseType: type, mouseCursorPosition: point, mouseButton: button) {
        ev.setIntegerValueField(.mouseEventClickState, value: clickState)
        ev.post(tap: .cghidEventTap)
    }
}

func handleClick(action: String, x: Double, y: Double, toX: Double, toY: Double) throws -> [String: Any] {
    try ensureAXForInput()
    let pt = CGPoint(x: x, y: y)
    switch action.lowercased() {
    case "move":
        postMouse(.mouseMoved, pt, .left)
    case "right":
        postMouse(.mouseMoved, pt, .right)
        usleep(15_000)
        postMouse(.rightMouseDown, pt, .right)
        usleep(20_000)
        postMouse(.rightMouseUp, pt, .right)
    case "double":
        postMouse(.mouseMoved, pt, .left)
        usleep(15_000)
        postMouse(.leftMouseDown, pt, .left, clickState: 1)
        postMouse(.leftMouseUp, pt, .left, clickState: 1)
        usleep(35_000)
        postMouse(.leftMouseDown, pt, .left, clickState: 2)
        postMouse(.leftMouseUp, pt, .left, clickState: 2)
    case "drag":
        let dst = CGPoint(x: toX, y: toY)
        postMouse(.mouseMoved, pt, .left)
        usleep(15_000)
        postMouse(.leftMouseDown, pt, .left)
        let steps = 12
        for i in 1...steps {
            let t = CGFloat(i) / CGFloat(steps)
            let mid = CGPoint(x: pt.x + (dst.x - pt.x) * t, y: pt.y + (dst.y - pt.y) * t)
            postMouse(.leftMouseDragged, mid, .left)
            usleep(12_000)
        }
        postMouse(.leftMouseUp, dst, .left)
    default: // "left"
        postMouse(.mouseMoved, pt, .left)
        usleep(15_000)
        postMouse(.leftMouseDown, pt, .left)
        usleep(20_000)
        postMouse(.leftMouseUp, pt, .left)
    }
    return ["ok": true]
}

func handleScroll(x: Double, y: Double, dx: Int, dy: Int) throws -> [String: Any] {
    try ensureAXForInput()
    let pt = CGPoint(x: x, y: y)
    postMouse(.mouseMoved, pt, .left)
    usleep(15_000)
    if let ev = CGEvent(scrollWheelEvent2Source: nil, units: .line, wheelCount: 2, wheel1: Int32(dy), wheel2: Int32(dx), wheel3: 0) {
        ev.location = pt
        ev.post(tap: .cghidEventTap)
    }
    return ["ok": true]
}

let keyCodeMap: [String: CGKeyCode] = [
    "a": 0, "s": 1, "d": 2, "f": 3, "h": 4, "g": 5, "z": 6, "x": 7, "c": 8, "v": 9,
    "b": 11, "q": 12, "w": 13, "e": 14, "r": 15, "y": 16, "t": 17, "1": 18, "2": 19,
    "3": 20, "4": 21, "6": 22, "5": 23, "=": 24, "9": 25, "7": 26, "-": 27, "8": 28,
    "0": 29, "]": 30, "o": 31, "u": 32, "[": 33, "i": 34, "p": 35, "return": 36, "enter": 36,
    "l": 37, "j": 38, "'": 39, "k": 40, ";": 41, "\\": 42, ",": 43, "/": 44, "n": 45,
    "m": 46, ".": 47, "tab": 48, "space": 49, "`": 50, "backspace": 51, "delete": 51,
    "escape": 53, "esc": 53, "f1": 122, "f2": 120, "f3": 99, "f4": 118, "f5": 96,
    "f6": 97, "f7": 98, "f8": 100, "f9": 101, "f10": 109, "f11": 103, "f12": 111,
    "home": 115, "pageup": 116, "forwarddelete": 117, "end": 119, "pagedown": 121,
    "left": 123, "right": 124, "down": 125, "up": 126,
]

func postKeyCombo(_ combo: String) throws {
    let parts = combo.lowercased().split(separator: "+").map { String($0).trimmingCharacters(in: .whitespaces) }
    var flags: CGEventFlags = []
    var keyPart = ""
    for p in parts {
        switch p {
        case "cmd", "command", "meta", "super": flags.insert(.maskCommand)
        case "ctrl", "control": flags.insert(.maskControl)
        case "alt", "opt", "option": flags.insert(.maskAlternate)
        case "shift": flags.insert(.maskShift)
        default: keyPart = p
        }
    }
    guard let code = keyCodeMap[keyPart] else {
        throw NSError(domain: "omni-cu", code: 14, userInfo: [NSLocalizedDescriptionKey: "Unsupported key name: \(combo)"])
    }
    if let down = CGEvent(keyboardEventSource: nil, virtualKey: code, keyDown: true),
       let up = CGEvent(keyboardEventSource: nil, virtualKey: code, keyDown: false) {
        down.flags = flags
        up.flags = flags
        down.post(tap: .cghidEventTap)
        usleep(20_000)
        up.post(tap: .cghidEventTap)
    }
}

func handleKey(combo: String) throws -> [String: Any] {
    try ensureAXForInput()
    try postKeyCombo(combo)
    return ["ok": true]
}

func handleType(text: String) throws -> [String: Any] {
    try ensureAXForInput()
    let isSimpleASCII = text.count <= 48 && text.unicodeScalars.allSatisfy { $0.value >= 32 && $0.value <= 126 }
    if isSimpleASCII {
        for ch in text.utf16 {
            var codeUnit = ch
            if let down = CGEvent(keyboardEventSource: nil, virtualKey: 0, keyDown: true),
               let up = CGEvent(keyboardEventSource: nil, virtualKey: 0, keyDown: false) {
                down.keyboardSetUnicodeString(stringLength: 1, unicodeString: &codeUnit)
                up.keyboardSetUnicodeString(stringLength: 1, unicodeString: &codeUnit)
                down.post(tap: .cghidEventTap)
                up.post(tap: .cghidEventTap)
                usleep(8_000)
            }
        }
        return ["ok": true]
    }
    // Safe CJK / multiline input via NSPasteboard + Cmd+V with previous clipboard restoration
    let pb = NSPasteboard.general
    let prevString = pb.string(forType: .string)
    pb.clearContents()
    pb.setString(text, forType: .string)
    usleep(25_000)
    try postKeyCombo("cmd+v")
    usleep(80_000)
    if let prev = prevString {
        pb.clearContents()
        pb.setString(prev, forType: .string)
    }
    return ["ok": true]
}

// MARK: - Applications

func handleListApps() -> [[String: Any]] {
    let frontPID = NSWorkspace.shared.frontmostApplication?.processIdentifier ?? -1
    var out: [[String: Any]] = []
    for app in NSWorkspace.shared.runningApplications {
        if app.activationPolicy != .regular { continue }
        out.append([
            "name": app.localizedName ?? "",
            "bundleId": app.bundleIdentifier ?? "",
            "pid": Int(app.processIdentifier),
            "active": app.processIdentifier == frontPID,
        ])
    }
    return out
}

func handleOpenApp(name: String) throws -> [String: Any] {
    let query = name.trimmingCharacters(in: .whitespacesAndNewlines)
    if query.isEmpty {
        throw NSError(domain: "omni-cu", code: 15, userInfo: [NSLocalizedDescriptionKey: "App name or bundle ID is required"])
    }
    // Try activating an already-running app first
    for app in NSWorkspace.shared.runningApplications {
        let an = app.localizedName ?? ""
        let bid = app.bundleIdentifier ?? ""
        if an.caseInsensitiveCompare(query) == .orderedSame || bid.caseInsensitiveCompare(query) == .orderedSame {
            app.activate(options: [.activateAllWindows])
            return [
                "name": an,
                "bundleId": bid,
                "pid": Int(app.processIdentifier),
                "active": true,
            ]
        }
    }
    // Launch via bundle ID or /usr/bin/open -a
    let proc = Process()
    proc.executableURL = URL(fileURLWithPath: "/usr/bin/open")
    if query.contains(".") && !query.contains(" ") {
        proc.arguments = ["-b", query]
    } else {
        proc.arguments = ["-a", query]
    }
    try proc.run()
    proc.waitUntilExit()
    if proc.terminationStatus != 0 {
        throw NSError(domain: "omni-cu", code: 16, userInfo: [NSLocalizedDescriptionKey: "Failed to open application: \(query)"])
    }
    usleep(250_000)
    let front = frontmostAppInfo()
    return [
        "name": front["appName"] ?? query,
        "bundleId": front["bundleId"] ?? "",
        "pid": front["pid"] ?? 0,
        "active": true,
    ]
}

// MARK: - Main JSON-RPC Loop

@main
struct OmniCUHelper {
    static func main() async {
        // One-shot permission check flag for fast CLI probes
        if CommandLine.arguments.contains("--check-permissions") {
            writeJSONLine(handlePermissions(prompt: false))
            return
        }
        while let line = readLine(strippingNewline: true) {
            let trimmed = line.trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmed.isEmpty { continue }
            guard let data = trimmed.data(using: .utf8),
                  let req = try? JSONDecoder().decode(RPCRequest.self, from: data) else {
                writeError(id: 0, message: "Invalid JSON-RPC request")
                continue
            }
            do {
                switch req.method {
                case "permissions":
                    let prompt = paramBool(req.params, "prompt", false)
                    writeResult(id: req.id, result: handlePermissions(prompt: prompt))
                case "frontmost":
                    writeResult(id: req.id, result: frontmostAppInfo())
                case "screenshot":
                    let maxDim = paramInt(req.params, "maxDim", 1280)
                    let res = try await handleScreenshot(maxDim: maxDim)
                    writeResult(id: req.id, result: res)
                case "ui_tree":
                    let maxDepth = paramInt(req.params, "maxDepth", 6)
                    let maxNodes = paramInt(req.params, "maxNodes", 220)
                    let res = try handleUITree(maxDepth: maxDepth, maxNodes: maxNodes)
                    writeResult(id: req.id, result: res)
                case "click":
                    let res = try handleClick(
                        action: paramString(req.params, "action", "left"),
                        x: paramDouble(req.params, "x", 0),
                        y: paramDouble(req.params, "y", 0),
                        toX: paramDouble(req.params, "toX", 0),
                        toY: paramDouble(req.params, "toY", 0)
                    )
                    writeResult(id: req.id, result: res)
                case "type":
                    let res = try handleType(text: paramString(req.params, "text", ""))
                    writeResult(id: req.id, result: res)
                case "key":
                    let res = try handleKey(combo: paramString(req.params, "combo", ""))
                    writeResult(id: req.id, result: res)
                case "scroll":
                    let res = try handleScroll(
                        x: paramDouble(req.params, "x", 0),
                        y: paramDouble(req.params, "y", 0),
                        dx: paramInt(req.params, "dx", 0),
                        dy: paramInt(req.params, "dy", 0)
                    )
                    writeResult(id: req.id, result: res)
                case "apps":
                    writeResult(id: req.id, result: handleListApps())
                case "open_app":
                    let res = try handleOpenApp(name: paramString(req.params, "name", ""))
                    writeResult(id: req.id, result: res)
                case "ping":
                    writeResult(id: req.id, result: ["ok": true])
                default:
                    writeError(id: req.id, message: "Unknown method: \(req.method)")
                }
            } catch {
                writeError(id: req.id, message: error.localizedDescription)
            }
        }
    }
}
