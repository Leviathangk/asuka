#if canImport(UIKit)
import UIKit
#if canImport(AsukaOps)
import AsukaOps
#endif

func asukaColor(_ v: UInt64) -> UIColor? {
    switch v >> 32 {
    case 1:
        // Its opacity (Color.Opacity) is in bits 24-31, as transparency.
        let a = 255 - CGFloat((v >> 24) & 0xff)
        let semantic = AsukaSemanticColor(rawValue: Int32(truncatingIfNeeded: v & 0xffff))
        if a == 255 { return semanticColor(semantic) }
        // The tint color resolves against a view's tint, which a color
        // made from it can't: the app's accent, or UIKit's default tint.
        guard let c = semantic == .accent ? (asukaAccent ?? .systemBlue) : semanticColor(semantic) else { return nil }
        // Each appearance's color, its alpha times a.
        return UIColor { t in
            let r = c.resolvedColor(with: t)
            return r.withAlphaComponent(r.cgColor.alpha * a / 255)
        }
    case 2:
        let c = UInt32(truncatingIfNeeded: v)
        return UIColor(red: CGFloat((c >> 24) & 0xff) / 255, green: CGFloat((c >> 16) & 0xff) / 255,
                       blue: CGFloat((c >> 8) & 0xff) / 255, alpha: CGFloat(c & 0xff) / 255)
    default:
        return nil
    }
}

/// The app's accent (the Accent command's), for colors made from it.
var asukaAccent: UIColor?

func semanticColor(_ c: AsukaSemanticColor?) -> UIColor? {
    switch c {
    case .label: return .label
    case .secondaryLabel: return .secondaryLabel
    case .tertiaryLabel: return .tertiaryLabel
    case .background: return .systemBackground
    case .secondaryBackground: return .secondarySystemBackground
    case .groupedBackground: return .systemGroupedBackground
    case .separator: return .separator
    case .accent: return .tintColor
    case .red: return .systemRed
    case .orange: return .systemOrange
    case .yellow: return .systemYellow
    case .green: return .systemGreen
    case .blue: return .systemBlue
    case .purple: return .systemPurple
    case .pink: return .systemPink
    case .gray: return .systemGray
    case .clear: return .clear
    case .secondaryGroupedBackground: return .secondarySystemGroupedBackground
    case .onAccent: return .white
    default: return nil
    }
}

func uiTextStyle(_ v: Int32) -> UIFont.TextStyle {
    switch AsukaTextStyle(rawValue: v) {
    #if os(tvOS)
    case .largeTitle: return .title1 // tvOS's largest
    #else
    case .largeTitle: return .largeTitle
    #endif
    case .title: return .title1
    case .title2: return .title2
    case .title3: return .title3
    case .headline: return .headline
    case .subheadline: return .subheadline
    case .callout: return .callout
    case .footnote: return .footnote
    case .caption: return .caption1
    case .caption2: return .caption2
    default: return .body
    }
}

/// A TextField's ContentType (ui.Content...) as UIKit names it; another a
/// A Keyboard as UIKit's keyboard type.
func keyboardType(_ v: Int32) -> UIKeyboardType {
    switch AsukaKeyboard(rawValue: v) {
    case .number: return .numberPad
    case .decimal: return .decimalPad
    case .email: return .emailAddress
    case .url: return .URL
    case .phone: return .phonePad
    default: return .default
    }
}

/// UITextContentType's own.
func contentType(_ s: String) -> UITextContentType {
    switch s {
    case "username": return .username
    case "password": return .password
    case "newPassword": return .newPassword
    case "oneTimeCode": return .oneTimeCode
    case "email": return .emailAddress
    case "phone": return .telephoneNumber
    case "name": return .name
    case "givenName": return .givenName
    case "familyName": return .familyName
    case "address": return .fullStreetAddress
    case "postalCode": return .postalCode
    case "city": return .addressCity
    case "country": return .countryName
    case "cardNumber": return .creditCardNumber
    case "url": return .URL
    default: return UITextContentType(rawValue: s)
    }
}

func uiWeight(_ v: Int32) -> UIFont.Weight? {
    switch AsukaFontWeight(rawValue: v) {
    case .ultralight: return .ultraLight
    case .thin: return .thin
    case .light: return .light
    case .regular: return .regular
    case .medium: return .medium
    case .semibold: return .semibold
    case .bold: return .bold
    case .heavy: return .heavy
    case .black: return .black
    default: return nil
    }
}

