#if canImport(UIKit)
import UIKit
import UIKit.UIGestureRecognizerSubclass
import CommonCrypto
#if canImport(AsukaOps)
import AsukaOps
#endif
#if canImport(CAsuka)
@_implementationOnly import CAsuka
#endif

// Images

/// An SVG document the core read (an Image whose source is SVG: read the
/// same on every platform, core/src/ui/svg.c), drawn as a display list
/// with Core Graphics at the size it's shown.
final class AsukaSVG: @unchecked Sendable {
    let doc: [UInt8]
    let size: CGSize

    /// The document data holds, if it's SVG (any thread).
    init?(_ data: Data) {
        #if canImport(CAsuka)
        var out: UnsafeMutablePointer<UInt8>? = nil
        let n = data.withUnsafeBytes { b in asuka_svg_parse(b.bindMemory(to: UInt8.self).baseAddress, b.count, &out) }
        guard n > 0, let out else { return nil }
        doc = Array(UnsafeBufferPointer(start: out, count: n))
        asuka_free(out)
        var w: Float = 0, h: Float = 0
        _ = asuka_svg_size(doc, doc.count, &w, &h)
        size = CGSize(width: CGFloat(w), height: CGFloat(h))
        #else
        return nil
        #endif
    }

    /// Its display list in a box of size, fitted by mode (an ImageMode).
    func commands(_ size: CGSize, mode: Int32) -> [UInt8] {
        #if canImport(CAsuka)
        var out: UnsafeMutablePointer<UInt8>? = nil
        let n = asuka_svg_draw(doc, doc.count, Float(size.width), Float(size.height), mode, 0, 0, &out)
        guard n > 0, let out else { return [] }
        defer { asuka_free(out) }
        return Array(UnsafeBufferPointer(start: out, count: n))
        #else
        return []
        #endif
    }
}

/// Loads images off the main thread: fetched (http, https; kept on disk,
/// AsukaDiskCache) or read (the app's assets), decoded and prepared for
/// display there, then cached in memory. An Image's Cache says where it's
/// kept: Default, in memory and (fetched, unless no-store) on disk;
/// Memory, never on disk; None, nowhere,
/// loaded each time. The caches key by the URL alone; Headers go with the
/// request.
final class AsukaImageLoader: @unchecked Sendable {
    static let shared = AsukaImageLoader()
    private let cache = NSCache<NSString, UIImage>()
    private let queue = DispatchQueue(label: "asuka.images", qos: .userInitiated, attributes: .concurrent)
    /// Loads under way, by source and where they keep it: one in flight
    /// each, whoever asks (an Image, a prefetch). Main thread only.
    private var waiting: [String: [(Result<UIImage, Error>) -> Void]] = [:]
    let disk: AsukaDiskCache
    /// Its fetches: what's on disk is AsukaDiskCache's alone (never
    /// URLSession's cache too, which Memory and None mustn't write).
    private let session: URLSession = {
        let c = URLSessionConfiguration.default
        c.urlCache = nil
        c.requestCachePolicy = .reloadIgnoringLocalCacheData
        return URLSession(configuration: c)
    }()

    init(disk: AsukaDiskCache = .images) {
        self.disk = disk
        cache.totalCostLimit = 64 << 20
    }

    func cached(_ source: String) -> UIImage? { cache.object(forKey: source as NSString) }

    /// Where a load of policy (an ImageCache) may read and keep the image:
    /// in memory, on disk (for one fetched over http(s)).
    static func policy(_ cache: Int32) -> (memory: Bool, disk: Bool) {
        switch AsukaImageCache(rawValue: cache) {
        case .memory: return (true, false)
        case .some(.none): return (false, false)
        default: return (true, true)
        }
    }

    /// Forgets what's kept: the decoded images in memory, the files on
    /// disk. Images showing keep theirs.
    func clear(memory: Bool, disk clearDisk: Bool) {
        if memory { cache.removeAllObjects() }
        if clearDisk {
            let d = disk
            queue.async(flags: .barrier) { d.removeAll() }
        }
    }

    /// Calls done on the main thread.
    @MainActor func load(_ source: String, headers: [String: String] = [:], cache policy: Int32 = 0, done: @escaping (Result<UIImage, Error>) -> Void) {
        let keep = Self.policy(policy)
        if keep.memory, let img = cached(source) { done(.success(img)); return }
        let key = "\(policy):\(source)"
        if waiting[key] != nil { waiting[key]!.append(done); return }
        waiting[key] = [done]
        let finish: @Sendable (Result<UIImage, Error>) -> Void = { r in
            DispatchQueue.main.async {
                if keep.memory, case .success(let img) = r {
                    let px = img.size.width * img.size.height * img.scale * img.scale * 4
                    self.cache.setObject(img, forKey: source as NSString, cost: Int(px))
                }
                let fs = self.waiting.removeValue(forKey: key) ?? []
                for f in fs { f(r) }
            }
        }
        if source.hasPrefix("http://") || source.hasPrefix("https://"), let url = URL(string: source) {
            let disk = self.disk
            var req = URLRequest(url: url)
            for (k, v) in headers { req.setValue(v, forHTTPHeaderField: k) }
            let session = self.session
            queue.async {
                if keep.disk, let d = disk.read(source), case .success(let img) = Self.decode(d) {
                    finish(.success(img))
                    return
                }
                session.dataTask(with: req) { data, resp, err in
                    if let err { finish(.failure(err)); return }
                    if let h = resp as? HTTPURLResponse {
                        if !(200..<300).contains(h.statusCode) { finish(.failure(AsukaImageError("HTTP \(h.statusCode)"))); return }
                        let r = Self.decode(data)
                        if keep.disk, case .success = r, let data, AsukaDiskCache.storable(url, h) { disk.write(source, data) }
                        finish(r)
                        return
                    }
                    finish(Self.decode(data))
                }.resume()
            }
            return
        }
        queue.async {
            // A file (a picked photo), or one of the app's assets.
            let url = source.hasPrefix("/") ? URL(fileURLWithPath: source)
                : source.hasPrefix("file://") ? URL(string: source)
                : asukaAssets?.appendingPathComponent(source)
            finish(Self.decode(url.flatMap { try? Data(contentsOf: $0) }))
        }
    }