@MainActor extension AsukaNode {
    /// The font for the node's text props: a Dynamic Type text style,
    /// or a system font (or its own family's) scaled like one, in the
    /// app's text size (a view outside the window has yet to take a new
    /// one), with its FontTraits' variants.
    var font: UIFont {
        let style = uiTextStyle(textStyle)
        let metrics = UIFontMetrics(forTextStyle: style)
        let size = UITraitCollection(preferredContentSizeCategory: asukaContentSize)
        let traits = fontTraits
        if !fontFamily.isEmpty {
            let base = fontSize > 0 ? CGFloat(fontSize)
                : UIFont.preferredFont(forTextStyle: style, compatibleWith: UITraitCollection(preferredContentSizeCategory: .large)).pointSize
            if let f = AsukaFonts.font(fontFamily, size: base, weight: uiWeight(fontWeight)) {
                return metrics.scaledFont(for: asukaTraited(f, traits), compatibleWith: size)
            }
        }
        if fontSize > 0 {
            return metrics.scaledFont(for: asukaTraited(.systemFont(ofSize: CGFloat(fontSize), weight: uiWeight(fontWeight) ?? .regular), traits), compatibleWith: size)
        }
        if let w = uiWeight(fontWeight) {
            let base = UIFont.preferredFont(forTextStyle: style, compatibleWith: UITraitCollection(preferredContentSizeCategory: .large))
            return metrics.scaledFont(for: asukaTraited(.systemFont(ofSize: base.pointSize, weight: w), traits), compatibleWith: size)
        }
        if traits != 0 {
            let base = UIFont.preferredFont(forTextStyle: style, compatibleWith: UITraitCollection(preferredContentSizeCategory: .large))
            return metrics.scaledFont(for: asukaTraited(base, traits), compatibleWith: size)
        }
        return .preferredFont(forTextStyle: style, compatibleWith: size)
    }

    /// The text size changed, and the core measures every screen again
    /// now. UIKit gives the views in the window their new fonts when it
    /// next updates their traits, which may be after that, and the others
    /// (another tab's, a screen's under a stack's top) none. So each takes
    /// the new size's font now; one outside the window holds it until it's
    /// in one, since a view that adjusts its font would put back the old
    /// size's, which it still has.
    func followTextSize() {
        let out = view.window == nil
        switch view {
        case let l as AsukaLabel:
            l.holdsFont = out
            l.adjustsFontForContentSizeCategory = !out
            l.font = font
            if l.styled { restyleLabel() } // its spacing and line height scale too
        case let t as AsukaTextField:
            t.holdsFont = out
            t.adjustsFontForContentSizeCategory = !out
            t.font = font
            if letterSpacing != 0 { applyFieldSpacing() }
        case let t as AsukaTextView:
            t.holdsFont = out
            t.adjustsFontForContentSizeCategory = !out
            t.placeholderLabel.adjustsFontForContentSizeCategory = !out
            t.font = font
        case let c as AsukaChipView:
            c.update()
        case let d as AsukaDisclosureView where textStyle != 0 || fontSize > 0 || fontWeight != 0 || !fontFamily.isEmpty:
            d.titleLabel.font = font
        case let b as UIButton where b.configuration?.titleTextAttributesTransformer != nil:
            b.updateConfiguration()
        default:
            break
        }
    }

    func applyFont() {
        if let r = view as? AsukaRichTextView {
            r.base.textStyle = textStyle
            r.base.size = fontSize
            r.base.weight = fontWeight
            r.base.family = fontFamily
            return
        }
        let f = font
        switch view {
        case let l as UILabel:
            l.font = f
            l.adjustsFontForContentSizeCategory = true
            if (l as? AsukaLabel)?.styled == true { restyleLabel() }
        case let t as UITextField:
            t.font = f
            t.adjustsFontForContentSizeCategory = true
            if letterSpacing != 0 { applyFieldSpacing() }
        case let t as AsukaTextView:
            t.font = f
            t.adjustsFontForContentSizeCategory = true
        case let s as AsukaSymbolView:
            s.node = self
            s.refresh()
        case let c as AsukaChipView:
            c.update()
        case let d as AsukaDisclosureView:
            d.titleLabel.font = f
            d.titleLabel.adjustsFontForContentSizeCategory = true
            d.setNeedsLayout()
        case let b as UIButton:
            var c = b.configuration ?? .plain()
            c.preferredSymbolConfigurationForImage = UIImage.SymbolConfiguration(font: f, scale: .medium)
            // The font in the text size of when UIKit asks (it does again
            // when the text size changes), as a label's follows it.
            c.titleTextAttributesTransformer = UIConfigurationTextAttributesTransformer { [weak self] a in
                var a = a
                a.font = MainActor.assumeIsolated { self?.font } ?? f
                let ls = MainActor.assumeIsolated { self.map { asukaScaled($0.letterSpacing, $0.textStyle) } } ?? 0
                if ls != 0 { a.uiKit.kern = ls }
                return a
            }
            b.configuration = c
        default:
            break
        }
    }