    private static func decode(_ data: Data?) -> Result<UIImage, Error> {
        // SVG: read by the core, kept as its document on a pixel that
        // stands in for it (AsukaImageView draws it at the size it shows).
        if let data, let svg = AsukaSVG(data) {
            let f = UIGraphicsImageRendererFormat()
            f.scale = 1
            f.opaque = false
            let img = UIGraphicsImageRenderer(size: CGSize(width: 1, height: 1), format: f).image { _ in }
            objc_setAssociatedObject(img, &asukaSVGKey, svg, .OBJC_ASSOCIATION_RETAIN)
            return .success(img)
        }
        // One point per pixel, as on the web; decoded now, off the main thread.
        guard let data, let img = UIImage(data: data, scale: 1) else { return .failure(AsukaImageError("can't decode the image")) }
        let shown = img.preparingForDisplay() ?? img
        // An animated file (GIF, APNG, WebP, HEICS): its first frame, and
        // the file, which ImageIO plays (AsukaImageView).
        if let src = CGImageSourceCreateWithData(data as CFData, nil), CGImageSourceGetCount(src) > 1 {
            objc_setAssociatedObject(shown, &asukaAnimatedKey, data as NSData, .OBJC_ASSOCIATION_RETAIN)
        }
        return .success(shown)
    }
}

nonisolated(unsafe) private var asukaAnimatedKey = 0
nonisolated(unsafe) private var asukaSVGKey = 0

extension UIImage {
    /// The file of an animated image the loader decoded (its frames' source).
    var asukaAnimation: Data? { objc_getAssociatedObject(self, &asukaAnimatedKey) as? Data }
    /// The SVG document a loaded image stands in for.
    var asukaSVG: AsukaSVG? { objc_getAssociatedObject(self, &asukaSVGKey) as? AsukaSVG }
    /// Its size in points: an SVG's, else one point per pixel.
    var asukaNaturalSize: CGSize { asukaSVG?.size ?? CGSize(width: size.width * scale, height: size.height * scale) }

    /// An SVG drawn at size, as an image's mode fits it (the core's
    /// display list, replayed), its colors resolved in traits.
    static func asukaDraw(_ svg: AsukaSVG, _ size: CGSize, mode: Int32, _ traits: UITraitCollection) -> UIImage {
        let cmds = svg.commands(size, mode: mode)
        let f = UIGraphicsImageRendererFormat(for: traits)
        f.opaque = false
        return UIGraphicsImageRenderer(size: size, format: f).image { ctx in
            AsukaCanvasView.replay(ctx.cgContext, cmds, traits)
        }
    }

    /// An image of the core's pixels: RGBA, 8 bits each, not premultiplied
    /// (PlaceholderImage: u32 width, u32 height, the pixels).
    static func asukaPixels(_ b: UnsafeRawBufferPointer) -> UIImage? {
        guard b.count >= 8 else { return nil }
        let w = Int(b.loadUnaligned(fromByteOffset: 0, as: UInt32.self).littleEndian)
        let h = Int(b.loadUnaligned(fromByteOffset: 4, as: UInt32.self).littleEndian)
        guard w > 0, h > 0, b.count >= 8 + w * h * 4,
              let provider = CGDataProvider(data: Data(b[8..<(8 + w * h * 4)]) as CFData),
              let cg = CGImage(width: w, height: h, bitsPerComponent: 8, bitsPerPixel: 32, bytesPerRow: w * 4,
                               space: CGColorSpace(name: CGColorSpace.sRGB)!,
                               bitmapInfo: CGBitmapInfo(rawValue: CGImageAlphaInfo.last.rawValue),
                               provider: provider, decode: nil, shouldInterpolate: true, intent: .defaultIntent)
        else { return nil }
        return UIImage(cgImage: cg, scale: 1, orientation: .up)
    }
}

/// An Image's view: the picture, a placeholder over it until the picture
/// arrives (an asset, or the core's decoded hash: in its own mode), the
/// arrival cross-dissolving, and an animated picture's frames, which
/// ImageIO times and loops as the file says (CGAnimateImageDataWithBlock)
/// while the view is in a window and not paused.
final class AsukaImageView: UIImageView {
    let placeholderView = UIImageView()
    /// PlaceholderMode (-1: the image's), Transition (seconds).
    var placeholderMode: Int32 = -1 { didSet { syncPlaceholderMode() } }
    var transition: Double = 0
    var tinted = false
    /// Headers and Cache (an ImageCache): for the loads of the sources that follow.
    var headers: [String: String] = [:]
    var cachePolicy: Int32 = 0
    var paused = false { didSet { if paused != oldValue { restartFrames() } } }
    private var animation: Data?
    private var frame0 = 0
    private var generation = 0
    /// An SVG picture (and placeholder): drawn at the size the view
    /// shows it, again when that, its mode or the appearance changes.
    private var svg: AsukaSVG?
    private var placeholderSVG: AsukaSVG?
    private var svgDrawn: (CGSize, UIView.ContentMode, UIUserInterfaceStyle)?
    private var placeholderDrawn: (CGSize, UIView.ContentMode, UIUserInterfaceStyle)?
    private var placeholderTemplate = false

    override init(frame: CGRect) {
        super.init(frame: frame)
        contentMode = .scaleAspectFit
        placeholderView.isHidden = true
        placeholderView.isUserInteractionEnabled = false
        placeholderView.clipsToBounds = true
        addSubview(placeholderView)
    }
    required init?(coder: NSCoder) { fatalError() }

    override var contentMode: UIView.ContentMode { didSet { syncPlaceholderMode(); drawSVG() } }
    override var tintColor: UIColor! { didSet { placeholderView.tintColor = tintColor } }

    override func layoutSubviews() {
        super.layoutSubviews()
        placeholderView.frame = bounds
        drawSVG()
    }

    override func traitCollectionDidChange(_ previous: UITraitCollection?) {
        super.traitCollectionDidChange(previous)
        if previous?.userInterfaceStyle != traitCollection.userInterfaceStyle || previous?.displayScale != traitCollection.displayScale {
            svgDrawn = nil
            placeholderDrawn = nil
            drawSVG()
        }
    }

    /// The ImageMode a content mode is.
    static func imageMode(_ m: UIView.ContentMode) -> Int32 {
        switch m {
        case .scaleAspectFill: return AsukaImageMode.fill.rawValue
        case .scaleToFill: return AsukaImageMode.stretch.rawValue
        case .center: return AsukaImageMode.center.rawValue
        default: return AsukaImageMode.fit.rawValue
        }
    }

    /// Draws the SVG picture and placeholder at the view's size, in its
    /// mode (the core fits it: the image is the view's size), unless
    /// they're drawn so already.
    private func drawSVG() {
        let size = bounds.size
        guard size.width > 0, size.height > 0 else { return }
        let style = traitCollection.userInterfaceStyle
        if let svg, svgDrawn.map({ $0.0 != size || $0.1 != contentMode || $0.2 != style }) ?? true {
            svgDrawn = (size, contentMode, style)
            let img = UIImage.asukaDraw(svg, size, mode: Self.imageMode(contentMode), traitCollection)
            image = tinted ? img.withRenderingMode(.alwaysTemplate) : img
        }
        let pm = placeholderView.contentMode
        if let svg = placeholderSVG, placeholderDrawn.map({ $0.0 != size || $0.1 != pm || $0.2 != style }) ?? true {
            placeholderDrawn = (size, pm, style)
            let img = UIImage.asukaDraw(svg, size, mode: Self.imageMode(pm), traitCollection)
            placeholderView.image = placeholderTemplate ? img.withRenderingMode(.alwaysTemplate) : img
        }
    }

    private func syncPlaceholderMode() {
        switch placeholderMode {
        case -1: placeholderView.contentMode = contentMode
        default: placeholderView.contentMode = AsukaImageView.contentMode(placeholderMode)
        }
        drawSVG()
    }

    static func contentMode(_ m: Int32) -> UIView.ContentMode {
        switch AsukaImageMode(rawValue: m) {
        case .fill: return .scaleAspectFill
        case .stretch: return .scaleToFill
        case .center: return .center
        default: return .scaleAspectFit
        }
    }

    var showsPlaceholder: Bool { !placeholderView.isHidden && placeholderView.image != nil }

    /// Shows a placeholder until the picture arrives (nil: none).
    func setPlaceholder(_ img: UIImage?, template: Bool) {
        placeholderView.layer.removeAllAnimations()
        placeholderView.alpha = 1
        placeholderSVG = img?.asukaSVG
        placeholderTemplate = template
        placeholderDrawn = nil
        placeholderView.image = placeholderSVG != nil ? nil : template ? img?.withRenderingMode(.alwaysTemplate) : img
        placeholderView.isHidden = img == nil
        drawSVG()
    }

    /// Takes the picture away (a new source is loading).
    func clear() {
        stopFrames()
        animation = nil
        svg = nil
        image = nil
    }

    /// Shows the picture: faded in over the placeholder (or from
    /// nothing) for Transition, then the placeholder goes.
    func show(_ img: UIImage) {
        layer.removeAnimation(forKey: "asuka.image")
        let d = transition < 0 ? 0 : transition > 0 ? transition : showsPlaceholder ? 0.25 : 0
        svg = img.asukaSVG
        svgDrawn = nil
        if svg != nil {
            image = nil
            drawSVG()
        } else {
            image = tinted ? img.withRenderingMode(.alwaysTemplate) : img
        }
        animation = img.asukaAnimation
        frame0 = 0
        restartFrames()
        guard d > 0, window != nil else {
            setPlaceholder(nil, template: false)
            return
        }
        let t = CATransition()
        t.type = .fade
        t.duration = d
        t.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
        layer.add(t, forKey: "asuka.image")
        if showsPlaceholder {
            UIView.animate(withDuration: d, delay: 0, options: [.allowUserInteraction, .beginFromCurrentState], animations: {
                self.placeholderView.alpha = 0
            }) { [weak self] done in
                if done, let self, self.placeholderView.alpha == 0 { self.setPlaceholder(nil, template: false) }
            }
        }
    }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        restartFrames()
    }

    private func stopFrames() { generation += 1 }

    /// Plays the animation from the frame it's at, if it has one, is
    /// shown, and isn't paused.
    private func restartFrames() {
        stopFrames()
        guard let data = animation, window != nil, !paused else { return }
        let gen = generation
        let options = [kCGImageAnimationStartIndex: frame0] as CFDictionary
        CGAnimateImageDataWithBlock(data as CFData, options) { [weak self] index, cg, stop in
            guard let self, self.generation == gen else { stop.pointee = true; return }
            self.frame0 = index
            let img = UIImage(cgImage: cg, scale: 1, orientation: .up)
            self.image = self.tinted ? img.withRenderingMode(.alwaysTemplate) : img
        }
    }
}