    func applyColor() {
        let c = asukaColor(color)
        switch view {
        case let l as UILabel:
            l.textColor = c ?? .label
            if (l as? AsukaLabel)?.styled == true { restyleLabel() }
        case let t as UITextField: t.textColor = c ?? .label
        case let t as AsukaTextView: t.textColor = c ?? .label
        case let s as UISwitch: s.onTintColor = c
        case let b as AsukaCheckbox: b.tintColor = c
        case let a as UIActivityIndicatorView: a.color = c ?? .secondaryLabel
        case let p as UIProgressView: p.progressTintColor = c
        case let r as AsukaProgressRing: r.color = c
        case let s as UISegmentedControl: s.selectedSegmentTintColor = c
        case let r as AsukaRichTextView:
            r.base.color = color
        case let s as AsukaSymbolView: s.tintColor = c ?? .label
        case let d as AsukaDisclosureView: d.tint = c // the chevron's; the title stays the label's color
        case let chip as AsukaChipView:
            chip.tintColor = c
            chip.update()
        case let i as AsukaImageView:
            i.tintColor = c
            i.tinted = c != nil
            i.image = i.image?.withRenderingMode(c != nil ? .alwaysTemplate : .automatic)
        case let i as UIImageView:
            i.tintColor = c
            i.image = i.image?.withRenderingMode(c != nil ? .alwaysTemplate : .automatic)
        default: view.tintColor = c
        }
    }
}

@MainActor extension AsukaRuntime {
    /// ContentInset: the room padding and border take inside the frame;
    /// texts and fields draw their content inside it. A button's replaces
    /// its own insets, as CSS's padding does.
    func setContentInset(_ n: AsukaNode, _ i: UIEdgeInsets) {
        switch n.view {
        case let l as AsukaLabel: l.contentInset = i
        case let f as AsukaTextField: f.contentInset_ = i
        case let t as AsukaTextView: t.contentInset_ = i
        case let r as AsukaRichTextView: r.contentInset_ = i
        case let d as AsukaDisclosureView: d.contentInset_ = i
        case let c as AsukaChipView:
            // Its padding replaces the chip's own; the core adds it (measure).
            n.buttonInset = i == .zero ? nil : i
            c.padding = n.buttonInset
        case is UIButton:
            n.buttonInset = i == .zero ? nil : i
            fitButton(n)
        default: break // centered content (symbols) needs none
        }
    }