/// Files kept across launches in the app's caches (which the system may
/// clear), the least recently used going first past a limit.
final class AsukaDiskCache: @unchecked Sendable {
    /// Images fetched over http(s), up to 256 MB.
    static let images = AsukaDiskCache("asuka-images", limit: 256 << 20)

    let dir: URL
    let limit: Int
    private let lock = NSLock()
    private var trimming = false

    init(_ name: String, limit: Int) {
        dir = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask)[0].appendingPathComponent(name, isDirectory: true)
        self.limit = limit
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    }

    private func file(_ key: String) -> URL {
        var h = [UInt8](repeating: 0, count: Int(CC_SHA256_DIGEST_LENGTH))
        let k = Array(key.utf8)
        CC_SHA256(k, CC_LONG(k.count), &h)
        return dir.appendingPathComponent(h.map { String(format: "%02x", $0) }.joined())
    }

    func read(_ key: String) -> Data? {
        let f = file(key)
        guard let d = try? Data(contentsOf: f) else { return nil }
        try? FileManager.default.setAttributes([.modificationDate: Date()], ofItemAtPath: f.path) // used now
        return d
    }

    func write(_ key: String, _ data: Data) {
        try? data.write(to: file(key), options: .atomic)
        lock.lock()
        let start = !trimming
        trimming = true
        lock.unlock()
        // Once a launch, after it has written: what's past the limit goes.
        if start { DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + 5) { self.trim() } }
    }

    /// Every file it keeps goes.
    func removeAll() {
        guard let files = try? FileManager.default.contentsOfDirectory(at: dir, includingPropertiesForKeys: nil) else { return }
        for f in files { try? FileManager.default.removeItem(at: f) }
    }

    func trim() {
        let keys: [URLResourceKey] = [.fileSizeKey, .contentModificationDateKey]
        guard let files = try? FileManager.default.contentsOfDirectory(at: dir, includingPropertiesForKeys: keys) else { return }
        var list = files.compactMap { f -> (URL, Int, Date)? in
            guard let v = try? f.resourceValues(forKeys: Set(keys)) else { return nil }
            return (f, v.fileSize ?? 0, v.contentModificationDate ?? .distantPast)
        }
        var total = list.reduce(0) { $0 + $1.1 }
        list.sort { $0.2 < $1.2 }
        for (f, size, _) in list where total > limit {
            try? FileManager.default.removeItem(at: f)
            total -= size
        }
    }

    /// Whether a response may be kept: not one that says not to, nor one
    /// from this machine (asuka dev's assets, which change).
    static func storable(_ url: URL, _ resp: HTTPURLResponse) -> Bool {
        if let cc = resp.value(forHTTPHeaderField: "Cache-Control")?.lowercased(), cc.contains("no-store") { return false }
        let h = url.host ?? ""
        return !(h == "localhost" || h == "127.0.0.1" || h == "::1" || h == "10.0.2.2")
    }
}

/// Name, value pairs (Headers' strings) as a request's headers.
func asukaHeaders(_ s: [String]) -> [String: String] {
    var h: [String: String] = [:]
    var i = 0
    while i + 1 < s.count {
        h[s[i]] = s[i + 1]
        i += 2
    }
    return h
}

/// The host's "image" module (platform/image): prefetch loads pictures
/// into the caches as an Image would, clearCache forgets them.
enum AsukaImageModule {
    /// prefetch's arguments: u32 n, n u32-length URLs, then u32 m (twice
    /// the headers) and m u32-length strings, name and value in turn. What
    /// runs short is left out.
    static func decodePrefetch(_ d: Data) -> (urls: [String], headers: [String: String]) {
        let b = [UInt8](d)
        var i = 0
        func u32() -> Int? {
            guard b.count - i >= 4 else { return nil }
            let v = Int(b[i]) | Int(b[i + 1]) << 8 | Int(b[i + 2]) << 16 | Int(b[i + 3]) << 24
            i += 4
            return v
        }
        func strings() -> [String] {
            guard let n = u32() else { return [] }
            var out: [String] = []
            for _ in 0..<n {
                guard let len = u32(), b.count - i >= len else { break }
                out.append(String(decoding: b[i..<i + len], as: UTF8.self))
                i += len
            }
            return out
        }
        let urls = strings()
        return (urls, asukaHeaders(strings()))
    }

    @MainActor static func methods(_ loader: AsukaImageLoader = .shared) -> [String: AsukaModuleMethod] {
        [
            "prefetch": { args, reply in
                let (urls, headers) = decodePrefetch(args)
                MainActor.assumeIsolated {
                    for u in urls where !u.isEmpty { loader.load(u, headers: headers) { _ in } }
                }
                reply(.success(Data()))
            },
            "clearCache": { args, reply in
                let flags = args.first ?? 3
                loader.clear(memory: flags & 1 != 0, disk: flags & 2 != 0)
                reply(.success(Data()))
            },
        ]
    }
}

struct AsukaImageError: LocalizedError {
    let message: String
    init(_ m: String) { message = m }
    var errorDescription: String? { message }
}

// Native views

/// A value of a native view's prop or event.
public enum AsukaNativeValue {
    case bool(Bool), int(Int64), float(Double), string(String)
    /// A typed view's prop or event (//asuka:view): its values, encoded.
    case bytes(Data)

    public var bool: Bool { if case .bool(let v) = self { return v }; return false }
    public var int: Int64 {
        switch self { case .int(let v): return v; case .float(let v): return Int64(v); default: return 0 }
    }
    public var float: Double {
        switch self { case .float(let v): return v; case .int(let v): return Double(v); default: return 0 }
    }
    public var string: String { if case .string(let v) = self { return v }; return "" }
    public var bytes: Data { if case .bytes(let v) = self { return v }; return Data() }
}

/// A view an app registers for ui.Native.
@MainActor public protocol AsukaNativeView: AnyObject {
    var view: UIView { get }
    func set(_ name: String, _ value: AsukaNativeValue)
}

/// What a native view is given: a way to send its events.
@MainActor public final class AsukaNativeContext {
    public let id: UInt32
    init(id: UInt32) { self.id = id }

    /// Sends an event to the view's ui.NativeProps.On handler.
    public func emit(_ name: String, _ values: [String: AsukaNativeValue] = [:]) {
        var w = AsukaWriter()
        w.string(name)
        w.u32(UInt32(values.count))
        for (k, v) in values { writeNative(&w, k, v) }
        let id = self.id
        let b = w.bytes
        AsukaRuntime.shared.emit(id, .native) { AsukaEvents.native(id, b) }
    }
}

func writeNative(_ w: inout AsukaWriter, _ k: String, _ v: AsukaNativeValue) {
    w.string(k)
    switch v {
    case .bool(let b): w.u8(1); w.u8(b ? 1 : 0)
    case .int(let i): w.u8(2); w.u64(UInt64(bitPattern: i))
    case .float(let f): w.u8(3); w.f64(f)
    case .string(let s): w.u8(4); w.string(s)
    case .bytes(let d): w.u8(5); w.u32(UInt32(d.count)); w.bytes.append(contentsOf: d)
    }
}

/// Holds a native view, which fills it; it measures as the native view.
final class AsukaNativeHostView: UIView {
    var content: UIView? {
        didSet {
            oldValue?.removeFromSuperview()
            guard let c = content else { return }
            c.frame = bounds
            c.autoresizingMask = [.flexibleWidth, .flexibleHeight]
            addSubview(c)
        }
    }
    override func sizeThatFits(_ size: CGSize) -> CGSize { content?.sizeThatFits(size) ?? .zero }
}

// Gestures

/// Lets a view's pan and pinch recognize together.
/// A pan whose translation counts from where the finger came down, as
/// Android's does: UIKit's starts at zero only once the finger has moved far
/// enough to be a pan, about 10 points later, and an app drawing from
/// location minus translation would start in the wrong place.
final class AsukaPanRecognizer: UIPanGestureRecognizer {
    private var down = CGPoint.zero
    /// What UIKit's translation leaves out, from the moment it began.
    var slop = CGPoint.zero

    /// PanMinDistance: how far the first touch moves before UIKit sees it
    /// move (its own slop is the least).
    private var minDistance: CGFloat = 0
    /// The pointer button that started this pan (AsukaPointerButton).
    var button: Int32 = AsukaPointerButton.primary.rawValue

    override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent) {
        if numberOfTouches == 0, let t = touches.first {
            down = t.location(in: nil)
            let node = view.flatMap { AsukaRuntime.shared.nodeID(of: $0) }.flatMap { AsukaRuntime.shared.nodes[$0] }
            minDistance = node?.panMinDistance ?? 0
            let mask = node?.panButtons ?? 1
            var btn = AsukaPointerButton.primary.rawValue
            #if !os(tvOS)
            let bm = event.buttonMask
            if !bm.isEmpty {
                if bm.contains(.secondary) {
                    btn = AsukaPointerButton.secondary.rawValue
                } else if (bm.rawValue & (1 << 2)) != 0 {
                    btn = AsukaPointerButton.middle.rawValue
                } else if !bm.contains(.primary) {
                    state = .failed
                    return
                }
            }
            #endif
            if (mask & (1 << btn)) == 0 {
                state = .failed
                return
            }
            button = btn
        }
        super.touchesBegan(touches, with: event)
    }

    override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent) {
        // Not yet a pan: the moves short of the distance aren't one's.
        if state == .possible, minDistance > 0, let t = touches.first {
            let p = t.location(in: nil)
            if hypot(p.x - down.x, p.y - down.y) < minDistance { return }
        }
        super.touchesMoved(touches, with: event)
    }

    /// How far the touch has moved from where it came down.
    var moved: CGPoint {
        let at = location(in: nil)
        return CGPoint(x: at.x - down.x, y: at.y - down.y)
    }

    func began() {
        let at = location(in: nil), t = translation(in: nil)
        slop = CGPoint(x: at.x - down.x - t.x, y: at.y - down.y - t.y)
    }
}

/// Also: a View's Pan along its PanAxis only, and with PanSimultaneous,
/// together with the scroll views around it.
final class AsukaGestureDelegate: NSObject, UIGestureRecognizerDelegate {
    private func node(_ g: UIGestureRecognizer) -> AsukaNode? {
        guard let v = g.view, let id = AsukaRuntime.shared.nodeID(of: v), let n = AsukaRuntime.shared.nodes[id], n.view === v else { return nil }
        return n
    }

    func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool {
        if g.view === other.view { return true }
        if g is AsukaPanRecognizer, let sv = other.view as? UIScrollView, other === sv.panGestureRecognizer,
           g.view?.isDescendant(of: sv) == true, node(g)?.panSimultaneous == true {
            return true
        }
        return false
    }

    /// A drag that moved first along the other axis isn't the pan: what's
    /// around it (a scroll view) has it.
    func gestureRecognizerShouldBegin(_ g: UIGestureRecognizer) -> Bool {
        guard let p = g as? AsukaPanRecognizer, let n = node(g) else { return true }
        let m = p.moved
        switch AsukaPanAxis(rawValue: n.panAxis) {
        case .horizontal: return abs(m.x) > abs(m.y)
        case .vertical: return abs(m.y) > abs(m.x)
        default: return true
        }
    }
}