    func setCommon(_ n: AsukaNode, _ prop: UInt16, _ v: AsukaValue) {
        let view = n.view
        switch prop {
        case AsukaProp.contentInset:
            if case .edges(let t, let r, let b, let l) = v {
                setContentInset(n, UIEdgeInsets(top: CGFloat(t), left: CGFloat(l), bottom: CGFloat(b), right: CGFloat(r)))
            }
        case AsukaProp.background:
            n.setBackground(asukaColor(v.color))
        case AsukaProp.cornerRadius:
            view.layer.cornerCurve = .continuous
            n.cornerRadius = CGFloat(v.float)
            let r = n.layerRadius
            animated(view) { view.layer.cornerRadius = r }
            n.updateLayers()
        case AsukaProp.borderWidth:
            n.borderWidth = CGFloat(v.float)
            if !n.drawsBorder { view.layer.borderWidth = n.borderWidth }
            n.updateOutline()
        case AsukaProp.borderColor:
            n.borderColor = v.color
            view.layer.borderColor = asukaColor(v.color)?.resolvedColor(with: view.traitCollection).cgColor
            n.updateOutlineColors()
        case AsukaProp.cornerRadii, AsukaProp.borderWidths, AsukaProp.borderStyle:
            _ = setOutline(n, prop, v)
        case AsukaProp.letterSpacing, AsukaProp.lineHeight, AsukaProp.fontTraits, AsukaProp.textShadow, AsukaProp.truncation, AsukaProp.minimumScale:
            _ = setTextStyle(n, prop, v)
        case AsukaProp.opacity:
            let a = CGFloat(v.float)
            n.opacity = a
            animated(view) { view.alpha = a }
        case AsukaProp.hidden: view.isHidden = v.bool
        case AsukaProp.a11yActions:
            guard case .bytes(let b) = v, b.count >= 4 else { return }
            var r = AsukaReader(b)
            let count = Int(r.u32())
            let id = n.id
            view.accessibilityCustomActions = (0..<count).map { i in
                UIAccessibilityCustomAction(name: r.string()) { [weak self] _ in
                    self?.emit(id, .a11yAction) { AsukaEvents.a11yAction(id, Int64(i)) }
                    return true
                }
            }
            if !view.isAccessibilityElement, view is AsukaContainerView { view.isAccessibilityElement = true }
        case AsukaProp.a11yAdjustable:
            (view as? AsukaContainerView)?.adjustable = v.bool
        case AsukaProp.a11yHidden:
            view.accessibilityElementsHidden = v.bool
            if v.bool { view.isAccessibilityElement = false }
        case AsukaProp.clip:
            n.clips = v.bool
            n.updateClip()
        case AsukaProp.transform:
            guard case .bytes(let b) = v, b.count >= 20 else { return }
            var r = AsukaReader(b)
            let tx = CGFloat(r.f32()), ty = CGFloat(r.f32()), sx = CGFloat(r.f32()), sy = CGFloat(r.f32())
            let rot = CGFloat(r.f32()) * .pi / 180
            let t = CGAffineTransform(translationX: tx, y: ty).rotated(by: rot).scaledBy(x: sx, y: sy)
            n.baseTransform = t
            animated(view) { view.transform = t }
        case AsukaProp.shadow:
            guard case .bytes(let b) = v, b.count >= 20 else { return }
            var r = AsukaReader(b)
            let c = asukaColor(r.u64())
            let radius = CGFloat(r.f32()), x = CGFloat(r.f32()), y = CGFloat(r.f32())
            n.shadowColor = c
            view.layer.shadowColor = c?.resolvedColor(with: view.traitCollection).cgColor
            view.layer.shadowOpacity = c == nil ? 0 : 1
            view.layer.shadowRadius = radius / 2 // a blur radius, as CSS and SwiftUI mean it
            view.layer.shadowOffset = CGSize(width: x, height: y)
            n.updateClip()
            n.updateLayers()
        case AsukaProp.material:
            n.setMaterial(AsukaMaterial(rawValue: v.enumValue) ?? .none)
        case AsukaProp.transition:
            guard case .bytes(let b) = v else { return }
            n.transition = AsukaTransition(b)
        case AsukaProp.match:
            if let k = n.match, matchViews[k] === n { matchViews[k] = nil }
            n.match = v.string.isEmpty ? nil : v.string
            if let k = n.match { matchViews[k] = n }
        case AsukaProp.gradient:
            guard case .bytes(let b) = v else { return }
            n.setGradient(b)
        case AsukaProp.color:
            n.color = v.color
            n.applyColor()
        case AsukaProp.textStyle:
            n.textStyle = v.enumValue
            n.applyFont()
        case AsukaProp.fontSize:
            n.fontSize = Float(v.float)
            n.applyFont()
        case AsukaProp.fontWeight:
            n.fontWeight = v.enumValue
            n.applyFont()
        case AsukaProp.fontFamily:
            n.fontFamily = v.string
            if n.fontFamily.contains("://"), AsukaFonts.loaded == nil {
                AsukaFonts.loaded = { [weak self] url in
                    guard let self else { return }
                    AsukaLayoutCache.shared.clear()
                    for m in self.nodes.values where m.fontFamily == url {
                        m.applyFont()
                        (m.view as? AsukaRichTextView)?.invalidate()
                    }
                    self.send(AsukaEvents.fontLoaded(self.rootID, url))
                }
            }
            n.applyFont()
        case AsukaProp.textAlign:
            n.textAlign = v.enumValue
            n.applyTextAlign()
            (view as? AsukaRichTextView)?.base.align = v.enumValue
        case AsukaProp.layoutDirection:
            setDirection(n, AsukaLayoutDirection(rawValue: v.enumValue) ?? .inherit)
        case AsukaProp.lineLimit:
            n.lineLimit = Int(v.int)
            (view as? UILabel)?.numberOfLines = Int(v.int)
            if view is AsukaLabel { n.restyleLabel() }
            (view as? AsukaRichTextView)?.base.lines = Int(v.int)
            (view as? AsukaTextView)?.maxLines = Int(v.int)
        case AsukaProp.disabled:
            (view as? UIControl)?.isEnabled = !v.bool
            (view as? AsukaTextView)?.isEditable = !v.bool
            (view as? AsukaContainerView)?.disabled = v.bool
        case AsukaProp.menu:
            if case .bytes(let b) = v { n.actions = decodeActions(b) }
            installMenu(n)
        case AsukaProp.swipeActions:
            guard case .bytes(let b) = v else { return }
            n.swipeActions = decodeActions(b)
        case AsukaProp.leadingSwipeActions:
            guard case .bytes(let b) = v else { return }
            n.leadingSwipeActions = decodeActions(b)
        case AsukaProp.selected:
            if let c = n.cell { c.list?.setSelected(c, v.bool) }
        case AsukaProp.interceptBack:
            setInterceptBack(n, v.bool)
        case AsukaProp.tooltip:
            // Shown by the pointer (iPadOS, an iPhone app on a Mac); a
            // TV has none.
            #if !os(tvOS)
            for i in n.view.interactions where i is UIToolTipInteraction { n.view.removeInteraction(i) }
            if !v.string.isEmpty { n.view.addInteraction(UIToolTipInteraction(defaultToolTip: v.string)) }
            #endif
        case AsukaProp.keys:
            setKeys(n, v)
        case AsukaProp.menuTrigger:
            n.menuTrigger = v.enumValue
            installMenu(n)
        case AsukaProp.focusable:
            (view as? AsukaContainerView)?.focusable = v.bool
        case AsukaProp.noFocusOnPress:
            break // a tap never moves the keyboard's focus on iOS
        case AsukaProp.noFocusRing:
            setNoFocusRing(n, v.bool)
        case AsukaProp.focusTrap:
            setFocusTrap(n, v.bool)
        case AsukaProp.cursor:
            setCursor(n, v.enumValue)
        case AsukaProp.rowData:
            break // a desktop table's cell's text: a phone's Table is a List of views the core makes
        case AsukaProp.effect:
            setEffect(n, v)
        case AsukaProp.effectUniforms:
            setEffectUniforms(n, v)
        default:
            _ = setA11y(n, prop, v)
        }
    }