@MainActor extension AsukaRuntime {
    /// Registers a native view kind for ui.Native. Packages' typed views
    /// (platform/camera's, platform/maps', platform/pay's buttons...) aren't
    /// registered: they're found as they're shown (AsukaNative.makeView).
    func registerNative(_ type: String, _ make: @escaping (AsukaNativeContext) -> AsukaNativeView) {
        nativeFactories[type] = make
    }

    func setMediaProp(_ n: AsukaNode, _ prop: UInt16, _ v: AsukaValue) -> Bool {
        switch (n.kind, prop) {
        case (.datePicker, AsukaProp.DatePicker.value):
            (n.view as? AsukaDatePickerView)?.picker.date = Date(timeIntervalSince1970: Double(v.int) / 1000)
            n.view.setNeedsLayout() // the date's text has its own width
        case (.datePicker, AsukaProp.DatePicker.mode):
            guard let d = (n.view as? AsukaDatePickerView)?.picker else { return true }
            switch AsukaDateMode(rawValue: v.enumValue) {
            case .time: d.datePickerMode = .time
            case .dateTime: d.datePickerMode = .dateAndTime
            default: d.datePickerMode = .date
            }
        case (.datePicker, AsukaProp.DatePicker.inline):
            (n.view as? AsukaDatePickerView)?.picker.preferredDatePickerStyle = v.bool ? .inline : .compact
            n.view.invalidateIntrinsicContentSize()
        case (.datePicker, AsukaProp.DatePicker.min):
            (n.view as? AsukaDatePickerView)?.picker.minimumDate = v.int == 0 ? nil : Date(timeIntervalSince1970: Double(v.int) / 1000)
        case (.datePicker, AsukaProp.DatePicker.max):
            (n.view as? AsukaDatePickerView)?.picker.maximumDate = v.int == 0 ? nil : Date(timeIntervalSince1970: Double(v.int) / 1000)
        case (.segmented, AsukaProp.Segmented.segments):
            guard case .bytes(let b) = v, let s = n.view as? UISegmentedControl else { return true }
            var r = AsukaReader(b)
            let selected = s.selectedSegmentIndex
            s.removeAllSegments()
            if b.count >= 4 {
                for i in 0..<Int(r.u32()) { s.insertSegment(withTitle: r.string(), at: i, animated: false) }
            }
            s.selectedSegmentIndex = selected < s.numberOfSegments ? selected : UISegmentedControl.noSegment
        case (.segmented, AsukaProp.Segmented.selected):
            (n.view as? UISegmentedControl)?.selectedSegmentIndex = Int(v.int)
        case (.pageControl, AsukaProp.PageControl.count):
            (n.view as? UIPageControl)?.numberOfPages = Int(v.int)
        case (.pageControl, AsukaProp.PageControl.page):
            (n.view as? UIPageControl)?.currentPage = Int(v.int)
        case (.progress, AsukaProp.Progress.value):
            guard let p = n.view as? UIProgressView else { return true }
            p.setProgress(Float(v.float), animated: p.window != nil)
        case (.progress, AsukaProp.Progress.indeterminate):
            break // UIKit's bar has no such state: its track shows
        case (.progressRing, AsukaProp.ProgressRing.value):
            (n.view as? AsukaProgressRing)?.set(CGFloat(v.float), animation)
        case (.progressRing, AsukaProp.ProgressRing.indeterminate):
            (n.view as? AsukaProgressRing)?.indeterminate = v.bool
        case (.symbol, AsukaProp.Symbol.name):
            guard let s = n.view as? AsukaSymbolView else { return true }
            s.node = n
            s.name = v.string
        #if ASUKA_VIDEO
        case (.video, AsukaProp.Video.source):
            (n.view as? AsukaVideoView)?.load(source: v.string)
        case (.video, AsukaProp.Video.mode):
            (n.view as? AsukaVideoView)?.setMode(AsukaImageMode(rawValue: v.enumValue) == .fill)
        case (.video, AsukaProp.Video.hideControls):
            (n.view as? AsukaVideoView)?.vc.showsPlaybackControls = !v.bool
        case (.video, AsukaProp.Video.autoPlay):
            (n.view as? AsukaVideoView)?.autoPlay = v.bool
        case (.video, AsukaProp.Video.loop):
            (n.view as? AsukaVideoView)?.loop = v.bool
        case (.video, AsukaProp.Video.muted):
            (n.view as? AsukaVideoView)?.player.isMuted = v.bool
        case (.video, AsukaProp.Video.rate):
            (n.view as? AsukaVideoView)?.setRate(v.float)
        case (.video, AsukaProp.Video.volume):
            (n.view as? AsukaVideoView)?.setVolume(v.float)
        case (.video, AsukaProp.Video.headers):
            if case .bytes(let b) = v { (n.view as? AsukaVideoView)?.setHeaders(b) }
        case (.video, AsukaProp.Video.poster):
            (n.view as? AsukaVideoView)?.setPoster(v.string)
        case (.video, AsukaProp.Video.startAt):
            (n.view as? AsukaVideoView)?.startAt = v.float
        case (.video, AsukaProp.Video.timeInterval):
            (n.view as? AsukaVideoView)?.setInterval(v.float)
        case (.video, AsukaProp.Video.subtitle):
            (n.view as? AsukaVideoView)?.setSubtitle(v.string)
        case (.video, AsukaProp.Video.audioTrack):
            (n.view as? AsukaVideoView)?.setAudioTrack(v.string)
        case (.video, AsukaProp.Video.subtitleFiles):
            break // AVFoundation adds no WebVTT file to a stream or a movie: the docs say so
        case (.video, AsukaProp.Video.pictureInPicture):
            (n.view as? AsukaVideoView)?.setPictureInPicture(v.bool)
        case (.video, AsukaProp.Video.autoPictureInPicture):
            (n.view as? AsukaVideoView)?.setAutoPictureInPicture(v.bool)
        #endif
        #if ASUKA_WEBVIEW
        case (.webView, AsukaProp.WebView.url):
            (n.view as? AsukaWebView)?.load(source: v.string)
        case (.webView, AsukaProp.WebView.html):
            if !v.string.isEmpty { (n.view as? AsukaWebView)?.loadHTMLString(v.string, baseURL: nil) }
        case (.webView, AsukaProp.WebView.preload):
            (n.view as? AsukaWebView)?.setPreload(v.string)
        case (.webView, AsukaProp.WebView.userAgent):
            (n.view as? AsukaWebView)?.customUserAgent = v.string.isEmpty ? nil : v.string
        case (.webView, AsukaProp.WebView.block):
            if case .bytes(let b) = v { (n.view as? AsukaWebView)?.setBlock(b) }
        case (.webView, AsukaProp.WebView.requests):
            break // iOS can't see a page's requests
        #endif
        case (.image, AsukaProp.Image.source):
            loadImage(n, v.string)
        case (.image, AsukaProp.Image.placeholder):
            n.imagePlaceholder = v.string
            showPlaceholder(n)
        case (.image, AsukaProp.Image.placeholderImage):
            guard case .bytes(let b) = v else { return true }
            n.imageHash = UIImage.asukaPixels(b)
            showPlaceholder(n)
        case (.image, AsukaProp.Image.placeholderMode):
            (n.view as? AsukaImageView)?.placeholderMode = v.enumValue
        case (.image, AsukaProp.Image.transition):
            (n.view as? AsukaImageView)?.transition = v.float
        case (.image, AsukaProp.Image.paused):
            (n.view as? AsukaImageView)?.paused = v.bool
        case (.image, AsukaProp.Image.headers):
            guard case .bytes(let b) = v else { return true }
            (n.view as? AsukaImageView)?.headers = asukaHeaders(AsukaInteraction.decodeStrings(b))
        case (.image, AsukaProp.Image.cache):
            (n.view as? AsukaImageView)?.cachePolicy = v.enumValue
        case (.image, AsukaProp.Image.mode):
            let iv = n.view as! UIImageView
            iv.contentMode = AsukaImageView.contentMode(v.enumValue)
            if iv.contentMode == .scaleAspectFill { iv.clipsToBounds = true }
        case (.native, AsukaProp.Native.type):
            // The host's own kinds, else a package's typed view (its
            // module's class # its name).
            let ctx = AsukaNativeContext(id: n.id)
            guard let nv = nativeFactories[v.string]?(ctx) ?? AsukaNative.makeView(v.string, ctx) else {
                print("asuka: no native view \"\(v.string)\": build the app with its packages' native code")
                return true
            }
            n.native = nv
            (n.view as? AsukaNativeHostView)?.content = nv.view
        case (.richText, AsukaProp.RichText.content):
            guard case .bytes(let b) = v else { return true }
            (n.view as? AsukaRichTextView)?.setContent(b)
        case (.richText, AsukaProp.RichText.inlines):
            guard case .bytes(let b) = v else { return true }
            (n.view as? AsukaRichTextView)?.setInlines(b)
        case (.native, AsukaProp.Native.prop):
            guard case .bytes(let b) = v, b.count >= 5 else { return true }
            var r = AsukaReader(b)
            let name = r.string()
            let value: AsukaNativeValue
            switch r.u8() {
            case 1: value = .bool(r.u8() != 0)
            case 2: value = .int(Int64(bitPattern: r.u64()))
            case 3: value = .float(r.f64())
            case 5: value = .bytes(Data(r.bytes()))
            default: value = .string(r.string())
            }
            n.native?.set(name, value)
        default:
            return false
        }
        return true
    }

    func loadImage(_ n: AsukaNode, _ source: String) {
        n.imageSource = source
        n.imageLoaded = false
        let iv = n.view as! AsukaImageView
        let id = n.id
        iv.clear()
        if source.isEmpty { showPlaceholder(n); return }
        let show = { [weak self] (r: Result<UIImage, Error>) in
            guard let self, let n = self.nodes[id], n.imageSource == source else { return }
            switch r {
            case .success(let img):
                n.imageLoaded = true
                iv.tinted = n.color != 0
                iv.show(img)
                let s = img.asukaNaturalSize
                let w = Double(s.width), h = Double(s.height)
                self.emit(id, .loaded) { AsukaEvents.loaded(id, x: w, y: h) }
                if img.asukaAnimation != nil { self.emit(id, .animated) { AsukaEvents.animated(id) } }
            case .failure(let e):
                let m = e.localizedDescription
                self.emit(id, .failed) { AsukaEvents.failed(id, m) }
            }
        }
        if AsukaImageLoader.policy(iv.cachePolicy).memory, let img = AsukaImageLoader.shared.cached(source) {
            iv.setPlaceholder(nil, template: false)
            show(.success(img))
        } else {
            showPlaceholder(n)
            AsukaImageLoader.shared.load(source, headers: iv.headers, cache: iv.cachePolicy, done: show)
        }
    }

    /// Shows an image's placeholder until (or unless) the image loads: the
    /// core's decoded hash, else the Placeholder image (tinted as the
    /// image is).
    func showPlaceholder(_ n: AsukaNode) {
        guard !n.imageLoaded, let iv = n.view as? AsukaImageView else { return }
        if let img = n.imageHash {
            iv.setPlaceholder(img, template: false)
            return
        }
        guard !n.imagePlaceholder.isEmpty else { iv.setPlaceholder(nil, template: false); return }
        let id = n.id, p = n.imagePlaceholder
        AsukaImageLoader.shared.load(p) { [weak self] r in
            guard let self, let n = self.nodes[id], !n.imageLoaded, n.imageHash == nil, n.imagePlaceholder == p, case .success(let img) = r else { return }
            iv.setPlaceholder(img, template: n.color != 0)
        }
    }