    /// A button's insets: its style's padding and border, which replace
    /// the configuration's; without them, a glass button with an icon
    /// alone is a circle, as much room around the icon on every side.
    func fitButton(_ n: AsukaNode) {
        guard let b = n.view as? UIButton, var c = b.configuration else { return }
        var want: NSDirectionalEdgeInsets?
        if let i = n.buttonInset {
            if n.ownInsets == nil { n.ownInsets = c.contentInsets }
            let rtl = b.effectiveUserInterfaceLayoutDirection == .rightToLeft
            want = NSDirectionalEdgeInsets(top: i.top, leading: rtl ? i.right : i.left, bottom: i.bottom, trailing: rtl ? i.left : i.right)
        } else if let own = n.ownInsets {
            n.ownInsets = nil
            want = own
        } else if glassButtons.contains(ObjectIdentifier(b)), (c.title ?? "").isEmpty, c.image != nil {
            want = NSDirectionalEdgeInsets(top: 11, leading: 11, bottom: 11, trailing: 11)
        }
        if let want, c.contentInsets != want {
            c.contentInsets = want
            b.configuration = c
        }
    }

    func setOwn(_ n: AsukaNode, _ prop: UInt16, _ v: AsukaValue) {
        switch (n.kind, prop) {
        case (.text, AsukaProp.Text.text):
            if let l = n.view as? AsukaLabel {
                l.source = v.string
                if l.styled { n.restyleLabel() } else { l.text = v.string }
            } else {
                (n.view as? UILabel)?.text = v.string
            }
        case (.button, AsukaProp.Button.title):
            guard let b = n.view as? UIButton else { return }
            var c = b.configuration ?? .plain()
            c.title = v.string
            b.configuration = c
            fitButton(n)
        case (.button, AsukaProp.Button.variant):
            guard let b = n.view as? UIButton else { return }
            let old = b.configuration
            var c: UIButton.Configuration
            let variant = AsukaButtonVariant(rawValue: v.enumValue)
            switch variant {
            case .filled: c = .filled()
            case .tinted: c = .tinted()
            case .gray: c = .gray()
            case .bordered: c = .bordered()
            case .glass, .glassProminent:
                if #available(iOS 26.0, tvOS 26.0, *) {
                    c = variant == .glass ? .glass() : .prominentGlass()
                } else {
                    c = variant == .glass ? .gray() : .filled()
                    c.cornerStyle = .capsule
                }
            default: c = .plain()
            }
            if variant == .glass || variant == .glassProminent {
                glassButtons.insert(ObjectIdentifier(b))
            } else {
                glassButtons.remove(ObjectIdentifier(b))
            }
            c.title = old?.title
            c.titleTextAttributesTransformer = old?.titleTextAttributesTransformer
            c.image = old?.image
            c.imagePadding = old?.imagePadding ?? 0
            c.preferredSymbolConfigurationForImage = old?.preferredSymbolConfigurationForImage
            n.ownInsets = nil // the new configuration's are its own
            b.configuration = c
            fitButton(n)
        case (.button, AsukaProp.Button.icon):
            guard let b = n.view as? UIButton else { return }
            var c = b.configuration ?? .plain()
            c.image = v.string.isEmpty ? nil : UIImage(systemName: v.string)
            c.imagePadding = 6
            b.configuration = c
            fitButton(n)
        case (.textField, AsukaProp.TextField.value):
            (n.view as? UITextField)?.text = v.string
            (n.view as? AsukaTextView)?.text = v.string
        case (.textField, AsukaProp.TextField.placeholder):
            (n.view as? UITextField)?.placeholder = v.string
            (n.view as? AsukaTextView)?.placeholder = v.string
        case (.textField, AsukaProp.TextField.multiline):
            // tvOS's text views don't edit: its fields take a line, typed
            // on the full-screen keyboard.
            #if !os(tvOS)
            if v.bool { makeMultiline(n) }
            #endif
        case (.textField, AsukaProp.TextField.selection):
            if case .bytes(let b) = v, b.count >= 8 {
                var r = AsukaReader(b)
                setSelection(n, Int(r.u32()), Int(r.u32()))
            }
        case (.textField, AsukaProp.TextField.rich):
            if case .bytes(let b) = v { setRich(n, b) }
        case (.textField, AsukaProp.TextField.pasteTypes):
            if case .bytes(let b) = v {
                let types = AsukaInteraction.decodeStrings(b)
                (n.view as? AsukaTextField)?.pasteTypes = types
                (n.view as? AsukaTextView)?.pasteTypes = types
            }
        case (.textField, AsukaProp.TextField.plain):
            (n.view as? AsukaTextField)?.plain = v.bool
            (n.view as? AsukaTextView)?.plain = v.bool
        case (.textField, AsukaProp.TextField.keyboard):
            let t = keyboardType(v.enumValue)
            (n.view as? UITextField)?.keyboardType = t
            (n.view as? AsukaTextView)?.keyboardType = t
        case (.textField, AsukaProp.TextField.returnKey):
            let k: UIReturnKeyType
            switch AsukaReturnKey(rawValue: v.enumValue) {
            case .done: k = .done
            case .go: k = .go
            case .next: k = .next
            case .search: k = .search
            case .send: k = .send
            default: k = .default
            }
            (n.view as? UITextField)?.returnKeyType = k
            (n.view as? AsukaTextView)?.returnKeyType = k
        case (.textField, AsukaProp.TextField.secure):
            (n.view as? UITextField)?.isSecureTextEntry = v.bool
            (n.view as? AsukaTextView)?.isSecureTextEntry = v.bool
        case (.textField, AsukaProp.TextField.autocapitalize):
            let a: UITextAutocapitalizationType
            switch AsukaAutocapitalize(rawValue: v.enumValue) {
            case .some(.none): a = .none
            case .words: a = .words
            case .characters: a = .allCharacters
            default: a = .sentences
            }
            (n.view as? UITextField)?.autocapitalizationType = a
            (n.view as? AsukaTextView)?.autocapitalizationType = a
        case (.textField, AsukaProp.TextField.autocorrect):
            let a: UITextAutocorrectionType
            switch AsukaAutocorrect(rawValue: v.enumValue) {
            case .yes: a = .yes
            case .no: a = .no
            default: a = .default
            }
            (n.view as? UITextField)?.autocorrectionType = a
            (n.view as? AsukaTextView)?.autocorrectionType = a
        case (.textField, AsukaProp.TextField.accessory):
            setAccessory(n, UInt32(truncatingIfNeeded: v.int))
        case (.textField, AsukaProp.TextField.suggestions):
            if case .bytes(let b) = v { suggestions(n)?.set(AsukaInteraction.decodeStrings(b)) }
        case (.textField, AsukaProp.TextField.dropdown):
            suggestions(n)?.setDropdown(v.bool)
        case (.split, _):
            setSplitProp(n, prop, v)
        case (.overlay, _):
            setOverlayProp(n, prop, v)
        case (.shader, _):
            setShaderProp(n, prop, v)
        case (.canvas, AsukaProp.Canvas.commands):
            if case .bytes(let b) = v { (n.view as? AsukaCanvasView)?.commands = Array(b) }
        case (.accessory, AsukaProp.Accessory.width):
            n.view.frame.size.width = CGFloat(v.float)
        case (.accessory, AsukaProp.Accessory.height):
            (n.view as? AsukaAccessoryView)?.height = CGFloat(v.float)
        case (.textField, AsukaProp.TextField.contentType):
            let t = contentType(v.string)
            (n.view as? UITextField)?.textContentType = t
            (n.view as? AsukaTextView)?.textContentType = t
        case (.toggle, AsukaProp.Toggle.on):
            (n.view as? UISwitch)?.setOn(v.bool, animated: n.view.window != nil)
            (n.view as? AsukaCheckbox)?.isOn = v.bool
        case (.toggle, AsukaProp.Toggle.checkbox):
            if v.bool { makeCheckbox(n) }
        case (.slider, AsukaProp.Slider.value):
            (n.view as? UISlider)?.value = Float(v.float)
        case (.slider, AsukaProp.Slider.min):
            (n.view as? UISlider)?.minimumValue = Float(v.float)
        case (.slider, AsukaProp.Slider.max):
            (n.view as? UISlider)?.maximumValue = Float(v.float)
        case (.scroll, AsukaProp.Scroll.paging):
            guard let s = n.view as? UIScrollView else { return }
            s.isPagingEnabled = v.bool
            s.showsHorizontalScrollIndicator = !v.bool
            s.showsVerticalScrollIndicator = !v.bool
        case (.scroll, AsukaProp.Scroll.minZoom):
            (n.view as? AsukaScrollView)?.setZoom(min: CGFloat(v.float))
        case (.scroll, AsukaProp.Scroll.maxZoom):
            (n.view as? AsukaScrollView)?.setZoom(max: CGFloat(v.float))
        case (.view, AsukaProp.View.panAxis):
            n.panAxis = v.enumValue
        case (.view, AsukaProp.View.panMinDistance):
            n.panMinDistance = CGFloat(v.float)
        case (.view, AsukaProp.View.panSimultaneous):
            n.panSimultaneous = v.bool
        case (.view, AsukaProp.View.panButtons):
            n.panButtons = Int32(v.int)
        case (.scroll, AsukaProp.Scroll.edgeEffect):
            if let s = n.view as? UIScrollView { asukaEdgeEffect(s, v.enumValue) }
        case (.scroll, AsukaProp.Scroll.horizontal):
            guard let s = n.view as? UIScrollView else { return }
            s.alwaysBounceVertical = !v.bool
            s.alwaysBounceHorizontal = v.bool
            (s as? AsukaScrollView)?.horizontal = v.bool
        case (.view, AsukaProp.View.dropAccept):
            setDropAccept(n, v)
        case (.view, AsukaProp.View.dragItems):
            setDragItems(n, v)
        case (.activity, AsukaProp.Activity.animating):
            guard let a = n.view as? UIActivityIndicatorView else { return }
            if v.bool { a.startAnimating() } else { a.stopAnimating() }
        default:
            if !setShapeProp(n, prop, v), !setWheelProp(n, prop, v), !setPickerProp(n, prop, v), !setChipProp(n, prop, v),
               !setDateRangeProp(n, prop, v), !setDisclosureProp(n, prop, v), !setMediaProp(n, prop, v) { setNavProp(n, prop, v) }
        }
    }

    // MARK: Measuring

    /// The largest view id is drawn at whatever its frame, given what it
    /// measured (asuka_measure_max): a switch's, a checkbox's and a
    /// spinner's own size, which UIKit keeps however large their frame (a
    /// switch at its frame's top left), and a ring's square. nil: it draws
    /// at its frame, so a grown or stretched one fills it.
    func drawnMax(_ id: UInt32, _ measured: CGSize) -> CGSize? {
        guard let n = nodes[id] else { return nil }
        switch n.view {
        #if os(iOS)
        case let s as UISwitch: return s.intrinsicContentSize
        #endif
        case let a as UIActivityIndicatorView: return a.intrinsicContentSize
        case let c as AsukaCheckbox:
            let big = CGFloat.greatestFiniteMagnitude
            return c.sizeThatFits(CGSize(width: big, height: big))
        case let r as AsukaProgressRing:
            // The spinner at its own size; the ring at the square it
            // measured, centered in its frame.
            if r.indeterminate { return r.sizeThatFits(.zero) }
            let side = min(measured.width, measured.height)
            return CGSize(width: side, height: side)
        default: return nil
        }
    }

    func measure(_ id: UInt32, _ w: Float, _ h: Float, _ aw: Float, _ ah: Float) -> CGSize {
        guard let n = nodes[id] else { return .zero }
        let big = CGFloat.greatestFiniteMagnitude
        func fit(_ known: Float, _ avail: Float, minContent: CGFloat) -> CGFloat {
            if !known.isNaN { return CGFloat(known) }
            if avail == .infinity { return big }
            if avail == -.infinity { return minContent }
            return CGFloat(max(avail, 0))
        }
        var s: CGSize
        switch n.view {
        case let l as UILabel:
            // Min-content: the widest word.
            var widest: CGFloat = 0
            if aw == -.infinity, w.isNaN, let text = l.text {
                var attrs: [NSAttributedString.Key: Any] = [.font: l.font as Any]
                let ls = asukaScaled(n.letterSpacing, n.textStyle)
                if ls != 0 { attrs[.kern] = ls }
                for word in text.split(whereSeparator: { $0.isWhitespace }) {
                    widest = max(widest, (String(word) as NSString).size(withAttributes: attrs).width)
                }
            }
            let fw = fit(w, aw, minContent: ceil(widest))
            if n.shrinks, let al = l as? AsukaLabel {
                // At the scale it fits its width at, as it's drawn there.
                s = n.labelSize(al, width: fw)
            } else {
                s = l.sizeThatFits(CGSize(width: fw, height: big))
            }
            if fw < big { s.width = min(s.width, fw) }
            if l.text?.isEmpty ?? true { s = .zero }
        case is UISlider:
            s = n.view.sizeThatFits(CGSize(width: big, height: big))
            s.width = w.isNaN ? (aw.isFinite ? CGFloat(aw) : 200) : CGFloat(w)
        case let t as AsukaTextView:
            // As wide as a field would be; as tall as its text, to its limit
            // (its content's: at its frame's width, less its padding).
            let width = w.isNaN ? (aw.isFinite ? CGFloat(max(aw, 0)) : 200) : CGFloat(w)
            let ci = t.contentInset_
            s = CGSize(width: width, height: t.height(at: width + ci.left + ci.right) - ci.top - ci.bottom)
        case let f as UITextField:
            // A text field scrolls its text: it can be narrow. Its content
            // alone, without its padding.
            let ci = (f as? AsukaTextField)?.contentInset_ ?? .zero
            (f as? AsukaTextField)?.contentInset_ = .zero
            s = n.view.sizeThatFits(CGSize(width: big, height: big))
            (f as? AsukaTextField)?.contentInset_ = ci
            s.width = max(s.width, 120)
            if aw == -.infinity { s.width = 80 }
            if aw.isFinite { s.width = min(s.width, CGFloat(max(aw, 0))) }
        case let r as AsukaRichTextView:
            s = r.measure(w, aw)
        case let d as AsukaDisclosureView:
            // As wide as it's laid out (its chevron at the end); its title's height.
            let width = w.isNaN ? (aw.isFinite ? CGFloat(max(aw, 0)) : big) : CGFloat(w)
            s = d.sizeThatFits(CGSize(width: width, height: big))
            if width < big { s.width = width }
        case is AsukaWheelView:
            // As wide as it's let be; as tall as UIKit makes a wheel.
            s = CGSize(width: w.isNaN ? (aw.isFinite ? CGFloat(max(aw, 0)) : 320) : CGFloat(w), height: 216)
        case let p as UIProgressView:
            // As wide as it's let be; as tall as UIKit makes it.
            s = CGSize(width: w.isNaN ? (aw.isFinite ? CGFloat(max(aw, 0)) : 100) : CGFloat(w), height: p.intrinsicContentSize.height)
        case let r as AsukaProgressRing:
            // Its own size, or square: a style that sizes one side sizes the other.
            s = r.sizeThatFits(.zero)
            if !w.isNaN && h.isNaN { s.height = CGFloat(w) }
            if w.isNaN && !h.isNaN { s.width = CGFloat(h) }
        case let sym as AsukaSymbolView:
            sym.refresh()
            s = sym.image?.size ?? .zero
        case let b as UIButton:
            // A configured button applies a new Dynamic Type size on its
            // next configuration update: apply it before measuring.
            b.updateConfiguration()
            b.layoutIfNeeded()
            // Its inset, when the style sets one, is the core's to add:
            // its title alone.
            let i = n.buttonInset ?? .zero
            s = b.sizeThatFits(CGSize(width: fit(w, aw, minContent: big) + i.left + i.right, height: fit(h, ah, minContent: big) + i.top + i.bottom))
            s = CGSize(width: max(s.width - i.left - i.right, 0), height: max(s.height - i.top - i.bottom, 0))
        default:
            s = n.view.sizeThatFits(CGSize(width: fit(w, aw, minContent: big), height: fit(h, ah, minContent: big)))
        }
        if !w.isNaN { s.width = CGFloat(w) }
        if !h.isNaN { s.height = CGFloat(h) }
        let k = scale
        return CGSize(width: ceil(s.width * k) / k, height: ceil(s.height * k) / k)
    }
}

/// A scroll view's top edge effect under a bar (iOS 26): 0 automatic,
/// 1 soft, 2 hard.
@MainActor func asukaEdgeEffect(_ s: UIScrollView, _ effect: Int32) {
    guard #available(iOS 26.0, tvOS 26.0, *) else { return }
    s.topEdgeEffect.style = effect == 2 ? .hard : effect == 1 ? .soft : .automatic
}
#endif