    func listenGesture(_ n: AsukaNode, _ e: AsukaEventKind) {
        let v = n.view
        switch e {
        case .pan:
            let g = AsukaPanRecognizer(target: self, action: #selector(panned(_:)))
            g.delegate = gestureDelegate
            v.addGestureRecognizer(g)
        #if !os(tvOS) // a remote neither pinches nor rotates
        case .pinch:
            let g = UIPinchGestureRecognizer(target: self, action: #selector(pinched(_:)))
            g.delegate = gestureDelegate
            v.addGestureRecognizer(g)
        case .rotate:
            let g = UIRotationGestureRecognizer(target: self, action: #selector(rotated(_:)))
            g.delegate = gestureDelegate
            v.addGestureRecognizer(g)
        #endif
        case .swipe:
            for d: UISwipeGestureRecognizer.Direction in [.right, .left, .up, .down] {
                let g = UISwipeGestureRecognizer(target: self, action: #selector(swiped(_:)))
                g.direction = d
                g.delegate = gestureDelegate
                v.addGestureRecognizer(g)
            }
        default:
            break
        }
    }

    private func gestureState(_ g: UIGestureRecognizer) -> Int32? {
        switch g.state {
        case .began: return AsukaGestureState.began.rawValue
        case .changed: return AsukaGestureState.changed.rawValue
        case .ended: return AsukaGestureState.ended.rawValue
        case .cancelled, .failed: return AsukaGestureState.cancelled.rawValue
        default: return nil
        }
    }

    @objc func panned(_ g: UIPanGestureRecognizer) {
        guard let v = g.view, let id = nodeID(of: v), let s = gestureState(g) else { return }
        var e = AsukaGesture()
        e.state = s
        var slop = CGPoint.zero
        if let r = g as? AsukaPanRecognizer {
            if g.state == .began { r.began() }
            slop = r.slop
            e.button = r.button
        }
        let p = g.location(in: v), t = g.translation(in: nil), vel = g.velocity(in: nil)
        e.x = Float(p.x); e.y = Float(p.y)
        e.translationX = Float(t.x + slop.x); e.translationY = Float(t.y + slop.y)
        e.velocityX = Float(vel.x); e.velocityY = Float(vel.y)
        emit(id, .pan) { AsukaEvents.pan(id, e) }
    }

    #if !os(tvOS)
    @objc func pinched(_ g: UIPinchGestureRecognizer) {
        guard let v = g.view, let id = nodeID(of: v), let s = gestureState(g) else { return }
        var e = AsukaGesture()
        e.state = s
        let p = g.location(in: v)
        e.x = Float(p.x); e.y = Float(p.y)
        e.scale = Float(g.scale)
        e.velocityX = Float(g.velocity)
        emit(id, .pinch) { AsukaEvents.pinch(id, e) }
    }

    @objc func rotated(_ g: UIRotationGestureRecognizer) {
        guard let v = g.view, let id = nodeID(of: v), let s = gestureState(g) else { return }
        var e = AsukaGesture()
        e.state = s
        let p = g.location(in: v)
        e.x = Float(p.x); e.y = Float(p.y)
        e.rotation = Float(g.rotation)
        e.velocityX = Float(g.velocity)
        emit(id, .rotate) { AsukaEvents.rotate(id, e) }
    }
    #endif

    @objc func swiped(_ g: UISwipeGestureRecognizer) {
        guard g.state == .ended, let id = nodeID(of: g.view) else { return }
        let d: Int64
        switch g.direction {
        case .left: d = 2
        case .up: d = 4
        case .down: d = 8
        default: d = 1
        }
        emit(id, .swipe) { AsukaEvents.swipe(id, d) }
    }

    // Animation: between AnimateBegin and AnimateEnd, frames and visual
    // props change in UIView animations.

    func beginAnimation(_ args: UnsafeRawBufferPointer) {
        guard args.count >= 5 else { return }
        var r = AsukaReader(args)
        animation = (Double(r.f32()), Int32(r.u8()))
        repeating = nil
        if args.count >= 10 {
            let n = Int32(bitPattern: r.u32()), auto = r.u8() != 0
            if n != 0 || auto { repeating = (n, auto) }
        }
        animationDelay = 0
        spring = (0.85, 0)
        if args.count >= 22 {
            animationDelay = Double(r.f32())
            spring = (CGFloat(r.f32()), CGFloat(r.f32()))
        }
    }

    /// Runs change, animated if an animation is on and the view is shown.
    func animated(_ view: UIView, _ change: @escaping () -> Void) {
        guard let (duration, curve) = animation, view.window != nil, view.bounds.size != .zero else {
            // A change without an animation stops a repeating one.
            if repeatingViews.remove(ObjectIdentifier(view)) != nil { view.layer.removeAllAnimations() }
            change()
            return
        }
        var change = change
        var rep: UIView.AnimationOptions = []
        if let (n, auto) = repeating {
            repeatingViews.insert(ObjectIdentifier(view))
            view.layer.removeAllAnimations()
            if n < 0 {
                rep = auto ? [.repeat, .autoreverse] : [.repeat]
            } else {
                let inner = change
                change = {
                    UIView.modifyAnimations(withRepeatCount: CGFloat(n + 1), autoreverses: auto, animations: inner)
                }
            }
        }
        animate((duration, curve), options: [.beginFromCurrentState, .allowUserInteraction, rep], change)
    }
}
#endif
